package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

type DriverGetter interface {
	Get(accountID int64) (p115.Driver, error)
}

type SubAccountDriverGetter interface {
	GetSubAccount(subID int64) (p115.Driver, error)
}

type cachedItemMedia struct {
	accountID int64
	pickcode  string
	fileName  string
	mediaPath string
}

type Service struct {
	store   *store.Store
	drivers DriverGetter
	log     *logger.Hub
	httpCli *http.Client

	directCache *boundedCache[string]
	tokenUsers  *boundedCache[string]
	itemMedia   *boundedCache[cachedItemMedia]
	flights     *flightGroup
	guard       *preloadGuard
	pool        *poolRuntime

	// Optional HTTP handler for /portal when accessed via proxy port (:8095/portal)
	portalHandler http.Handler
	lm            listenerManager
}

var (
	reEmbyPlay         = regexp.MustCompile(`(?i)^(?:/emby)?/(?:videos|items)/([^/]+)/(?:stream|original|download)`)
	reEmbyPlaybackInfo = regexp.MustCompile(`(?i)^(?:/emby)?/items/([^/]+)/playbackinfo$`)
	reAuthToken        = regexp.MustCompile(`(?i)Token="?([^",\s]+)"?`)
	reDirect115Share   = regexp.MustCompile(`^/d/115/share/(\d+)/([^/]+)/([^/]+)/([^/]+)(?:/(.*))?$`)
	reDirect115        = regexp.MustCompile(`^/d/115/(\d+)/([^/]+)(?:/(.*))?$`)
	reDirectShort      = regexp.MustCompile(`^/d/([a-zA-Z0-9]+)(?:\.[a-zA-Z0-9]+)?$`)
)

func NewService(st *store.Store, drivers DriverGetter, log *logger.Hub) *Service {
	return &Service{
		store:       st,
		drivers:     drivers,
		log:         log,
		httpCli:     &http.Client{Timeout: 12 * time.Second},
		directCache: newBoundedCache[string](1500),
		tokenUsers:  newBoundedCache[string](1000),
		itemMedia:   newBoundedCache[cachedItemMedia](2000),
		flights:     newFlightGroup(),
		guard:       newPreloadGuard(),
		pool:        newPoolRuntime(),
	}
}

// SetPortalHandler mounts the viewer self-service portal handler on the proxy port as well.
func (s *Service) SetPortalHandler(h http.Handler) {
	s.portalHandler = h
}

// HandleDirect115 handles /d/{pickcode}[.ext], /d/115/{accountID}/{pickcode}/{filename}, and /d/115/share/... requests.
// Supports optional ?uid=<embyUserID> and routes through the SkyProxy hybrid pool when enabled!
func (s *Service) HandleDirect115(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if ms := reDirect115Share.FindStringSubmatch(r.URL.Path); len(ms) >= 5 {
		s.handleDirect115Share(w, r, ms)
		return
	}
	var accountID int64
	var pickcode, fileName string
	if m := reDirect115.FindStringSubmatch(r.URL.Path); len(m) >= 3 {
		var err error
		accountID, err = strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			http.Error(w, "invalid account id", http.StatusBadRequest)
			return
		}
		pickcode, _ = url.PathUnescape(m[2])
		if len(m) >= 4 {
			fileName, _ = url.PathUnescape(m[3])
		}
	} else if ms := reDirectShort.FindStringSubmatch(r.URL.Path); len(ms) >= 2 {
		pickcode = ms[1]
		rawQ := strings.TrimSuffix(r.URL.RawQuery, "=")
		fileName = strings.TrimPrefix(rawQ, "/")
		if decoded, err := url.PathUnescape(fileName); err == nil {
			fileName = strings.TrimPrefix(decoded, "/")
		} else if decoded, err := url.QueryUnescape(fileName); err == nil {
			fileName = strings.TrimPrefix(decoded, "/")
		}
		fileName = strings.TrimSuffix(fileName, "=")
		// Strip query params if someone passed ?uid=... alongside filename
		if idx := strings.Index(fileName, "&"); idx > 0 {
			fileName = fileName[:idx]
		}
		if strings.HasPrefix(fileName, "uid=") || strings.HasPrefix(fileName, "UserId=") {
			fileName = ""
		}
		accountID = 1
		if fi, err := s.store.FindFileIndexByPickCode(pickcode); err == nil && fi.AccountID > 0 {
			accountID = fi.AccountID
			if fileName == "" {
				fileName = fi.Name
			}
		} else if pcfg, err := s.store.GetProxyConfig(); err == nil && pcfg.DefaultAcctID > 0 {
			accountID = pcfg.DefaultAcctID
		}
	} else {
		s.log.Warn("proxy", "直连路径无效: method=%s uri=%s ua=%s ip=%s", r.Method, r.URL.RequestURI(), r.UserAgent(), clientIPOnly(r.RemoteAddr))
		http.Error(w, "invalid 115 direct path", http.StatusBadRequest)
		return
	}

	pcfg, _ := s.store.GetProxyConfig()
	if pcfg == nil {
		pcfg = &model.ProxyConfig{DefaultAcctID: accountID, CacheTTLSec: 900, PassClientUA: true}
	}
	ua := r.UserAgent()
	if oriUA := strings.TrimSpace(r.Header.Get("X-Alist-OriUA")); oriUA != "" && (ua == "" || strings.HasPrefix(ua, "Go-http-client")) {
		ua = oriUA
	}
	if !pcfg.PassClientUA {
		ua = ""
	}

	if pcfg.EnableAntiPreload {
		_, hasCached := s.directCache.Get(fmt.Sprintf("main:%d|%s|%s", accountID, pickcode, ua))
		if blocked, reason := s.guard.CheckProbe(r, "d:"+pickcode, hasCached); blocked {
			s.pool.blockedPreloads.Add(1)
			s.recordLog("", fileName, pickcode, "", "", "拦截", time.Since(start).Milliseconds(), r, "blocked", reason)
			s.log.Warn("proxy", "直连被拦截: method=%s pickcode=%s ua=%s reason=%s", r.Method, pickcode, ua, reason)
			http.Error(w, reason, http.StatusTooManyRequests)
			return
		}
	}

	embyUID := r.URL.Query().Get("uid")
	if embyUID == "" {
		embyUID = r.URL.Query().Get("UserId")
	}

	res, err := s.ResolvePlayback(r.Context(), pcfg, PlaybackRequest{
		FileName:       fileName,
		SourceAcctID:   accountID,
		SourcePickCode: pickcode,
		EmbyUserID:     embyUID,
		ClientUA:       ua,
		ClientIP:       r.RemoteAddr,
	})
	if err != nil {
		s.recordLog("", fileName, pickcode, embyUID, "", "失败", time.Since(start).Milliseconds(), r, "error", err.Error())
		s.log.Warn("proxy", "直连解析失败: method=%s pickcode=%s ua=%s err=%v", r.Method, pickcode, ua, err)
		http.Error(w, "resolve 115 url failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	ms := time.Since(start).Milliseconds()
	s.recordLog("", fileName, pickcode, embyUID, res.AccountLabel, res.Tier, ms, r, "302", res.Detail)
	s.log.Info("proxy", "直连 302 [%s] %dms: method=%s pickcode=%s file=%s ua=%s ip=%s",
		res.Tier, ms, r.Method, pickcode, fileName, ua, clientIPOnly(r.RemoteAddr))
	writeCleanRedirect(w, res.DirectURL)
}

func (s *Service) handleDirect115Share(w http.ResponseWriter, r *http.Request, m []string) {
	start := time.Now()
	accountID, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		http.Error(w, "invalid account id", http.StatusBadRequest)
		return
	}
	shareCode, _ := url.PathUnescape(m[2])
	receiveCode, _ := url.PathUnescape(m[3])
	fileID, _ := url.PathUnescape(m[4])
	fileName := ""
	if len(m) >= 6 {
		fileName, _ = url.PathUnescape(m[5])
	}

	drv, err := s.drivers.Get(accountID)
	if err != nil {
		http.Error(w, "115 driver error: "+err.Error(), http.StatusBadGateway)
		return
	}
	saveCID := "0"
	if shCfg, err := s.store.GetShareSyncConfig(); err == nil && shCfg.ReceiveSaveCID != "" {
		saveCID = shCfg.ReceiveSaveCID
	}
	pickcode, err := drv.ReceiveShareFile(r.Context(), shareCode, receiveCode, fileID, saveCID)
	if err != nil || pickcode == "" {
		s.recordLog(fileID, fileName, shareCode, "", fmt.Sprintf("主账号#%d", accountID), "分享转存", time.Since(start).Milliseconds(), r, "error", "share receive failed")
		http.Error(w, fmt.Sprintf("share receive failed: %v", err), http.StatusBadGateway)
		return
	}
	pcfg, _ := s.store.GetProxyConfig()
	ua := r.UserAgent()
	if pcfg != nil && !pcfg.PassClientUA {
		ua = ""
	}
	ttl := 900 * time.Second
	if pcfg != nil && pcfg.CacheTTLSec > 0 {
		ttl = time.Duration(pcfg.CacheTTLSec) * time.Second
	}
	directURL, err := s.resolveDirectURL(r.Context(), accountID, pickcode, ua, ttl)
	if err != nil {
		s.recordLog(fileID, fileName, pickcode, "", fmt.Sprintf("主账号#%d", accountID), "分享转存", time.Since(start).Milliseconds(), r, "error", err.Error())
		http.Error(w, "resolve 115 share url failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	s.recordLog(fileID, fileName, pickcode, "", fmt.Sprintf("主账号#%d", accountID), "分享转存", time.Since(start).Milliseconds(), r, "302", "direct /d/115/share redirect")
	writeCleanRedirect(w, directURL)
}

// ServeHTTP serves the Emby / Jellyfin reverse proxy with PlaybackInfo rewriting and SkyProxy 302 interception.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Serve viewer self-service portal & invite signup if hit on proxy port (:8095/portal or :8095/emby-signup)
	if s.portalHandler != nil && (r.URL.Path == "/portal" || strings.HasPrefix(r.URL.Path, "/portal/") ||
		r.URL.Path == "/emby-signup" || strings.HasPrefix(r.URL.Path, "/emby-signup/") ||
		strings.HasPrefix(r.URL.Path, "/api/portal/")) {
		s.portalHandler.ServeHTTP(w, r)
		return
	}

	// Allow direct /d/... on proxy port
	if strings.HasPrefix(r.URL.Path, "/d/") {
		s.HandleDirect115(w, r)
		return
	}

	pcfg, err := s.store.GetProxyConfig()
	if err != nil || !pcfg.Enabled || pcfg.UpstreamURL == "" {
		http.Error(w, "302 proxy is not enabled or upstream_url is empty", http.StatusServiceUnavailable)
		return
	}

	upstream, err := url.Parse(pcfg.UpstreamURL)
	if err != nil {
		http.Error(w, "invalid upstream_url", http.StatusInternalServerError)
		return
	}

	// Intercept PlaybackInfo to cache pickcode & rewrite DirectStreamUrl / LAN STRM URLs
	if pcfg.RewritePlaybackInfo {
		if m := reEmbyPlaybackInfo.FindStringSubmatch(r.URL.Path); len(m) >= 2 {
			if s.proxyAndRewritePlaybackInfo(w, r, upstream, pcfg, m[1]) {
				return
			}
		}
	}

	// Intercept video playback streams for 302 redirect
	if m := reEmbyPlay.FindStringSubmatch(r.URL.Path); len(m) >= 2 {
		itemID := m[1]
		if redirected := s.tryInterceptPlayback(w, r, pcfg, itemID); redirected {
			return
		}
		if !pcfg.FallbackDirect {
			http.Error(w, "failed to resolve 302 direct link and fallback is disabled", http.StatusBadGateway)
			return
		}
	}

	rp := httputil.NewSingleHostReverseProxy(upstream)
	rp.Transport = s.httpCli.Transport
	rp.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, e error) {
		s.log.Warn("proxy", "上游反代失败 (%s): %v", req.URL.Path, e)
		http.Error(rw, "upstream proxy error: "+e.Error(), http.StatusBadGateway)
	}
	rp.ServeHTTP(w, r)
}

// proxyAndRewritePlaybackInfo forwards PlaybackInfo to upstream Emby, inspects MediaSources,
// caches (itemID -> pickcode/fileName), and rewrites LAN /d/ STRM URLs so Infuse & remote clients
// always stream through our 302 gateway carrying their Emby UserId.
func (s *Service) proxyAndRewritePlaybackInfo(w http.ResponseWriter, r *http.Request, upstream *url.URL, pcfg *model.ProxyConfig, itemID string) bool {
	var reqBody []byte
	if r.Body != nil {
		reqBody, _ = io.ReadAll(io.LimitReader(r.Body, 2<<20))
		r.Body = io.NopCloser(bytes.NewReader(reqBody))
	}

	targetURL := *upstream
	targetURL.Path = singleJoiningSlash(upstream.Path, r.URL.Path)
	targetURL.RawQuery = r.URL.RawQuery

	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL.String(), bytes.NewReader(reqBody))
	if err != nil {
		return false
	}
	copyHeader(upReq.Header, r.Header)
	upReq.Header.Del("Accept-Encoding") // request uncompressed JSON for rewriting

	resp, err := s.httpCli.Do(upReq)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return false
	}

	if resp.StatusCode != http.StatusOK || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
		copyHeader(w.Header(), resp.Header)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
		return true
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		copyHeader(w.Header(), resp.Header)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
		return true
	}

	embyUID := s.detectEmbyUserID(r.Context(), pcfg, r)
	clientTok := extractClientToken(r)
	if msList, ok := payload["MediaSources"].([]any); ok {
		modified := false
		for _, rawMS := range msList {
			ms, ok := rawMS.(map[string]any)
			if !ok {
				continue
			}
			mediaPath, _ := ms["Path"].(string)
			name, _ := ms["Name"].(string)
			if mediaPath == "" {
				continue
			}
			acctID, pickcode := s.extractAccountAndPickCode(pcfg, mediaPath)
			if pickcode == "" {
				continue
			}
			if acctID == 0 {
				acctID = pcfg.DefaultAcctID
			}
			// Warm itemMedia cache so subsequent /Videos/{id}/stream needs 0 upstream PlaybackInfo calls
			s.itemMedia.Set(itemID, cachedItemMedia{
				accountID: acctID,
				pickcode:  pickcode,
				fileName:  name,
				mediaPath: mediaPath,
			}, 15*time.Minute)

			// Rewrite DirectStreamUrl & HTTP STRM Path so remote/Infuse clients hit our proxy WITH UserId
			ext := filepath.Ext(name)
			if ext == "" {
				ext = ".mkv"
			}
			msID, _ := ms["Id"].(string)
			q := url.Values{}
			q.Set("Static", "true")
			if msID != "" {
				q.Set("MediaSourceId", msID)
			}
			if embyUID != "" {
				q.Set("UserId", embyUID)
			}
			if clientTok != "" {
				q.Set("api_key", clientTok)
			}
			relStream := fmt.Sprintf("/emby/Videos/%s/stream%s?%s", url.PathEscape(itemID), ext, q.Encode())
			ms["DirectStreamUrl"] = relStream
			ms["SupportsDirectStream"] = true
			ms["SupportsDirectPlay"] = true
			// If Path is an internal HTTP /d/... URL (e.g. LAN 192.168.1.100:9527/d/...), rewrite it to gateway URL
			// so Infuse-Direct won't bypass the gateway or fail remotely on a LAN IP.
			if strings.HasPrefix(strings.ToLower(mediaPath), "http://") || strings.HasPrefix(strings.ToLower(mediaPath), "https://") {
				gwBase := strings.TrimRight(pcfg.ExternalBaseURL, "/")
				if gwBase == "" && r.Host != "" {
					scheme := "http"
					if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
						scheme = "https"
					}
					gwBase = scheme + "://" + r.Host
				}
				if gwBase != "" {
					ms["Path"] = gwBase + relStream
				}
			}
			modified = true
		}
		if modified {
			if out, merr := json.Marshal(payload); merr == nil {
				body = out
			}
		}
	}

	copyHeader(w.Header(), resp.Header)
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
	return true
}

func (s *Service) tryInterceptPlayback(w http.ResponseWriter, r *http.Request, pcfg *model.ProxyConfig, itemID string) bool {
	start := time.Now()

	var accountID int64
	var pickcode, fileName, mediaPath string

	// Check PlaybackInfo warm cache first (saves an upstream round-trip!)
	if cm, ok := s.itemMedia.Get(itemID); ok && cm.pickcode != "" {
		accountID = cm.accountID
		pickcode = cm.pickcode
		fileName = cm.fileName
		mediaPath = cm.mediaPath
	} else {
		var err error
		mediaPath, fileName, err = s.fetchUpstreamItemPath(r.Context(), pcfg, itemID, r)
		if err != nil || mediaPath == "" {
			return false
		}
		accountID, pickcode = s.extractAccountAndPickCode(pcfg, mediaPath)
		if pickcode != "" {
			s.itemMedia.Set(itemID, cachedItemMedia{
				accountID: accountID,
				pickcode:  pickcode,
				fileName:  fileName,
				mediaPath: mediaPath,
			}, 15*time.Minute)
		}
	}

	if pickcode == "" {
		return false
	}
	if accountID == 0 {
		accountID = pcfg.DefaultAcctID
	}

	ua := r.UserAgent()
	if !pcfg.PassClientUA {
		ua = ""
	}

	embyUserID := s.detectEmbyUserID(r.Context(), pcfg, r)
	embyUsername := ""
	if embyUserID != "" {
		if eu, err := s.store.GetEmbyUserByEmbyID(embyUserID); err == nil {
			embyUsername = eu.Username
		}
	}

	// Anti-preload & probe guard (prevents Infuse-Library scans from triggering 115 429)
	if pcfg.EnableAntiPreload {
		if blocked, reason := s.guard.CheckProbe(r, itemID, false); blocked {
			s.pool.blockedPreloads.Add(1)
			s.recordLog(itemID, fileName, pickcode, embyUsername, "", "拦截", time.Since(start).Milliseconds(), r, "blocked", reason)
			http.Error(w, reason, http.StatusTooManyRequests)
			return true
		}
	}

	res, err := s.ResolvePlayback(r.Context(), pcfg, PlaybackRequest{
		ItemID:         itemID,
		FileName:       fileName,
		MediaPath:      mediaPath,
		SourceAcctID:   accountID,
		SourcePickCode: pickcode,
		EmbyUserID:     embyUserID,
		EmbyUsername:   embyUsername,
		ClientUA:       ua,
		ClientIP:       r.RemoteAddr,
	})
	if err != nil {
		s.recordLog(itemID, fileName, pickcode, embyUsername, "", "失败", time.Since(start).Milliseconds(), r, "fallback", err.Error())
		if pcfg.ForbidMainDirect {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return true
		}
		return false
	}

	ms := time.Since(start).Milliseconds()
	s.recordLog(itemID, fileName, pickcode, embyUsername, res.AccountLabel, res.Tier, ms, r, "302", res.Detail)
	s.log.Info("proxy", "302 命中 [%s] %dms: user=%s acct=%s item=%s file=%s",
		res.Tier, ms, embyUsername, res.AccountLabel, itemID, fileName)
	writeCleanRedirect(w, res.DirectURL)
	return true
}

func (s *Service) detectEmbyUserID(ctx context.Context, pcfg *model.ProxyConfig, r *http.Request) string {
	if uid := r.URL.Query().Get("UserId"); uid != "" {
		return uid
	}
	if uid := r.URL.Query().Get("userId"); uid != "" {
		return uid
	}
	if uid := r.Header.Get("X-Emby-User-Id"); uid != "" {
		return uid
	}

	clientTok := extractClientToken(r)
	if clientTok == "" || clientTok == pcfg.APIKey {
		return ""
	}

	if uid, ok := s.tokenUsers.Get(clientTok); ok {
		return uid
	}

	meURL := strings.TrimRight(pcfg.UpstreamURL, "/") + "/Users/Me?api_key=" + url.QueryEscape(clientTok)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, meURL, nil)
	if err != nil {
		return ""
	}
	resp, err := s.httpCli.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var me struct {
		Id string `json:"Id"`
	}
	if json.NewDecoder(resp.Body).Decode(&me) == nil && me.Id != "" {
		s.tokenUsers.Set(clientTok, me.Id, 5*time.Minute)
		return me.Id
	}
	return ""
}

func extractClientToken(r *http.Request) string {
	if tok := r.URL.Query().Get("api_key"); tok != "" {
		return tok
	}
	if tok := r.Header.Get("X-Emby-Token"); tok != "" {
		return tok
	}
	if tok := r.Header.Get("X-MediaBrowser-Token"); tok != "" {
		return tok
	}
	if m := reAuthToken.FindStringSubmatch(r.Header.Get("Authorization")); len(m) == 2 {
		return m[1]
	}
	return ""
}

func (s *Service) fetchUpstreamItemPath(ctx context.Context, pcfg *model.ProxyConfig, itemID string, origReq *http.Request) (string, string, error) {
	apiKey := pcfg.APIKey
	if apiKey == "" {
		apiKey = extractClientToken(origReq)
	}

	base := strings.TrimRight(pcfg.UpstreamURL, "/")
	infoURL := fmt.Sprintf("%s/Items/%s/PlaybackInfo?api_key=%s", base, url.PathEscape(itemID), url.QueryEscape(apiKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, infoURL, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := s.httpCli.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	var info struct {
		MediaSources []struct {
			Path string `json:"Path"`
			Name string `json:"Name"`
		} `json:"MediaSources"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", "", err
	}
	if len(info.MediaSources) == 0 {
		return "", "", fmt.Errorf("no media sources")
	}
	return info.MediaSources[0].Path, info.MediaSources[0].Name, nil
}

func (s *Service) extractAccountAndPickCode(pcfg *model.ProxyConfig, mediaPath string) (int64, string) {
	// Case 1: mediaPath itself is a /d/115/{acct}/{pickcode}/... or SkyStrm /d/{pickcode}[.ext]?/{name} URL
	if u, err := url.Parse(mediaPath); err == nil {
		if m := reDirect115.FindStringSubmatch(u.Path); len(m) >= 3 {
			aid, _ := strconv.ParseInt(m[1], 10, 64)
			pc, _ := url.PathUnescape(m[2])
			return aid, pc
		}
		if m := reDirectShort.FindStringSubmatch(u.Path); len(m) >= 2 {
			return pcfg.DefaultAcctID, m[1]
		}
	}

	// Case 2: Apply custom SkyProxy path mapping rules if configured
	mapped := mediaPath
	if pcfg.PathMappingRules != "" {
		mapped = ApplyPathMapping(mediaPath, pcfg.PathMappingRules)
		if sp, err := s.store.FindSHA1PoolByMediaPath(mapped); err == nil && sp.PickCode != "" {
			return sp.SourceAccountID, sp.PickCode
		}
	}

	// Case 3: mediaPath is a local .strm path -> map prefix and read .strm content or lookup file_index
	localPath := mapped
	if pcfg.MountPrefix != "" && strings.HasPrefix(localPath, pcfg.MountPrefix) {
		rel := strings.TrimPrefix(localPath, pcfg.MountPrefix)
		localPath = filepath.Join(pcfg.LocalSTRMRoot, filepath.FromSlash(rel))
	}

	if fi, err := s.store.FindFileIndexByLocalSTRM(localPath); err == nil && fi.PickCode != "" {
		return fi.AccountID, fi.PickCode
	}
	if strings.HasSuffix(strings.ToLower(localPath), ".strm") {
		if b, err := os.ReadFile(localPath); err == nil {
			line := strings.TrimSpace(string(b))
			if u, err := url.Parse(line); err == nil {
				if m := reDirect115.FindStringSubmatch(u.Path); len(m) >= 3 {
					aid, _ := strconv.ParseInt(m[1], 10, 64)
					pc, _ := url.PathUnescape(m[2])
					return aid, pc
				}
				if m := reDirectShort.FindStringSubmatch(u.Path); len(m) >= 2 {
					return pcfg.DefaultAcctID, m[1]
				}
			}
		}
	}
	return 0, ""
}

func (s *Service) resolveDirectURL(ctx context.Context, accountID int64, pickcode, ua string, ttl time.Duration) (string, error) {
	key := fmt.Sprintf("main:%d|%s|%s", accountID, pickcode, ua)
	if u, ok := s.directCache.Get(key); ok {
		return u, nil
	}
	drv, err := s.drivers.Get(accountID)
	if err != nil {
		return "", err
	}
	info, err := drv.GetDownloadURL(ctx, pickcode, ua)
	if err != nil {
		return "", err
	}
	s.directCache.Set(key, info.URL, ttl)
	return info.URL, nil
}

func (s *Service) recordLog(itemID, fileName, pickcode, embyUser, acctLabel, tier string, latencyMS int64, r *http.Request, status, detail string) {
	_ = s.store.AddProxyPlayLog(&model.ProxyPlayLog{
		ItemID:       itemID,
		FileName:     fileName,
		PickCode:     pickcode,
		ClientIP:     clientIPOnly(r.RemoteAddr),
		UserAgent:    r.UserAgent(),
		EmbyUser:     embyUser,
		AccountLabel: acctLabel,
		Tier:         tier,
		LatencyMS:    latencyMS,
		Status:       status,
		Detail:       detail,
	})
}

// writeCleanRedirect sends a minimal 302 Found response with no HTML body and no
// Content-Type: text/html header (matching nginx/SkyStrm behavior) so strict media
// players like VidHub/SenPlayer and Reel resolvers never misinterpret the redirect.
func writeCleanRedirect(w http.ResponseWriter, targetURL string) {
	w.Header().Set("Location", targetURL)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusFound)
}

func copyHeader(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		return a + "/" + b
	}
	return a + b
}
