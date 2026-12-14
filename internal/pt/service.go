package pt

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
)

// PostUploadCallback is invoked after a PT download job finishes uploading to 115,
// typically wired to Server.scheduleSYPostTransfer to trigger Auto-Organize + STRM sync.
type PostUploadCallback func(targetCID, reason string) string

// Service coordinates PT site management, CookieCloud sync, daily check-in,
// multi-site search, qBittorrent download pushing, 115 direct upload, and seeding cleanup.
type Service struct {
	store      *store.Store
	drivers    *p115.Manager
	log        *logger.Hub
	onUploaded PostUploadCallback

	pollMu       sync.Mutex
	uploadSem    chan struct{}
	uploadingMu  sync.Mutex
	uploading    map[int64]bool
	transferSem  chan struct{}
	transferMu   sync.Mutex
	transferring map[int64]bool

	lastCheckinDay    string
	checkinPlanDay    string
	checkinPlanSeed   string
	checkinPlanTarget string
	lastCookieSync    time.Time
	mu                sync.Mutex
	appCtx            context.Context
}

func NewService(st *store.Store, drivers *p115.Manager, log *logger.Hub) *Service {
	return &Service{
		store:        st,
		drivers:      drivers,
		log:          log,
		uploadSem:    make(chan struct{}, 1), // sequential 115 uploads to protect disk I/O and 115 rate limit
		uploading:    make(map[int64]bool),
		transferSem:  make(chan struct{}, 1), // sequential TR verification to protect disk I/O
		transferring: make(map[int64]bool),
	}
}

func (s *Service) SetPostUploadCallback(fn PostUploadCallback) {
	s.mu.Lock()
	s.onUploaded = fn
	s.mu.Unlock()
}

// Start launches background schedulers for daily check-in, CookieCloud sync, and qBittorrent polling.
func (s *Service) Start(ctx context.Context) {
	s.mu.Lock()
	s.appCtx = ctx
	s.mu.Unlock()

	go s.runCheckinAndCookieLoop(ctx)
	go s.runDownloadPollLoop(ctx)
}

func (s *Service) baseCtx() context.Context {
	s.mu.Lock()
	c := s.appCtx
	s.mu.Unlock()
	if c != nil {
		return c
	}
	return context.Background()
}

func randIntN(maxExclusive int) int {
	if maxExclusive <= 1 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(maxExclusive)))
	if err != nil {
		return 0
	}
	return int(n.Int64())
}

// TodayCheckinTarget returns today's randomized HH:MM check-in target (stable for the day unless config changes).
func (s *Service) TodayCheckinTarget(cfg *model.PTConfig) string {
	if cfg == nil || !cfg.CheckinCronEnabled || strings.TrimSpace(cfg.CheckinTime) == "" {
		return ""
	}
	today := time.Now().Format("2006-01-02")
	seed := fmt.Sprintf("%s|%d", strings.TrimSpace(cfg.CheckinTime), cfg.CheckinRandomMinutes)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checkinPlanDay == today && s.checkinPlanSeed == seed && s.checkinPlanTarget != "" {
		return s.checkinPlanTarget
	}

	baseMin := parseHHMMMinutes(cfg.CheckinTime)
	if baseMin < 0 {
		return strings.TrimSpace(cfg.CheckinTime)
	}
	jitter := 0
	if cfg.CheckinRandomMinutes > 0 {
		jitter = randIntN(cfg.CheckinRandomMinutes + 1)
	}
	targetMin := baseMin + jitter
	if targetMin >= 23*60+59 {
		targetMin = 23*60 + 58
	}
	target := fmt.Sprintf("%02d:%02d", targetMin/60, targetMin%60)
	s.checkinPlanDay = today
	s.checkinPlanSeed = seed
	s.checkinPlanTarget = target
	return target
}

func parseHHMMMinutes(hhmm string) int {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 {
		return -1
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return -1
	}
	return h*60 + m
}

func (s *Service) runCheckinAndCookieLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			cfg, err := s.store.GetPTConfig()
			if err != nil || cfg == nil {
				continue
			}
			// 1. Daily auto check-in with randomized time window
			if cfg.CheckinCronEnabled && strings.TrimSpace(cfg.CheckinTime) != "" {
				today := now.Format("2006-01-02")
				hhmm := now.Format("15:04")
				target := s.TodayCheckinTarget(cfg)
				s.mu.Lock()
				alreadyRan := s.lastCheckinDay == today
				s.mu.Unlock()
				if !alreadyRan && target != "" && hhmm >= target {
					s.mu.Lock()
					s.lastCheckinDay = today
					s.mu.Unlock()
					go func() {
						runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
						defer cancel()
						res := s.checkinAllInternal(runCtx, true)
						loginRes := s.SimulateLoginAll(runCtx, true)
						if s.log != nil {
							s.log.Info("pt", "每日随机任务(%s)完成: 签到(成功 %d/已签 %d/失败 %d)，模拟登录(成功 %d/跳过 %d/异常 %d)",
								target, res.Success, res.Already, res.Failed, loginRes.Success, loginRes.Skipped, loginRes.Failed)
						}
					}()
				}
			}

			// 2. Periodic CookieCloud sync
			if cfg.CookieCloudAutoSync && cfg.CookieCloudUUID != "" && cfg.CookieCloudPassword != "" {
				interval := time.Duration(cfg.CookieCloudIntervalMin) * time.Minute
				if interval < 30*time.Minute {
					interval = 30 * time.Minute
				}
				s.mu.Lock()
				last := s.lastCookieSync
				s.mu.Unlock()
				if last.IsZero() && cfg.LastCookieSyncAt != nil {
					last = *cfg.LastCookieSyncAt
				}
				if last.IsZero() || time.Since(last) >= interval {
					s.mu.Lock()
					s.lastCookieSync = time.Now()
					s.mu.Unlock()
					go func() {
						runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
						defer cancel()
						if res, err := s.SyncCookieCloud(runCtx, false); err != nil {
							if s.log != nil {
								s.log.Warn("pt", "定时同步 CookieCloud 失败: %v", err)
							}
						} else if s.log != nil {
							s.log.Info("pt", "定时同步 CookieCloud 完成: 更新 %d 个站点（共发现 %d 个域名）", res.UpdatedSites, res.TotalDomains)
						}
					}()
				}
			}
		}
	}
}

func (s *Service) runDownloadPollLoop(ctx context.Context) {
	// Wait a short grace period on startup
	select {
	case <-ctx.Done():
		return
	case <-time.After(12 * time.Second):
	}
	for {
		interval := 60 * time.Second
		if cfg, err := s.store.GetPTConfig(); err == nil && cfg != nil && cfg.PollIntervalSec >= 15 {
			interval = time.Duration(cfg.PollIntervalSec) * time.Second
		}
		pollCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		_ = s.PollAndProcessJobs(pollCtx)
		cancel()

		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (s *Service) globalProxyURL() string {
	if s.store == nil {
		return ""
	}
	if cc, err := s.store.GetCoreConfig(); err == nil && cc != nil {
		return strings.TrimSpace(cc.HTTPProxy)
	}
	return ""
}

// SyncCookieCloudResult reports what CookieCloud sync updated/imported.
type SyncCookieCloudResult struct {
	TotalDomains  int      `json:"total_domains"`
	UpdatedSites  int      `json:"updated_sites"`
	ImportedSites int      `json:"imported_sites"`
	SiteNames     []string `json:"site_names"`
	Message       string   `json:"message"`
}

// SyncCookieCloud pulls cookies from the configured CookieCloud server, updates matching sites,
// and optionally creates new sites for any recognized Chinese PT preset found in CookieCloud.
func (s *Service) SyncCookieCloud(ctx context.Context, autoImport bool) (*SyncCookieCloudResult, error) {
	return s.SyncCookieCloudWithUA(ctx, autoImport, "")
}

// SyncCookieCloudWithUA is like SyncCookieCloud and also records a fallback browser User-Agent
// (from CookieCloud payload or the caller's browser) onto sites that have not configured a custom UA,
// which Cloudflare cf_clearance strictly requires to match.
func (s *Service) SyncCookieCloudWithUA(ctx context.Context, autoImport bool, fallbackUA string) (*SyncCookieCloudResult, error) {
	cfg, err := s.store.GetPTConfig()
	if err != nil {
		return nil, err
	}
	snap, err := FetchCookieCloudSnapshot(ctx, cfg.CookieCloudURL, cfg.CookieCloudUUID, cfg.CookieCloudPassword)
	if err != nil {
		_ = s.store.UpdatePTCookieSyncStatus("同步失败: " + err.Error())
		return nil, err
	}
	cookiesByDomain := snap.Cookies
	syncUA := strings.TrimSpace(snap.UserAgent)
	if syncUA == "" && looksLikeBrowserUA(fallbackUA) {
		syncUA = strings.TrimSpace(fallbackUA)
	}

	sites, err := s.store.ListPTSites()
	if err != nil {
		return nil, err
	}

	res := &SyncCookieCloudResult{TotalDomains: len(cookiesByDomain)}
	matchedExistingDomains := make(map[string]bool)

	// 1. Update all existing configured sites whose domain matches CookieCloud
	for _, site := range sites {
		if ck, ok := findCookieForSite(site.Domain, cookiesByDomain); ok {
			uaToSet := ""
			if strings.TrimSpace(snap.UserAgent) != "" {
				uaToSet = strings.TrimSpace(snap.UserAgent)
			} else if strings.TrimSpace(site.UserAgent) == "" && syncUA != "" {
				uaToSet = syncUA
			}
			if err := s.store.UpdatePTSiteCookie(site.ID, ck, uaToSet); err == nil {
				res.UpdatedSites++
				res.SiteNames = append(res.SiteNames, site.Name)
				matchedExistingDomains[store.NormalizePTDomain(site.Domain)] = true
			}
		}
	}

	// 2. Optionally auto-import recognized presets present in CookieCloud (cookies + localStorage for M-Team)
	if autoImport {
		importedPresets := make(map[string]bool)
		tryImport := func(dom, ck string) {
			preset, ok := MatchPresetByDomain(dom)
			if !ok || importedPresets[preset.Key] {
				return
			}
			// Require non-empty cookie for NexusPHP; allow localStorage-only discovery for M-Team (uses x-api-key)
			if strings.TrimSpace(ck) == "" && preset.SiteType != "mteam" {
				return
			}
			normDom := store.NormalizePTDomain(preset.Domain)
			if matchedExistingDomains[normDom] {
				return
			}
			// Double-check DB in case preset or alias already exists
			for _, checkDom := range append([]string{preset.Domain}, preset.Aliases...) {
				if existing, _ := s.store.FindPTSiteByDomain(checkDom); existing != nil {
					if strings.TrimSpace(ck) != "" {
						uaToSet := ""
						if strings.TrimSpace(snap.UserAgent) != "" {
							uaToSet = strings.TrimSpace(snap.UserAgent)
						} else if strings.TrimSpace(existing.UserAgent) == "" && syncUA != "" {
							uaToSet = syncUA
						}
						_ = s.store.UpdatePTSiteCookie(existing.ID, ck, uaToSet)
					}
					matchedExistingDomains[normDom] = true
					return
				}
			}
			importedPresets[preset.Key] = true
			minHours := preset.MinSeedHours
			if minHours <= 0 {
				minHours = cfg.DefaultMinSeedHours
			}
			if minHours <= 0 {
				minHours = 24
			}
			newSite := &model.PTSite{
				Name:           preset.Name,
				Domain:         preset.Domain,
				BaseURL:        preset.BaseURL,
				SiteType:       preset.SiteType,
				Cookie:         ck,
				UserAgent:      syncUA,
				CheckinEnabled: preset.CheckinEnabled,
				CheckinPath:    preset.CheckinPath,
				LoginEnabled:   true,
				SearchEnabled:  true,
				SearchPath:     preset.SearchPath,
				MinSeedHours:   minHours,
				Priority:       10,
				Enabled:        true,
			}
			if err := s.store.SavePTSite(newSite); err == nil {
				res.ImportedSites++
				res.SiteNames = append(res.SiteNames, preset.Name+"(新导入)")
				matchedExistingDomains[normDom] = true
			}
		}
		for dom, ck := range cookiesByDomain {
			tryImport(dom, ck)
		}
		for dom := range snap.LocalStorageDomains {
			tryImport(dom, cookiesByDomain[dom])
		}
	}

	res.Message = fmt.Sprintf("同步成功：扫描 %d 个域名，更新 %d 个站点，新导入 %d 个站点", res.TotalDomains, res.UpdatedSites, res.ImportedSites)
	_ = s.store.UpdatePTCookieSyncStatus(res.Message)
	if s.log != nil {
		s.log.Info("pt", "CookieCloud %s", res.Message)
	}
	return res, nil
}

func looksLikeBrowserUA(ua string) bool {
	u := strings.TrimSpace(ua)
	return len(u) >= 32 && len(u) <= 512 && strings.HasPrefix(u, "Mozilla/5.0 ") && !strings.Contains(strings.ToLower(u), "headless")
}

func mergeCookieHeaders(headers ...string) string {
	vals := make(map[string]string)
	order := make([]string, 0, 16)
	for _, h := range headers {
		for _, part := range strings.Split(h, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				continue
			}
			k := strings.TrimSpace(part[:eq])
			v := strings.TrimSpace(part[eq+1:])
			if k == "" {
				continue
			}
			if _, ok := vals[k]; !ok {
				order = append(order, k)
			}
			vals[k] = v
		}
	}
	parts := make([]string, 0, len(order))
	for _, k := range order {
		parts = append(parts, k+"="+vals[k])
	}
	return strings.Join(parts, "; ")
}

func findCookieForSite(siteDomain string, cookiesByDomain map[string]string) (string, bool) {
	norm := store.NormalizePTDomain(siteDomain)
	if norm == "" {
		return "", false
	}
	aliases := []string{norm}
	if p, ok := MatchPresetByDomain(norm); ok {
		aliases = append(aliases, store.NormalizePTDomain(p.Domain))
		for _, a := range p.Aliases {
			aliases = append(aliases, store.NormalizePTDomain(a))
		}
	}
	var matchedDoms []string
	for rawDom, ck := range cookiesByDomain {
		if strings.TrimSpace(ck) == "" {
			continue
		}
		for _, target := range aliases {
			if domainMatches(rawDom, target) {
				matchedDoms = append(matchedDoms, rawDom)
				break
			}
		}
	}
	if len(matchedDoms) == 0 {
		return "", false
	}
	// Sort shorter/parent domains first, exact site domain last so exact cookies take precedence
	sort.Slice(matchedDoms, func(i, j int) bool {
		di, dj := matchedDoms[i], matchedDoms[j]
		if di == norm && dj != norm {
			return false
		}
		if dj == norm && di != norm {
			return true
		}
		if len(di) != len(dj) {
			return len(di) < len(dj)
		}
		return di < dj
	})
	var headers []string
	for _, d := range matchedDoms {
		headers = append(headers, cookiesByDomain[d])
	}
	merged := mergeCookieHeaders(headers...)
	if merged == "" {
		return "", false
	}
	return merged, true
}

// CheckinSummary summarizes a batch check-in run.
type CheckinSummary struct {
	Total   int                  `json:"total"`
	Success int                  `json:"success"`
	Already int                  `json:"already"`
	Failed  int                  `json:"failed"`
	Items   []CheckinResultEntry `json:"items"`
}

type CheckinResultEntry struct {
	SiteID   int64  `json:"site_id"`
	SiteName string `json:"site_name"`
	Status   string `json:"status"`
	Message  string `json:"message"`
}

func isHardCheckinBlock(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, "http 404") ||
		strings.Contains(low, "cloudflare") ||
		strings.Contains(low, "http 403") ||
		strings.Contains(low, "http 503")
}

func (s *Service) recordCheckinWithBreaker(site *model.PTSite, cfg *model.PTConfig, st, msg string) (finalMsg string, autoPaused bool) {
	failCount := 0
	finalMsg = msg
	if st == "failed" {
		failCount = site.CheckinFailCount + 1
		threshold := 2
		if cfg != nil {
			threshold = cfg.CheckinAutoPauseFailures
		}
		if threshold > 0 && site.CheckinEnabled && (isHardCheckinBlock(msg) || failCount >= threshold) {
			autoPaused = true
			finalMsg = msg + "（已自动暂停签到，防风控）"
		}
	}
	_ = s.store.RecordPTSiteCheckin(site.ID, site.Name, st, finalMsg, failCount, autoPaused)
	return finalMsg, autoPaused
}

func (s *Service) CheckinOne(ctx context.Context, siteID int64) (*CheckinResultEntry, error) {
	site, err := s.store.GetPTSite(siteID)
	if err != nil {
		return nil, err
	}
	cfg, _ := s.store.GetPTConfig()
	st, msg, _ := CheckinSite(ctx, site, s.globalProxyURL())
	finalMsg, _ := s.recordCheckinWithBreaker(site, cfg, st, msg)
	if s.log != nil {
		s.log.Info("pt", "站点签到 [%s] -> %s: %s", site.Name, st, finalMsg)
	}
	return &CheckinResultEntry{
		SiteID:   site.ID,
		SiteName: site.Name,
		Status:   st,
		Message:  finalMsg,
	}, nil
}

func (s *Service) CheckinAll(ctx context.Context) *CheckinSummary {
	return s.checkinAllInternal(ctx, false)
}

func (s *Service) checkinAllInternal(ctx context.Context, scheduled bool) *CheckinSummary {
	sites, err := s.store.ListPTSites()
	summary := &CheckinSummary{}
	if err != nil {
		return summary
	}
	cfg, _ := s.store.GetPTConfig()
	proxyURL := s.globalProxyURL()
	first := true
	for _, site := range sites {
		if !site.Enabled || !site.CheckinEnabled {
			continue
		}
		if !first {
			// Human-like jitter between sites so trackers don't see robotic bursts
			var delay time.Duration
			if scheduled {
				delay = time.Duration(2000+randIntN(6000)) * time.Millisecond
			} else {
				delay = time.Duration(250+randIntN(500)) * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return summary
			case <-time.After(delay):
			}
		}
		first = false
		summary.Total++
		st, msg, _ := CheckinSite(ctx, &site, proxyURL)
		finalMsg, _ := s.recordCheckinWithBreaker(&site, cfg, st, msg)
		switch st {
		case "ok":
			summary.Success++
		case "already":
			summary.Already++
		default:
			summary.Failed++
		}
		summary.Items = append(summary.Items, CheckinResultEntry{
			SiteID:   site.ID,
			SiteName: site.Name,
			Status:   st,
			Message:  finalMsg,
		})
	}
	return summary
}

// LoginSummary summarizes a lightweight daily simulated login keep-alive run.
type LoginSummary struct {
	Total   int                  `json:"total"`
	Success int                  `json:"success"`
	Skipped int                  `json:"skipped"`
	Failed  int                  `json:"failed"`
	Items   []CheckinResultEntry `json:"items"`
}

func isSameLocalDay(t *time.Time, now time.Time) bool {
	if t == nil || t.IsZero() {
		return false
	}
	lt := t.In(now.Location())
	return lt.Year() == now.Year() && lt.YearDay() == now.YearDay()
}

// SimulateLoginAll performs lightweight once-per-day simulated login keep-alive for sites with LoginEnabled=true,
// automatically skipping any site that already succeeded in check-in or login today.
func (s *Service) SimulateLoginAll(ctx context.Context, scheduled bool) *LoginSummary {
	sites, err := s.store.ListPTSites()
	summary := &LoginSummary{}
	if err != nil {
		return summary
	}
	proxyURL := s.globalProxyURL()
	now := time.Now()
	firstReq := true
	for _, site := range sites {
		if !site.Enabled || !site.LoginEnabled {
			continue
		}
		summary.Total++
		todayChkOk := isSameLocalDay(site.LastCheckinAt, now) && (site.LastCheckinStatus == "ok" || site.LastCheckinStatus == "already")
		todayLoginOk := isSameLocalDay(site.LastLoginAt, now) && site.LastLoginStatus == "ok"
		if todayChkOk || todayLoginOk {
			summary.Skipped++
			summary.Items = append(summary.Items, CheckinResultEntry{
				SiteID:   site.ID,
				SiteName: site.Name,
				Status:   "already",
				Message:  "今日已登录，免重复访问",
			})
			continue
		}
		if !firstReq {
			var delay time.Duration
			if scheduled {
				delay = time.Duration(1500+randIntN(4000)) * time.Millisecond
			} else {
				delay = time.Duration(200+randIntN(350)) * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return summary
			case <-time.After(delay):
			}
		}
		firstReq = false
		res := SimulateLoginSite(ctx, &site, proxyURL)
		if res.OK {
			summary.Success++
			msg := "模拟登录成功 · " + res.Message
			_ = s.store.RecordPTSiteLogin(site.ID, "ok", msg)
			summary.Items = append(summary.Items, CheckinResultEntry{
				SiteID:   site.ID,
				SiteName: site.Name,
				Status:   "ok",
				Message:  msg,
			})
		} else {
			summary.Failed++
			_ = s.store.RecordPTSiteLogin(site.ID, "failed", res.Message)
			summary.Items = append(summary.Items, CheckinResultEntry{
				SiteID:   site.ID,
				SiteName: site.Name,
				Status:   "failed",
				Message:  res.Message,
			})
		}
	}
	return summary
}

// ProxyProbeReport summarizes automatic direct-vs-proxy detection for a single site.
type ProxyProbeReport struct {
	SiteID    int64  `json:"site_id"`
	SiteName  string `json:"site_name"`
	UseProxy  bool   `json:"use_proxy"`
	Changed   bool   `json:"changed"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	Message   string `json:"message"`
}

// AutoDetectProxyOne probes direct connectivity first and falls back to global HTTP proxy if needed,
// automatically updating the site's use_proxy setting to the working path.
func (s *Service) AutoDetectProxyOne(ctx context.Context, siteID int64) (*ProxyProbeReport, error) {
	site, err := s.store.GetPTSite(siteID)
	if err != nil {
		return nil, err
	}
	return s.probeAndChooseProxy(ctx, site, s.globalProxyURL()), nil
}

// AutoDetectProxyAll probes all enabled PT sites concurrently and selects optimal direct/proxy per site.
func (s *Service) AutoDetectProxyAll(ctx context.Context) []ProxyProbeReport {
	sites, err := s.store.ListPTSites()
	if err != nil || len(sites) == 0 {
		return []ProxyProbeReport{}
	}
	proxyURL := s.globalProxyURL()
	active := make([]model.PTSite, 0, len(sites))
	for _, st := range sites {
		if st.Enabled {
			active = append(active, st)
		}
	}
	out := make([]ProxyProbeReport, len(active))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, st := range active {
		idx := i
		site := st
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[idx] = *s.probeAndChooseProxy(ctx, &site, proxyURL)
		}()
	}
	wg.Wait()
	return out
}

func (s *Service) probeAndChooseProxy(ctx context.Context, site *model.PTSite, globalProxyURL string) *ProxyProbeReport {
	origProxy := site.UseProxy
	rep := &ProxyProbeReport{
		SiteID:   site.ID,
		SiteName: site.Name,
		UseProxy: origProxy,
	}

	directRes := ProbeSiteConnectivity(ctx, site, false, globalProxyURL)
	if directRes.OK {
		val := false
		if origProxy {
			_, _ = s.store.PatchPTSiteFlags(site.ID, nil, nil, nil, &val, nil, nil)
			rep.Changed = true
		}
		rep.UseProxy = false
		rep.OK = true
		rep.LatencyMs = directRes.LatencyMs
		rep.Message = fmt.Sprintf("直连正常 (%dms)", directRes.LatencyMs)
		if rep.Changed {
			rep.Message = fmt.Sprintf("已切换为直连 (%dms)", directRes.LatencyMs)
		}
		_ = s.store.RecordPTSiteLogin(site.ID, "ok", rep.Message)
		return rep
	}

	if strings.TrimSpace(globalProxyURL) == "" {
		rep.LatencyMs = directRes.LatencyMs
		rep.Message = "直连失败: " + directRes.Message + "（未配置全局 HTTP 代理）"
		_ = s.store.RecordPTSiteLogin(site.ID, "failed", rep.Message)
		return rep
	}

	proxyRes := ProbeSiteConnectivity(ctx, site, true, globalProxyURL)
	if proxyRes.OK {
		val := true
		if !origProxy {
			_, _ = s.store.PatchPTSiteFlags(site.ID, nil, nil, nil, &val, nil, nil)
			rep.Changed = true
		}
		rep.UseProxy = true
		rep.OK = true
		rep.LatencyMs = proxyRes.LatencyMs
		rep.Message = fmt.Sprintf("代理正常 (%dms)", proxyRes.LatencyMs)
		if rep.Changed {
			rep.Message = fmt.Sprintf("直连异常(%s)，已自动切换为走代理 (%dms)", directRes.Message, proxyRes.LatencyMs)
		}
		_ = s.store.RecordPTSiteLogin(site.ID, "ok", rep.Message)
		return rep
	}

	// If neither succeeded with valid login, prefer whichever side could reach the site cleanly (e.g. Cookie expired)
	if directRes.Reachable && !proxyRes.Reachable {
		val := false
		if origProxy {
			_, _ = s.store.PatchPTSiteFlags(site.ID, nil, nil, nil, &val, nil, nil)
			rep.Changed = true
		}
		rep.UseProxy = false
		rep.LatencyMs = directRes.LatencyMs
		rep.Message = "直连可达但" + directRes.Message
		_ = s.store.RecordPTSiteLogin(site.ID, "failed", rep.Message)
		return rep
	}
	if proxyRes.Reachable && !directRes.Reachable {
		val := true
		if !origProxy {
			_, _ = s.store.PatchPTSiteFlags(site.ID, nil, nil, nil, &val, nil, nil)
			rep.Changed = true
		}
		rep.UseProxy = true
		rep.LatencyMs = proxyRes.LatencyMs
		rep.Message = "代理可达但" + proxyRes.Message
		_ = s.store.RecordPTSiteLogin(site.ID, "failed", rep.Message)
		return rep
	}

	rep.LatencyMs = directRes.LatencyMs
	rep.Message = fmt.Sprintf("直连(%s) / 代理(%s) 均异常", directRes.Message, proxyRes.Message)
	_ = s.store.RecordPTSiteLogin(site.ID, "failed", rep.Message)
	return rep
}

// SearchAll concurrently searches all enabled PT sites with SearchEnabled=true.
func (s *Service) SearchAll(ctx context.Context, keyword string) ([]SearchResult, map[string]string) {
	return s.SearchSelected(ctx, keyword, nil, false)
}

// SearchSelected concurrently searches either the specified siteIDs (when non-empty) or all enabled SearchEnabled sites.
func (s *Service) SearchSelected(ctx context.Context, keyword string, siteIDs []int64, onlyFree bool) ([]SearchResult, map[string]string) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	sites, err := s.store.ListPTSites()
	if err != nil || len(sites) == 0 {
		return nil, nil
	}
	allowSet := make(map[int64]bool, len(siteIDs))
	for _, id := range siteIDs {
		if id > 0 {
			allowSet[id] = true
		}
	}
	active := make([]model.PTSite, 0, len(sites))
	for _, site := range sites {
		if len(allowSet) > 0 {
			if !allowSet[site.ID] {
				continue
			}
		} else if !site.Enabled || !site.SearchEnabled {
			continue
		}
		if strings.EqualFold(site.SiteType, "mteam") {
			if strings.TrimSpace(site.APIKey) == "" {
				continue
			}
		} else if strings.TrimSpace(site.Cookie) == "" {
			continue
		}
		if onlyFree {
			site.OnlyFree = true
		}
		active = append(active, site)
	}
	if len(active) == 0 {
		return nil, nil
	}

	proxyURL := s.globalProxyURL()
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []SearchResult
		errs    = make(map[string]string)
	)
	sem := make(chan struct{}, 5)
	for _, site := range active {
		st := site
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sCtx, cancel := context.WithTimeout(ctx, 14*time.Second)
			defer cancel()
			items, serr := SearchSite(sCtx, &st, keyword, proxyURL)
			mu.Lock()
			defer mu.Unlock()
			if serr != nil {
				errs[st.Name] = serr.Error()
				if s.log != nil {
					s.log.Warn("pt", "搜索站点 [%s] 失败: %v", st.Name, serr)
				}
				return
			}
			results = append(results, items...)
		}()
	}
	wg.Wait()

	// Sort by promo Free first, then seeders descending
	sort.SliceStable(results, func(i, j int) bool {
		pi := promoRank(results[i].Promo)
		pj := promoRank(results[j].Promo)
		if pi != pj {
			return pi > pj
		}
		if results[i].Seeders != results[j].Seeders {
			return results[i].Seeders > results[j].Seeders
		}
		return results[i].SizeBytes > results[j].SizeBytes
	})
	return results, errs
}

func promoRank(p string) int {
	switch p {
	case "2xFree":
		return 3
	case "Free":
		return 2
	case "50%", "2x50%", "30%":
		return 1
	default:
		return 0
	}
}

// PushToQBRequest specifies a PT torrent to push to qBittorrent and track through 115 upload & seeding.
type PushToQBRequest struct {
	SiteID       int64  `json:"site_id"`
	SiteName     string `json:"site_name"`
	Title        string `json:"title"`
	DownloadURL  string `json:"download_url"`
	SizeBytes    int64  `json:"size_bytes"`
	MinSeedHours int    `json:"min_seed_hours"`
	TargetCID    string `json:"target_cid"`
}

var reMagnetBTIH = regexp.MustCompile(`(?i)xt=urn:btih:([a-f0-9]{40})`)

// PushToQB downloads the .torrent file (authenticated with site credentials), submits it to qBittorrent,
// and creates a tracked PTDownloadJob in SQLite.
func (s *Service) PushToQB(ctx context.Context, req PushToQBRequest) (*model.PTDownloadJob, error) {
	req.DownloadURL = strings.TrimSpace(req.DownloadURL)
	req.Title = strings.TrimSpace(req.Title)
	if req.DownloadURL == "" {
		return nil, errors.New("缺少种子下载地址")
	}

	cfg, err := s.store.GetPTConfig()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.QBURL) == "" {
		return nil, errors.New("请先在「PT 管理 → PT 与 qB 配置」中配置 qBittorrent 地址和账号密码")
	}

	var site *model.PTSite
	if req.SiteID > 0 {
		site, _ = s.store.GetPTSite(req.SiteID)
	}
	siteName := strings.TrimSpace(req.SiteName)
	if site != nil {
		siteName = site.Name
	}

	minSeedHours := req.MinSeedHours
	if minSeedHours == 0 && site != nil && site.MinSeedHours != 0 {
		minSeedHours = site.MinSeedHours
	}
	if minSeedHours == 0 {
		minSeedHours = cfg.DefaultMinSeedHours
	}
	if minSeedHours == 0 {
		minSeedHours = 24
	}
	if minSeedHours < 0 {
		minSeedHours = -1
	}

	targetCID := strings.TrimSpace(req.TargetCID)
	if targetCID == "" {
		targetCID = strings.TrimSpace(cfg.UploadTargetCID)
	}
	if targetCID == "" {
		if orgCfg, oerr := s.store.GetOrganizeConfig(); oerr == nil && orgCfg != nil {
			targetCID = strings.TrimSpace(orgCfg.SourceCID)
		}
	}

	qb := NewQBClient(cfg.QBURL, cfg.QBUsername, cfg.QBPassword)
	if err := qb.Login(ctx); err != nil {
		return nil, err
	}

	category := strings.TrimSpace(cfg.QBCategory)
	if category == "" {
		category = "skystrm"
	}
	savePath := strings.TrimSpace(cfg.QBSavePath)
	tags := "skystrm"
	if siteName != "" {
		tags = "skystrm," + strings.ReplaceAll(siteName, ",", "_")
	}

	var infoHash string
	if strings.HasPrefix(strings.ToLower(req.DownloadURL), "magnet:") {
		if m := reMagnetBTIH.FindStringSubmatch(req.DownloadURL); len(m) > 1 {
			infoHash = strings.ToLower(m[1])
		}
		if err := qb.AddTorrentURL(ctx, req.DownloadURL, category, savePath, tags); err != nil {
			return nil, err
		}
	} else {
		fileName, data, err := DownloadTorrentBytes(ctx, site, req.DownloadURL, s.globalProxyURL())
		if err != nil {
			return nil, err
		}
		if h, herr := ComputeTorrentInfoHash(data); herr == nil {
			infoHash = strings.ToLower(h)
		}
		if err := qb.AddTorrentBytes(ctx, fileName, data, category, savePath, tags); err != nil {
			return nil, err
		}
	}

	if req.Title == "" {
		req.Title = "PT 种子任务"
	}
	if infoHash != "" {
		if existing, _ := s.store.FindPTDownloadJobByHash(infoHash); existing != nil && existing.Status != "cleaned" {
			return existing, nil
		}
	}

	job := &model.PTDownloadJob{
		SiteID:       req.SiteID,
		SiteName:     siteName,
		Title:        req.Title,
		TorrentHash:  infoHash,
		DownloadURL:  req.DownloadURL,
		SizeBytes:    req.SizeBytes,
		SavePath:     savePath,
		TargetCID:    targetCID,
		Status:       "downloading",
		MinSeedHours: minSeedHours,
	}
	if err := s.store.CreatePTDownloadJob(job); err != nil {
		return nil, err
	}
	if s.log != nil {
		s.log.Info("pt", "已推送种子到 qBittorrent: [%s] %s (保种要求 %dh, hash=%s)", siteName, job.Title, minSeedHours, infoHash)
	}
	return job, nil
}

// TestQBConnection verifies qBittorrent connectivity and returns its version string.
func (s *Service) TestQBConnection(ctx context.Context, qbURL, username, password string) (string, error) {
	if password == "" {
		if cfg, err := s.store.GetPTConfig(); err == nil && cfg != nil && strings.TrimSpace(qbURL) == strings.TrimSpace(cfg.QBURL) {
			password = cfg.QBPassword
		}
	}
	qb := NewQBClient(qbURL, username, password)
	if err := qb.Login(ctx); err != nil {
		return "", err
	}
	return qb.Version(ctx)
}

// TestTRConnection verifies Transmission RPC connectivity and returns its session info.
func (s *Service) TestTRConnection(ctx context.Context, trURL, username, password string) (*TRSessionInfo, error) {
	if password == "" {
		if cfg, err := s.store.GetPTConfig(); err == nil && cfg != nil && NormalizeTRRPCURL(trURL) == NormalizeTRRPCURL(cfg.TRURL) {
			password = cfg.TRPassword
		}
	}
	tr := NewTRClient(trURL, username, password)
	return tr.SessionGet(ctx)
}

// PollAndProcessJobs synchronizes active jobs with qBittorrent, kicks off 115 uploads on completion,
// and cleans up torrents that have fulfilled their minimum seeding hours when AutoDeleteAfterSeed is enabled.
func (s *Service) PollAndProcessJobs(ctx context.Context) error {
	if !s.pollMu.TryLock() {
		return nil
	}
	defer s.pollMu.Unlock()

	cfg, err := s.store.GetPTConfig()
	if err != nil || cfg == nil {
		return err
	}
	jobs, err := s.store.ListActivePTDownloadJobs()
	if err != nil {
		return err
	}

	var qb *QBClient
	byHash := make(map[string]QBTorrentInfo)
	byName := make(map[string]QBTorrentInfo)
	needTR := false
	for _, j := range jobs {
		if j.SeedingClient == "tr" {
			needTR = true
		}
	}
	if strings.TrimSpace(cfg.QBURL) != "" {
		qb = NewQBClient(cfg.QBURL, cfg.QBUsername, cfg.QBPassword)
		torrents, qerr := qb.ListTorrents(ctx, "", "")
		if qerr != nil {
			return qerr
		}
		for _, t := range torrents {
			byHash[strings.ToLower(t.Hash)] = t
			byName[strings.ToLower(strings.TrimSpace(t.Name))] = t
		}

		// Auto-discover torrents added directly in qBittorrent (e.g. manual .torrent upload / external tool)
		// that have never been recorded in pt_download_jobs yet.
		knownHashes, herr := s.store.ListAllPTDownloadJobHashes()
		if herr == nil {
			activeHashlessNames := make(map[string]bool)
			for _, j := range jobs {
				if j.TorrentHash == "" && strings.TrimSpace(j.Title) != "" {
					activeHashlessNames[strings.ToLower(strings.TrimSpace(j.Title))] = true
				}
			}
			var cachedSites []model.PTSite
			sitesLoaded := false
			defaultTargetCID := strings.TrimSpace(cfg.UploadTargetCID)
			if defaultTargetCID == "" {
				if orgCfg, oerr := s.store.GetOrganizeConfig(); oerr == nil && orgCfg != nil {
					defaultTargetCID = strings.TrimSpace(orgCfg.SourceCID)
				}
			}
			for _, t := range torrents {
				h := strings.ToLower(strings.TrimSpace(t.Hash))
				if h == "" || knownHashes[h] {
					continue
				}
				lowName := strings.ToLower(strings.TrimSpace(t.Name))
				if lowName != "" && activeHashlessNames[lowName] {
					continue
				}
				if !sitesLoaded {
					cachedSites, _ = s.store.ListPTSites()
					sitesLoaded = true
				}
				siteID, siteName, minHours := inferSiteForExternalTorrent(t, cachedSites, cfg)
				contentPath := strings.TrimSpace(t.ContentPath)
				if contentPath == "" && t.SavePath != "" && t.Name != "" {
					contentPath = path.Join(t.SavePath, t.Name)
				}
				mappedLocal := MapLocalPath(contentPath, cfg.QBLocalPathPrefix, cfg.SkyLocalPathPrefix)
				newJob := &model.PTDownloadJob{
					SiteID:         siteID,
					SiteName:       siteName,
					Title:          strings.TrimSpace(t.Name),
					TorrentHash:    h,
					SizeBytes:      t.Size,
					SavePath:       t.SavePath,
					LocalPath:      mappedLocal,
					TargetCID:      defaultTargetCID,
					Status:         "downloading",
					Progress:       t.Progress,
					MinSeedHours:   minHours,
					SeedingSeconds: t.SeedingTime,
					SeedingClient:  "qb",
				}
				if cerr := s.store.CreatePTDownloadJob(newJob); cerr == nil {
					knownHashes[h] = true
					jobs = append(jobs, *newJob)
					if s.log != nil {
						s.log.Info("pt", "已自动发现并纳管 qBittorrent 任务: [%s] %s (进度 %.0f%%)", siteName, newJob.Title, t.Progress*100)
					}
				}
			}
		}
	}

	if len(jobs) == 0 {
		return nil
	}

	var tr *TRClient
	trByHash := make(map[string]TRTorrentInfo)
	trLoaded := false
	if needTR && strings.TrimSpace(cfg.TRURL) != "" {
		tr = NewTRClient(cfg.TRURL, cfg.TRUsername, cfg.TRPassword)
		if trList, terr := tr.ListTorrents(ctx, nil); terr == nil {
			trLoaded = true
			for _, t := range trList {
				trByHash[strings.ToLower(strings.TrimSpace(t.HashString))] = t
			}
		} else if s.log != nil {
			s.log.Warn("pt", "轮询 Transmission 保种状态失败: %v", terr)
		}
	}

	for i := range jobs {
		job := jobs[i]

		// Handle jobs that have already been transferred to Transmission for seeding
		if job.SeedingClient == "tr" {
			if !trLoaded || tr == nil {
				continue
			}
			trTor, ok := trByHash[strings.ToLower(job.TorrentHash)]
			if !ok {
				if job.Status == "seeding" {
					now := time.Now()
					job.Status = "cleaned"
					job.CleanedAt = &now
					_ = s.store.UpdatePTDownloadJob(&job)
					if s.log != nil {
						s.log.Info("pt", "检测到保种任务已在 Transmission 中移除，已标记为已清理: %s", job.Title)
					}
				}
				continue
			}
			changed := false
			if trTor.SecondsSeeding != job.SeedingSeconds {
				job.SeedingSeconds = trTor.SecondsSeeding
				changed = true
			}
			// MinSeedHours < 0 means permanent seeding (never auto-delete)
			if job.Status == "seeding" && job.MinSeedHours >= 0 && (!cfg.AutoUploadEnabled || job.UploadedAt != nil) && cfg.AutoDeleteAfterSeed {
				requiredSec := int64(job.MinSeedHours) * 3600
				if requiredSec < 0 {
					requiredSec = 0
				}
				if trTor.SecondsSeeding >= requiredSec {
					if rerr := tr.RemoveTorrent(ctx, []any{trTor.HashString}, cfg.DeleteTorrentFiles); rerr != nil {
						if s.log != nil {
							s.log.Warn("pt", "保种达标但删除 TR 种子失败 [%s]: %v", job.Title, rerr)
						}
					} else {
						now := time.Now()
						job.Status = "cleaned"
						job.CleanedAt = &now
						changed = true
						if s.log != nil {
							s.log.Info("pt", "TR 保种达标（已做种 %.1fh >= %dh），已自动清理: %s", float64(trTor.SecondsSeeding)/3600.0, job.MinSeedHours, job.Title)
						}
					}
				}
			}
			if changed {
				_ = s.store.UpdatePTDownloadJob(&job)
			}
			continue
		}

		if qb == nil {
			continue
		}
		var tor QBTorrentInfo
		var ok bool
		if job.TorrentHash != "" {
			tor, ok = byHash[strings.ToLower(job.TorrentHash)]
		} else if job.Title != "" {
			tor, ok = byName[strings.ToLower(strings.TrimSpace(job.Title))]
			if ok {
				job.TorrentHash = strings.ToLower(tor.Hash)
			}
		}
		if !ok {
			// Do not modify while a 115 upload or TR transfer is actively running
			if job.TRTransferStatus == "transferring" || job.Status == "uploading" {
				continue
			}
			// If an incomplete download was manually deleted in qBittorrent, remove the orphaned job record.
			// Keep a 60s grace window for freshly-pushed torrents (progress == 0) in case qB is still registering them.
			if job.Status == "queued" || job.Status == "downloading" {
				if job.Progress > 0 || time.Since(job.CreatedAt) >= 60*time.Second {
					if derr := s.store.DeletePTDownloadJob(job.ID); derr == nil && s.log != nil {
						s.log.Info("pt", "检测到任务已在 qBittorrent 中手动删除，已同步移除记录: %s", job.Title)
					}
				}
				continue
			}
			// If seeding torrent was manually removed from qB, mark cleaned
			if job.Status == "seeding" {
				now := time.Now()
				job.Status = "cleaned"
				job.CleanedAt = &now
				_ = s.store.UpdatePTDownloadJob(&job)
				if s.log != nil {
					s.log.Info("pt", "检测到保种任务已在 qBittorrent 中移除，已标记为已清理: %s", job.Title)
				}
			}
			continue
		}

		changed := false
		if tor.Size > 0 && job.SizeBytes != tor.Size {
			job.SizeBytes = tor.Size
			changed = true
		}
		if tor.Progress != job.Progress {
			job.Progress = tor.Progress
			changed = true
		}
		if tor.SeedingTime != job.SeedingSeconds {
			job.SeedingSeconds = tor.SeedingTime
			changed = true
		}
		if tor.SavePath != "" && job.SavePath != tor.SavePath {
			job.SavePath = tor.SavePath
			changed = true
		}

		contentPath := strings.TrimSpace(tor.ContentPath)
		if contentPath == "" && tor.SavePath != "" && tor.Name != "" {
			contentPath = path.Join(tor.SavePath, tor.Name)
		}
		mappedLocal := MapLocalPath(contentPath, cfg.QBLocalPathPrefix, cfg.SkyLocalPathPrefix)
		if mappedLocal != "" && job.LocalPath != mappedLocal {
			job.LocalPath = mappedLocal
			changed = true
		}

		// Transition queued/downloading -> completed -> upload to 115 (or seeding + optional TR auto-transfer)
		if (job.Status == "queued" || job.Status == "downloading") && tor.Progress >= 0.9999 {
			now := time.Now()
			if job.DownloadedAt == nil {
				job.DownloadedAt = &now
			}
			job.Progress = 1.0
			changed = true
			if cfg.AutoUploadEnabled {
				job.Status = "uploading"
				job.ErrorMsg = ""
				_ = s.store.UpdatePTDownloadJob(&job)
				s.enqueueUpload(job.ID)
				continue
			}
			job.Status = "seeding"
			_ = s.store.UpdatePTDownloadJob(&job)
			if cfg.TREnabled && cfg.AutoTransferToTR && strings.TrimSpace(cfg.TRURL) != "" {
				s.enqueueTRTransfer(job.ID)
			}
			continue
		}

		// Automatic rapid-upload retry for held jobs (bandwidth protection mode)
		if job.Status == "rapid_hold" && job.NextRapidRetryAt != nil && !time.Now().Before(*job.NextRapidRetryAt) {
			job.Status = "uploading"
			job.NextRapidRetryAt = nil
			job.ErrorMsg = ""
			_ = s.store.UpdatePTDownloadJob(&job)
			s.enqueueUpload(job.ID)
			continue
		}

		// Seeding cleanup check (MinSeedHours < 0 means permanent seeding, never auto-delete)
		if job.Status == "seeding" && job.MinSeedHours >= 0 && job.UploadedAt != nil && cfg.AutoDeleteAfterSeed {
			requiredSec := int64(job.MinSeedHours) * 3600
			if requiredSec < 0 {
				requiredSec = 0
			}
			if tor.SeedingTime >= requiredSec {
				if err := qb.DeleteTorrents(ctx, []string{tor.Hash}, cfg.DeleteTorrentFiles); err != nil {
					if s.log != nil {
						s.log.Warn("pt", "保种达标但删除 qB 种子失败 [%s]: %v", job.Title, err)
					}
				} else {
					now := time.Now()
					job.Status = "cleaned"
					job.CleanedAt = &now
					changed = true
					if s.log != nil {
						s.log.Info("pt", "保种达标（已做种 %.1fh >= %dh），已自动从 qB 清理: %s", float64(tor.SeedingTime)/3600.0, job.MinSeedHours, job.Title)
					}
				}
			}
		}

		if changed {
			_ = s.store.UpdatePTDownloadJob(&job)
		}
	}
	return nil
}

// inferSiteForExternalTorrent identifies the PT site and minimum seeding hours for a torrent added directly in qBittorrent.
func inferSiteForExternalTorrent(t QBTorrentInfo, sites []model.PTSite, cfg *model.PTConfig) (siteID int64, siteName string, minSeedHours int) {
	defHours := 24
	if cfg != nil && cfg.DefaultMinSeedHours != 0 {
		defHours = cfg.DefaultMinSeedHours
	}
	resolveHours := func(siteHours int) int {
		if siteHours != 0 {
			return siteHours
		}
		return defHours
	}

	// 1. Match qBittorrent tags against configured site names/domains
	if strings.TrimSpace(t.Tags) != "" {
		for _, rawTag := range strings.Split(t.Tags, ",") {
			tag := strings.TrimSpace(rawTag)
			if tag == "" || strings.EqualFold(tag, "skystrm") {
				continue
			}
			for _, st := range sites {
				normName := strings.ReplaceAll(st.Name, ",", "_")
				if strings.EqualFold(tag, st.Name) || strings.EqualFold(tag, normName) || strings.EqualFold(tag, st.Domain) {
					return st.ID, st.Name, resolveHours(st.MinSeedHours)
				}
			}
		}
	}

	// 2. Match tracker URL hostname against configured sites or built-in presets
	if trStr := strings.TrimSpace(t.Tracker); trStr != "" {
		if u, err := url.Parse(trStr); err == nil && u.Hostname() != "" {
			host := strings.ToLower(strings.TrimSpace(u.Hostname()))
			candidates := []string{host}
			for _, pfx := range []string{"tracker.", "announce.", "t.", "tp.", "tr.", "www."} {
				if strings.HasPrefix(host, pfx) {
					candidates = append(candidates, strings.TrimPrefix(host, pfx))
				}
			}
			for _, cand := range candidates {
				for _, st := range sites {
					dom := store.NormalizePTDomain(st.Domain)
					if dom != "" && (cand == dom || strings.HasSuffix(cand, "."+dom)) {
						return st.ID, st.Name, resolveHours(st.MinSeedHours)
					}
				}
			}
			for _, cand := range candidates {
				if p, ok := MatchPresetByDomain(cand); ok {
					for _, st := range sites {
						if store.NormalizePTDomain(st.Domain) == store.NormalizePTDomain(p.Domain) {
							return st.ID, st.Name, resolveHours(st.MinSeedHours)
						}
					}
					return 0, p.Name, resolveHours(p.MinSeedHours)
				}
			}
		}
	}

	// 3. Fallback: match common PT internal release group suffix in torrent name (e.g. -PigoWeb -> PigGo)
	lowTitle := strings.ToLower(strings.TrimSpace(t.Name))
	groupPresetMap := []struct {
		suffix    string
		presetKey string
	}{
		{"-pigoweb", "piggo"}, {"-piggo", "piggo"},
		{"-mteam", "mteam"}, {"-mt", "mteam"},
		{"-ourbits", "ourbits"}, {"-pbk", "ourbits"}, {"-obweb", "ourbits"},
		{"-hds", "hdsky"}, {"-hdsky", "hdsky"}, {"-hdsweb", "hdsky"},
		{"-chd", "chdbits"}, {"-chdbits", "chdbits"}, {"-chdweb", "chdbits"},
		{"-hhweb", "hhclub"}, {"-hhan", "hhclub"},
		{"-pter", "pterclub"}, {"-pterweb", "pterclub"},
		{"-frds", "keepfrds"},
		{"-hdh", "hdhome"}, {"-hdhweb", "hdhome"},
		{"-audiences", "audiences"}, {"-audweb", "audiences"},
		{"-ttg", "ttg"}, {"-ngb", "ttg"},
		{"-cmct", "ssd"},
	}
	for _, gm := range groupPresetMap {
		if strings.HasSuffix(lowTitle, gm.suffix) || strings.Contains(lowTitle, gm.suffix+".") {
			for _, p := range BuiltinSitePresets {
				if p.Key == gm.presetKey {
					for _, st := range sites {
						if store.NormalizePTDomain(st.Domain) == store.NormalizePTDomain(p.Domain) {
							return st.ID, st.Name, resolveHours(st.MinSeedHours)
						}
					}
					return 0, p.Name, resolveHours(p.MinSeedHours)
				}
			}
		}
	}

	return 0, "qB 外部下载", defHours
}

// MapLocalPath maps a qBittorrent container path to the corresponding path inside SkyStrm container.
func MapLocalPath(qbPath, qbPrefix, skyPrefix string) string {
	p := strings.ReplaceAll(strings.TrimSpace(qbPath), "\\", "/")
	if p == "" {
		return ""
	}
	qp := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(qbPrefix), "\\", "/"), "/")
	sp := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(skyPrefix), "\\", "/"), "/")
	if qp != "" && sp != "" && (p == qp || strings.HasPrefix(p, qp+"/")) {
		return sp + strings.TrimPrefix(p, qp)
	}
	return p
}

func (s *Service) enqueueUpload(jobID int64) {
	s.uploadingMu.Lock()
	if s.uploading[jobID] {
		s.uploadingMu.Unlock()
		return
	}
	s.uploading[jobID] = true
	s.uploadingMu.Unlock()

	go func() {
		defer func() {
			s.uploadingMu.Lock()
			delete(s.uploading, jobID)
			s.uploadingMu.Unlock()
		}()
		s.uploadSem <- struct{}{}
		defer func() { <-s.uploadSem }()
		s.runUploadJob(s.baseCtx(), jobID)
	}()
}

// RetryUploadJob triggers a manual upload retry for a job.
func (s *Service) RetryUploadJob(ctx context.Context, jobID int64, forceReal bool) error {
	job, err := s.store.GetPTDownloadJob(jobID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(job.LocalPath) == "" {
		// Try refreshing from qB once first
		_ = s.PollAndProcessJobs(ctx)
		job, err = s.store.GetPTDownloadJob(jobID)
		if err != nil {
			return err
		}
	}
	if strings.TrimSpace(job.LocalPath) == "" {
		return errors.New("未获取到该任务的本地文件路径，请确认 qBittorrent 已完成下载且目录映射正确")
	}
	job.Status = "uploading"
	job.ErrorMsg = ""
	job.UploadProgress = 0
	job.NextRapidRetryAt = nil
	if forceReal {
		job.ForceRealUpload = true
	}
	if err := s.store.UpdatePTDownloadJob(job); err != nil {
		return err
	}
	s.enqueueUpload(job.ID)
	return nil
}

// CleanupJob removes the torrent (and optionally local files) from its active seeding client (qB or TR) and marks the job cleaned.
func (s *Service) CleanupJob(ctx context.Context, jobID int64, deleteFiles bool) error {
	job, err := s.store.GetPTDownloadJob(jobID)
	if err != nil {
		return err
	}
	cfg, err := s.store.GetPTConfig()
	if err != nil {
		return err
	}
	if job.TorrentHash != "" {
		if job.SeedingClient == "tr" {
			if strings.TrimSpace(cfg.TRURL) != "" {
				tr := NewTRClient(cfg.TRURL, cfg.TRUsername, cfg.TRPassword)
				if err := tr.RemoveTorrent(ctx, []any{job.TorrentHash}, deleteFiles); err != nil {
					return err
				}
			}
		} else if strings.TrimSpace(cfg.QBURL) != "" {
			qb := NewQBClient(cfg.QBURL, cfg.QBUsername, cfg.QBPassword)
			if err := qb.DeleteTorrents(ctx, []string{job.TorrentHash}, deleteFiles); err != nil {
				return err
			}
		}
	}
	now := time.Now()
	job.Status = "cleaned"
	job.CleanedAt = &now
	return s.store.UpdatePTDownloadJob(job)
}

type localVideoEntry struct {
	FullPath string
	RelDir   string
	Size     int64
}

func (s *Service) runUploadJob(ctx context.Context, jobID int64) {
	job, err := s.store.GetPTDownloadJob(jobID)
	if err != nil {
		return
	}
	fail := func(msg string) {
		job.Status = "failed"
		job.ErrorMsg = msg
		_ = s.store.UpdatePTDownloadJob(job)
		if s.log != nil {
			s.log.Error("pt", "上传任务 #%d [%s] 失败: %s", job.ID, job.Title, msg)
		}
	}

	cfg, err := s.store.GetPTConfig()
	if err != nil {
		fail("读取 PT 配置失败: " + err.Error())
		return
	}

	localPath := strings.TrimSpace(job.LocalPath)
	if localPath == "" {
		fail("本地文件路径为空")
		return
	}
	stat, err := os.Stat(localPath)
	if err != nil {
		fail(fmt.Sprintf("SkyStrm 容器无法访问本地文件 %s（请检查 Docker 挂载卷与路径映射）: %v", localPath, err))
		return
	}

	files, totalBytes, err := collectVideoFiles(localPath, stat)
	if err != nil {
		fail("扫描本地视频文件失败: " + err.Error())
		return
	}
	if len(files) == 0 {
		fail("下载目录中未找到可上传的视频文件")
		return
	}

	accountID := cfg.UploadAccountID
	if accountID <= 0 {
		if orgCfg, oerr := s.store.GetOrganizeConfig(); oerr == nil && orgCfg != nil && orgCfg.AccountID > 0 {
			accountID = orgCfg.AccountID
		} else {
			accountID = 1
		}
	}
	targetCID := strings.TrimSpace(job.TargetCID)
	if targetCID == "" {
		targetCID = strings.TrimSpace(cfg.UploadTargetCID)
	}
	if targetCID == "" {
		if orgCfg, oerr := s.store.GetOrganizeConfig(); oerr == nil && orgCfg != nil {
			targetCID = strings.TrimSpace(orgCfg.SourceCID)
		}
	}
	if targetCID == "" || targetCID == "0" {
		fail("未配置 115 上传目标目录 CID（请在 PT 配置或自动整理中设置待整理目录）")
		return
	}

	drv, err := s.drivers.Get(accountID)
	if err != nil {
		fail("获取 115 账号驱动失败: " + err.Error())
		return
	}
	uploader, ok := drv.(p115.LocalFileUploader)
	if !ok {
		fail("当前 115 驱动不支持本地文件直传")
		return
	}

	// Preserve directory structure under targetCID when source is a directory
	rootCID := targetCID
	if stat.IsDir() {
		dirName := filepath.Base(localPath)
		if dirName != "" && dirName != "." && dirName != "/" {
			if cid, merr := ensure115Dir(ctx, drv, targetCID, dirName); merr == nil && cid != "" {
				rootCID = cid
			}
		}
	}

	if s.log != nil {
		s.log.Info("pt", "开始上传到 115: [%s] 共 %d 个视频文件 (%s) -> CID %s", job.Title, len(files), FormatBytes(totalBytes), rootCID)
	}

	dirCache := map[string]string{"": rootCID, ".": rootCID}
	var uploadedBytesBefore int64
	allRapid := true
	uploadedCount := 0
	var lastSave time.Time

	rapidOnly := cfg.RapidOnlyUpload && !job.ForceRealUpload
	if rapidOnly && cfg.RapidMaxWaitHours > 0 && job.DownloadedAt != nil && time.Since(*job.DownloadedAt) >= time.Duration(cfg.RapidMaxWaitHours)*time.Hour {
		rapidOnly = false
		if s.log != nil {
			s.log.Info("pt", "任务 [%s] 等待秒传已超过 %dh，自动放行真实上传", job.Title, cfg.RapidMaxWaitHours)
		}
	}
	rapidUploader, hasRapidOpts := drv.(p115.RapidOnlyLocalUploader)

	for _, vf := range files {
		destCID := rootCID
		if vf.RelDir != "" && vf.RelDir != "." {
			var cerr error
			destCID, cerr = ensure115NestedDir(ctx, drv, rootCID, vf.RelDir, dirCache)
			if cerr != nil {
				fail("创建 115 子目录失败: " + cerr.Error())
				return
			}
		}

		progressFn := func(curUploaded, curTotal int64) {
			if totalBytes <= 0 {
				return
			}
			pct := float64(uploadedBytesBefore+curUploaded) / float64(totalBytes)
			if pct > 0.99 {
				pct = 0.99
			}
			if time.Since(lastSave) >= 2*time.Second {
				lastSave = time.Now()
				job.UploadProgress = pct
				_ = s.store.UpdatePTDownloadJob(job)
			}
		}
		var rapid bool
		var uerr error
		if rapidOnly && hasRapidOpts {
			rapid, uerr = rapidUploader.UploadLocalFileOpts(ctx, destCID, vf.FullPath, true, progressFn)
		} else {
			rapid, uerr = uploader.UploadLocalFile(ctx, destCID, vf.FullPath, progressFn)
		}
		if errors.Is(uerr, p115.ErrRapidUploadMiss) {
			intervalH := cfg.RapidRetryIntervalHours
			if intervalH <= 0 {
				intervalH = 2
			}
			nextAt := time.Now().Add(time.Duration(intervalH) * time.Hour)
			job.Status = "rapid_hold"
			job.RapidRetryCount++
			job.NextRapidRetryAt = &nextAt
			job.ErrorMsg = fmt.Sprintf("115 暂无相同内容（%s），第 %d 次未命中秒传，下次重试 %s", filepath.Base(vf.FullPath), job.RapidRetryCount, nextAt.Format("01-02 15:04"))
			_ = s.store.UpdatePTDownloadJob(job)
			if s.log != nil {
				s.log.Info("pt", "115 秒传未命中，暂挂起保护宽带 [%s] (%s): 第 %d 次，将于 %s 自动重试", job.Title, filepath.Base(vf.FullPath), job.RapidRetryCount, nextAt.Format("01-02 15:04"))
			}
			return
		}
		if uerr != nil {
			fail(fmt.Sprintf("上传 %s 到 115 失败: %v", filepath.Base(vf.FullPath), uerr))
			return
		}
		if !rapid {
			allRapid = false
		}
		uploadedBytesBefore += vf.Size
		uploadedCount++
		job.UploadedFiles = uploadedCount
		if totalBytes > 0 {
			job.UploadProgress = float64(uploadedBytesBefore) / float64(totalBytes)
		}
		_ = s.store.UpdatePTDownloadJob(job)
	}

	now := time.Now()
	job.Status = "seeding"
	job.UploadProgress = 1.0
	job.UploadedFiles = uploadedCount
	job.RapidUploaded = allRapid
	job.NextRapidRetryAt = nil
	job.UploadedAt = &now
	job.ErrorMsg = ""

	if cfg.AutoOrganizeAfterUpload {
		s.mu.Lock()
		cb := s.onUploaded
		s.mu.Unlock()
		if cb != nil {
			action := cb(targetCID, fmt.Sprintf("PT 任务「%s」已上传 115", job.Title))
			if action != "" {
				job.Organized = true
			}
		}
	}
	_ = s.store.UpdatePTDownloadJob(job)

	modeText := "直传"
	if allRapid {
		modeText = "秒传"
	}
	if s.log != nil {
		s.log.Info("pt", "115 %s完成 [%s] (%d 个文件)，已转入本地保种阶段（目标 %dh）", modeText, job.Title, uploadedCount, job.MinSeedHours)
	}

	// Auto-transfer torrent from qB to Transmission for seeding when enabled
	if cfg.TREnabled && cfg.AutoTransferToTR && strings.TrimSpace(cfg.TRURL) != "" && job.SeedingClient != "tr" {
		job.TRTransferStatus = "transferring"
		job.TRTransferMsg = "115 上传完成，已自动加入 TR 转种校验队列…"
		_ = s.store.UpdatePTDownloadJob(job)
		s.enqueueTRTransfer(job.ID)
	}
}

func collectVideoFiles(localPath string, stat os.FileInfo) ([]localVideoEntry, int64, error) {
	var out []localVideoEntry
	var total int64
	if !stat.IsDir() {
		if !organizer.IsVideoFile(stat.Name()) {
			return nil, 0, nil
		}
		return []localVideoEntry{{FullPath: localPath, RelDir: "", Size: stat.Size()}}, stat.Size(), nil
	}
	err := filepath.WalkDir(localPath, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		if !organizer.IsVideoFile(d.Name()) {
			return nil
		}
		// Skip tiny sample/trailer clips under 30 MiB when larger videos exist? Keep all >= 10 MiB unless sample
		info, ierr := d.Info()
		if ierr != nil || info.Size() <= 0 {
			return nil
		}
		lowName := strings.ToLower(d.Name())
		if strings.Contains(lowName, "sample") && info.Size() < 100*1024*1024 {
			return nil
		}
		rel, _ := filepath.Rel(localPath, filepath.Dir(p))
		rel = filepath.ToSlash(rel)
		if rel == "." {
			rel = ""
		}
		out = append(out, localVideoEntry{FullPath: p, RelDir: rel, Size: info.Size()})
		total += info.Size()
		return nil
	})
	return out, total, err
}

func ensure115Dir(ctx context.Context, drv p115.Driver, parentCID, name string) (string, error) {
	if rd, ok := drv.(p115.RapidDriver); ok {
		return rd.EnsureDir(ctx, parentCID, name)
	}
	return drv.Mkdir(ctx, parentCID, name)
}

func ensure115NestedDir(ctx context.Context, drv p115.Driver, rootCID, relDir string, cache map[string]string) (string, error) {
	if cid, ok := cache[relDir]; ok {
		return cid, nil
	}
	parts := strings.Split(relDir, "/")
	curCID := rootCID
	curKey := ""
	for _, seg := range parts {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		if curKey == "" {
			curKey = seg
		} else {
			curKey += "/" + seg
		}
		if cached, ok := cache[curKey]; ok {
			curCID = cached
			continue
		}
		nextCID, err := ensure115Dir(ctx, drv, curCID, seg)
		if err != nil {
			return "", err
		}
		cache[curKey] = nextCID
		curCID = nextCID
	}
	return curCID, nil
}
