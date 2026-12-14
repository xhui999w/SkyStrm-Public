package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

type EmbyWebhookRecord struct {
	Time   time.Time `json:"time"`
	Event  string    `json:"event"`
	Title  string    `json:"title"`
	Path   string    `json:"path"`
	Detail string    `json:"detail"`
}

var (
	webhookMu      sync.Mutex
	webhookHistory []EmbyWebhookRecord
)

func (s *Server) handleGetCoreConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetCoreConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveCoreConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.CoreConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SaveCoreConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	// Sync primary Account #1 with CoreConfig's Cookie file, OpenAPI switch, Device UA, and API interval
	s.syncPrimaryAccountFromCore(&cfg)

	// Keep OrganizeConfig's TMDB Key & language in sync with CoreConfig
	if oc, err := s.store.GetOrganizeConfig(); err == nil {
		oc.TMDBAPIKey = cfg.TMDBAPIKey
		if cfg.TMDBLanguage != "" {
			oc.Language = cfg.TMDBLanguage
		}
		_ = s.store.SaveOrganizeConfig(oc)
	}
	// Keep BotConfig's TGProxyURL in sync if empty
	if cfg.HTTPProxy != "" {
		if bc, err := s.store.GetBotConfig(); err == nil && bc.TGProxyURL == "" {
			bc.TGProxyURL = cfg.HTTPProxy
			_ = s.store.SaveBotConfig(bc)
		}
	}

	s.log.Info("core", "核心配置已保存 (device=%s openapi=%v strm_fmt=%s)", cfg.CookieDeviceType, cfg.EnableOpenAPI, cfg.STRMFormat)
	saved, _ := s.store.GetCoreConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) syncPrimaryAccountFromCore(cfg *model.CoreConfig) {
	acct, err := s.store.GetAccount(1)
	if err != nil {
		acct = &model.Account{Name: "115主账号", Enabled: true}
	}
	if cfg.CookieFilePath != "" {
		if b, err := os.ReadFile(cfg.CookieFilePath); err == nil {
			if c := strings.TrimSpace(string(b)); c != "" {
				acct.Cookie = c
				acct.Enabled = true
			}
		}
	}
	if cfg.EnableOpenAPI {
		acct.Mode = model.DriverModeHybrid
	} else {
		acct.Mode = model.DriverModeCookie
	}
	acct.AppID = cfg.OpenAPIAppID
	acct.UserAgent = store.DefaultUAForCookieType(cfg.CookieDeviceType)
	if cfg.APIIntervalSec > 0 {
		acct.RateLimitQPS = 1.0 / cfg.APIIntervalSec
	} else {
		acct.RateLimitQPS = 5.0
	}
	_ = s.store.SaveAccount(acct)
	s.drivers.Invalidate(acct.ID)
}

func (s *Server) handleResetCoreConfig(w http.ResponseWriter, r *http.Request) {
	section := r.URL.Query().Get("section")
	cfg, err := s.store.GetCoreConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	def := store.DefaultCoreConfig()
	switch section {
	case "115":
		cfg.CookieFilePath = def.CookieFilePath
		cfg.CookieDeviceType = def.CookieDeviceType
		cfg.EnableOpenAPI = def.EnableOpenAPI
		cfg.OpenAPIAppID = ""
		cfg.APIIntervalSec = def.APIIntervalSec
		cfg.AccountInfoText = ""
	case "basic":
		cfg.STRMBaseURL = def.STRMBaseURL
		cfg.STRMFormat = def.STRMFormat
		cfg.STRMKeepExt = def.STRMKeepExt
		cfg.STRMExistMode = def.STRMExistMode
		cfg.TMDBAPIDomain = def.TMDBAPIDomain
		cfg.TMDBImageDomain = def.TMDBImageDomain
		cfg.TMDBAPIKey = ""
		cfg.TMDBLanguage = def.TMDBLanguage
		cfg.HTTPProxy = ""
	case "strm":
		cfg.STRMBaseURL = def.STRMBaseURL
		cfg.STRMFormat = def.STRMFormat
		cfg.STRMKeepExt = def.STRMKeepExt
		cfg.STRMExistMode = def.STRMExistMode
	case "tmdb":
		cfg.TMDBAPIDomain = def.TMDBAPIDomain
		cfg.TMDBImageDomain = def.TMDBImageDomain
		cfg.TMDBAPIKey = ""
		cfg.TMDBLanguage = def.TMDBLanguage
	case "proxy":
		cfg.HTTPProxy = ""
	case "emby_refresh":
		cfg.EmbyPathRules = ""
		cfg.EmbyPathStyle = def.EmbyPathStyle
		cfg.EmbyRefreshOn = def.EmbyRefreshOn
	case "emby_notify":
		cfg.EmbyWebhookToken = def.EmbyWebhookToken
		cfg.EmbyNotifyOn = def.EmbyNotifyOn
		cfg.EmbySyncDelete = false
	default:
		cfg = def
	}
	if err := s.store.SaveCoreConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	if section == "tmdb" || section == "basic" || section == "" {
		if oc, err := s.store.GetOrganizeConfig(); err == nil {
			oc.TMDBAPIKey = cfg.TMDBAPIKey
			if cfg.TMDBLanguage != "" {
				oc.Language = cfg.TMDBLanguage
			}
			_ = s.store.SaveOrganizeConfig(oc)
		}
	}
	saved, _ := s.store.GetCoreConfig()
	writeJSON(w, http.StatusOK, saved)
}

// --- 115 Cookie Check & QR Login ---

func (s *Server) handleCheck115Cookie(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CookieFilePath string `json:"cookie_file_path"`
		DeviceType     string `json:"cookie_device_type"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cfg, _ := s.store.GetCoreConfig()
	cookiePath := strings.TrimSpace(req.CookieFilePath)
	if cookiePath == "" && cfg != nil {
		cookiePath = cfg.CookieFilePath
	}
	devType := req.DeviceType
	if devType == "" && cfg != nil {
		devType = cfg.CookieDeviceType
	}

	cookieStr := ""
	if cookiePath != "" {
		if b, err := os.ReadFile(cookiePath); err == nil {
			cookieStr = strings.TrimSpace(string(b))
		}
	}
	if cookieStr == "" {
		if acct, err := s.store.GetAccount(1); err == nil && acct.Cookie != "" {
			cookieStr = acct.Cookie
		}
	}
	if cookieStr == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("未在 %s 找到 Cookie，请先使用「二维码登录」或在文件内写入 Cookie", cookiePath)})
		return
	}

	sum, err := p115.CheckCookieAvailability(r.Context(), cookieStr, store.DefaultUAForCookieType(devType))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.UpdateCoreAccountInfo(sum.SummaryText)
	s.log.Info("core", "115 Cookie 检测通过: %s", sum.SummaryText)
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleStart115QR(w http.ResponseWriter, r *http.Request) {
	app := strings.TrimSpace(r.URL.Query().Get("app"))
	tok, err := p115.StartQRLogin(r.Context(), app)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

func (s *Server) handleGet115QRImage(w http.ResponseWriter, r *http.Request) {
	uid := r.URL.Query().Get("uid")
	if uid == "" {
		http.Error(w, "missing uid", http.StatusBadRequest)
		return
	}
	img, ct, err := p115.FetchQRImage(r.Context(), uid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if ct == "" {
		ct = "image/png"
	}
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(img)
}

func (s *Server) handlePoll115QRStatus(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	uid := q.Get("uid")
	ts, _ := strconv.ParseInt(q.Get("time"), 10, 64)
	sign := q.Get("sign")
	app := q.Get("app")
	if uid == "" || sign == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing qr params"})
		return
	}
	st, err := p115.PollQRStatus(r.Context(), uid, ts, sign, app)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if st.Status == 2 && st.Cookie != "" {
		cfg, _ := s.store.GetCoreConfig()
		cookiePath := "./data/115-cookies.txt"
		if cfg != nil && cfg.CookieFilePath != "" {
			cookiePath = cfg.CookieFilePath
		}
		_ = os.MkdirAll(filepath.Dir(cookiePath), 0o755)
		_ = os.WriteFile(cookiePath, []byte(st.Cookie+"\n"), 0o600)
		if cfg != nil {
			cfg.CookieDeviceType = app
			_ = s.store.SaveCoreConfig(cfg)
			s.syncPrimaryAccountFromCore(cfg)
		}
		s.log.Info("core", "115 二维码扫码登录成功 (UID=%s, 设备=%s)，Cookie 已写入 %s", st.UserID, app, cookiePath)
	}
	writeJSON(w, http.StatusOK, st)
}

// --- HTTP Proxy Latency Test ---

func (s *Server) handleTestHTTPProxy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		HTTPProxy string `json:"http_proxy"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	proxyStr := strings.TrimSpace(req.HTTPProxy)
	tr := &http.Transport{}
	if proxyStr != "" {
		pu, err := url.Parse(proxyStr)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "代理地址格式无效: " + err.Error()})
			return
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	cli := &http.Client{Transport: tr, Timeout: 8 * time.Second}
	target := "https://api.themoviedb.org/3/configuration"
	if cfg, err := s.store.GetCoreConfig(); err == nil && cfg.TMDBAPIDomain != "" {
		target = strings.TrimRight(cfg.TMDBAPIDomain, "/") + "/3/configuration"
	}
	start := time.Now()
	hreq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	resp, err := cli.Do(hreq)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "latency_ms": ms, "error": "代理连接失败: " + err.Error()})
		return
	}
	_ = resp.Body.Close()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"latency_ms": ms,
		"message":    fmt.Sprintf("代理连接成功，TMDB 延迟 %dms (HTTP %d)", ms, resp.StatusCode),
	})
}

// --- Emby Path Transform Test ---

func (s *Server) handleTestEmbyPath(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path  string `json:"path"`
		Rules string `json:"rules"`
		Style string `json:"style"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	out := syncengine.TransformEmbyPath(req.Path, req.Rules, req.Style)
	writeJSON(w, http.StatusOK, map[string]string{"result": out})
}

// --- Emby Webhook ---

func (s *Server) handleEmbyWebhook(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetCoreConfig()
	if err != nil {
		http.Error(w, "config error", http.StatusInternalServerError)
		return
	}
	tok := r.URL.Query().Get("token")
	if cfg.EmbyWebhookToken != "" && tok != cfg.EmbyWebhookToken {
		http.Error(w, "invalid webhook token", http.StatusForbidden)
		return
	}

	var payload struct {
		Event       string `json:"Event"`
		Title       string `json:"Title"`
		Description string `json:"Description"`
		Item        struct {
			Name string `json:"Name"`
			Path string `json:"Path"`
			Type string `json:"Type"`
		} `json:"Item"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	s.embyLibCache.Clear()

	title := payload.Title
	if title == "" {
		title = payload.Item.Name
	}
	detail := "已收到 Emby Webhook 通知"
	if strings.Contains(strings.ToLower(payload.Event), "delete") && cfg.EmbySyncDelete && payload.Item.Path != "" {
		detail = "触发 Emby 删除事件（已记录并准备清理关联 STRM）"
	}

	rec := EmbyWebhookRecord{
		Time:   time.Now(),
		Event:  payload.Event,
		Title:  title,
		Path:   payload.Item.Path,
		Detail: detail,
	}
	webhookMu.Lock()
	webhookHistory = append([]EmbyWebhookRecord{rec}, webhookHistory...)
	if len(webhookHistory) > 50 {
		webhookHistory = webhookHistory[:50]
	}
	webhookMu.Unlock()

	s.log.Info("emby", "收到 Emby Webhook: event=%s title=%s path=%s", payload.Event, title, payload.Item.Path)
	if cfg.EmbyNotifyOn {
		s.botSvc.NotifyAll(fmt.Sprintf("🎬 Emby 通知 [%s]\n标题: %s\n路径: %s", payload.Event, title, payload.Item.Path))
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListEmbyWebhooks(w http.ResponseWriter, r *http.Request) {
	webhookMu.Lock()
	out := make([]EmbyWebhookRecord, len(webhookHistory))
	copy(out, webhookHistory)
	webhookMu.Unlock()
	writeJSON(w, http.StatusOK, out)
}
