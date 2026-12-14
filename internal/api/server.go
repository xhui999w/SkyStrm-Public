package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/bot"
	"skystrm/internal/config"
	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/organizer"
	"skystrm/internal/plugins"
	"skystrm/internal/proxy"
	"skystrm/internal/pt"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
	"skystrm/internal/watcher"
)

type Server struct {
	cfg           *config.Config
	store         *store.Store
	drivers       *p115.Manager
	syncEng       *syncengine.Engine
	proxySvc      *proxy.Service
	orgSvc        *organizer.Service
	watchSvc      *watcher.Service
	botSvc        *bot.Service
	pluginSvc     *plugins.Service
	ptSvc         *pt.Service
	log           *logger.Hub
	webFS         fs.FS
	appCtx        context.Context
	embyClient    *http.Client // optional override for testing
	embyLibCache  syEmbyLibraryCache
	doubanCatalog syDoubanCatalog
	doubanCenter  doubanCenterRunner
}

func NewServer(
	appCtx context.Context,
	cfg *config.Config,
	st *store.Store,
	drivers *p115.Manager,
	syncEng *syncengine.Engine,
	proxySvc *proxy.Service,
	orgSvc *organizer.Service,
	watchSvc *watcher.Service,
	botSvc *bot.Service,
	pluginSvc *plugins.Service,
	log *logger.Hub,
	webFS fs.FS,
) *Server {
	s := &Server{
		cfg:       cfg,
		store:     st,
		drivers:   drivers,
		syncEng:   syncEng,
		proxySvc:  proxySvc,
		orgSvc:    orgSvc,
		watchSvc:  watchSvc,
		botSvc:    botSvc,
		pluginSvc: pluginSvc,
		log:       log,
		webFS:     webFS,
		appCtx:    appCtx,
	}
	if st != nil && appCtx != nil {
		s.startDoubanCenterScheduler(appCtx)
		if orgSvc != nil {
			s.startAutoOrganizeScheduler(appCtx)
		}
	}
	return s
}

// SetPTService attaches the PT management service and wires post-upload auto-organize + STRM sync.
func (s *Server) SetPTService(svc *pt.Service) {
	s.ptSvc = svc
	if svc != nil {
		svc.SetPostUploadCallback(s.scheduleSYPostTransfer)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public endpoints
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now()})
	})
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("/d/", s.proxySvc.HandleDirect115)
	mux.HandleFunc("/api/bot/wecom/callback", s.botSvc.HandleWeComCallback)
	mux.HandleFunc("/api/wx/message", s.botSvc.HandleWeComCallback)
	mux.HandleFunc("POST /api/emby/webhook", s.handleEmbyWebhook)

	// Viewer Self-Service Portal & Invite Signup (/portal, /emby-signup & /api/portal/*)
	mux.HandleFunc("GET /portal", s.handleServePortalPage)
	mux.HandleFunc("GET /portal/", s.handleServePortalPage)
	mux.HandleFunc("GET /emby-signup", s.handleServeSignupPage)
	mux.HandleFunc("GET /emby-signup/", s.handleServeSignupPage)
	mux.HandleFunc("POST /api/portal/login", s.handlePortalLogin)
	mux.HandleFunc("POST /api/portal/signup", s.handlePortalSignup)
	mux.HandleFunc("GET /api/portal/invite-preview", s.handlePortalInvitePreview)
	mux.Handle("GET /api/portal/me", s.viewerAuth(s.handlePortalMe))
	mux.Handle("POST /api/portal/qr/start", s.viewerAuth(s.handleStart115QR))
	mux.Handle("GET /api/portal/qr/image", s.viewerAuth(s.handleGet115QRImage))
	mux.Handle("GET /api/portal/qr/status", s.viewerAuth(s.handlePortalQRPoll))
	mux.Handle("POST /api/portal/bind-cookie", s.viewerAuth(s.handlePortalBindCookie))
	mux.Handle("PUT /api/portal/settings", s.viewerAuth(s.handlePortalUpdateSettings))
	mux.Handle("POST /api/portal/test", s.viewerAuth(s.handlePortalTest))
	mux.Handle("POST /api/portal/clean-cache", s.viewerAuth(s.handlePortalCleanCache))
	mux.Handle("POST /api/portal/unbind", s.viewerAuth(s.handlePortalUnbind))

	// Protected API endpoints
	mux.Handle("GET /api/dashboard", s.auth(s.handleDashboard))
	mux.Handle("GET /api/sy/dashboard", s.auth(s.handleSYDashboard))
	mux.Handle("GET /api/sy/system", s.auth(s.handleSYSystem))
	mux.Handle("GET /api/sy/calendar", s.auth(s.handleSYCalendar))
	mux.Handle("GET /api/sy/catalog", s.auth(s.handleSYCatalog))
	mux.Handle("GET /api/sy/catalog/douban", s.auth(s.handleSYDoubanCatalog))
	mux.Handle("GET /api/sy/posters/douban", s.auth(s.handleSYDoubanPoster))
	mux.Handle("GET /api/sy/douban-center/state", s.auth(s.handleDoubanCenterState))
	mux.Handle("POST /api/sy/douban-center/refresh", s.auth(s.handleDoubanCenterRefresh))
	mux.Handle("POST /api/sy/douban-center/wish-sync", s.auth(s.handleDoubanCenterWishSync))
	mux.Handle("POST /api/sy/douban-center/subscribe", s.auth(s.handleDoubanCenterSubscribe))
	mux.Handle("POST /api/sy/douban-center/observe/remove", s.auth(s.handleDoubanCenterObserveRemove))
	mux.Handle("POST /api/sy/douban-center/blacklist", s.auth(s.handleDoubanCenterBlacklist))
	mux.Handle("POST /api/sy/douban-center/no-resub/clear", s.auth(s.handleDoubanCenterNoResubClear))
	mux.Handle("PUT /api/sy/douban-center/settings", s.auth(s.handleDoubanCenterSettings))
	mux.Handle("GET /api/sy/posters/{file}", s.auth(s.handleSYPoster))
	mux.Handle("GET /api/sy/resources", s.auth(s.handleSYResources))
	mux.Handle("GET /api/sy/settings", s.auth(s.handleSYSettings))
	mux.Handle("PUT /api/sy/settings", s.auth(s.handleSYSettings))
	mux.Handle("POST /api/sy/rules/test", s.auth(s.handleSYRuleTest))
	mux.Handle("GET /api/sy/subscriptions", s.auth(s.handleSYSubscriptions))
	mux.Handle("POST /api/sy/subscriptions/{id}/search", s.auth(s.handleRunSYSubscription))
	mux.Handle("POST /api/sy/subscriptions/{id}/schedule", s.auth(s.handleRefreshSYSeason))
	mux.Handle("GET /api/sy/subscriptions/{id}/progress", s.auth(s.handleSYIngestProgress))
	mux.Handle("POST /api/sy/subscriptions/{id}/transfers/{transfer}/retry", s.auth(s.handleSYIngestRetry))
	mux.Handle("POST /api/sy/subscriptions/{id}/season-transfer", s.auth(s.handleSYSeasonTransfer))
	mux.Handle("GET /api/sy/subscriptions/{id}/share", s.auth(s.handleSYShare))
	mux.Handle("PUT /api/sy/subscriptions/{id}/share", s.auth(s.handleSYShare))
	mux.Handle("POST /api/sy/transfer", s.auth(s.handleSYTransfer))
	mux.Handle("POST /api/sy/transfer/torrent", s.auth(s.handleSYParseTorrent))
	mux.Handle("GET /api/sy/transfer/folders", s.auth(s.handleSYTransferFolders))
	mux.Handle("GET /api/sy/transfer/targets", s.auth(s.handleSYTransferTargets))
	mux.Handle("POST /api/sy/subscriptions", s.auth(s.handleSaveSYSubscription))
	mux.Handle("PUT /api/sy/subscriptions/{id}", s.auth(s.handleSaveSYSubscription))
	mux.Handle("DELETE /api/sy/subscriptions/{id}", s.auth(s.handleDeleteSYSubscription))

	// PT Management (站点管理 / CookieCloud / 自动签到 / 搜索 / qBittorrent 下载上传与保种)
	mux.Handle("GET /api/pt/presets", s.auth(s.handlePTPresets))
	mux.Handle("GET /api/pt/config", s.auth(s.handleGetPTConfig))
	mux.Handle("PUT /api/pt/config", s.auth(s.handleSavePTConfig))
	mux.Handle("POST /api/pt/cookiecloud/sync", s.auth(s.handlePTCookieCloudSync))
	mux.Handle("POST /api/pt/qb/test", s.auth(s.handlePTQBTest))
	mux.Handle("POST /api/pt/tr/test", s.auth(s.handlePTTRTest))
	mux.Handle("GET /api/pt/sites", s.auth(s.handleListPTSites))
	mux.Handle("POST /api/pt/sites", s.auth(s.handleSavePTSite))
	mux.Handle("PUT /api/pt/sites/{id}", s.auth(s.handleSavePTSite))
	mux.Handle("PATCH /api/pt/sites/{id}/flags", s.auth(s.handlePatchPTSiteFlags))
	mux.Handle("DELETE /api/pt/sites/{id}", s.auth(s.handleDeletePTSite))
	mux.Handle("POST /api/pt/sites/{id}/checkin", s.auth(s.handlePTCheckinSite))
	mux.Handle("POST /api/pt/sites/{id}/probe", s.auth(s.handleProbePTSite))
	mux.Handle("POST /api/pt/sites/probe-all", s.auth(s.handleProbeAllPTSites))
	mux.Handle("POST /api/pt/checkin/all", s.auth(s.handlePTCheckinAll))
	mux.Handle("POST /api/pt/login/all", s.auth(s.handlePTLoginAll))
	mux.Handle("GET /api/pt/checkin/logs", s.auth(s.handlePTCheckinLogs))
	mux.Handle("GET /api/pt/search", s.auth(s.handlePTSearch))
	mux.Handle("GET /api/pt/downloads", s.auth(s.handleListPTDownloads))
	mux.Handle("POST /api/pt/downloads", s.auth(s.handlePushPTDownload))
	mux.Handle("POST /api/pt/downloads/poll", s.auth(s.handlePollPTDownloads))
	mux.Handle("POST /api/pt/downloads/{id}/upload", s.auth(s.handleRetryPTUpload))
	mux.Handle("POST /api/pt/downloads/{id}/transfer-tr", s.auth(s.handleTransferPTToTR))
	mux.Handle("PATCH /api/pt/downloads/{id}/seed-hours", s.auth(s.handlePatchPTDownloadSeedHours))
	mux.Handle("POST /api/pt/downloads/{id}/cleanup", s.auth(s.handleCleanupPTDownload))
	mux.Handle("DELETE /api/pt/downloads/{id}", s.auth(s.handleDeletePTDownload))

	// Core Config (核心配置: 115账号 / STRM / TMDB / 代理 / Emby刷新 / Emby通知)
	mux.Handle("GET /api/core/config", s.auth(s.handleGetCoreConfig))
	mux.Handle("PUT /api/core/config", s.auth(s.handleSaveCoreConfig))
	mux.Handle("POST /api/core/reset", s.auth(s.handleResetCoreConfig))
	mux.Handle("POST /api/core/115/check", s.auth(s.handleCheck115Cookie))
	mux.Handle("POST /api/core/115/qr/start", s.auth(s.handleStart115QR))
	mux.Handle("GET /api/core/115/qr/image", s.auth(s.handleGet115QRImage))
	mux.Handle("GET /api/core/115/qr/status", s.auth(s.handlePoll115QRStatus))
	mux.Handle("POST /api/core/proxy/test", s.auth(s.handleTestHTTPProxy))
	mux.Handle("POST /api/core/emby/path-test", s.auth(s.handleTestEmbyPath))
	mux.Handle("GET /api/core/emby/webhooks", s.auth(s.handleListEmbyWebhooks))

	// Data Sync (Full / Incremental / Share / Records)
	mux.Handle("GET /api/sync/full/config", s.auth(s.handleGetFullSyncConfig))
	mux.Handle("PUT /api/sync/full/config", s.auth(s.handleSaveFullSyncConfig))
	mux.Handle("POST /api/sync/full/reset", s.auth(s.handleResetFullSyncConfig))
	mux.Handle("POST /api/sync/full/run", s.auth(s.handleRunFullSync))
	mux.Handle("GET /api/sync/browse", s.auth(s.handleBrowse115))
	mux.Handle("POST /api/sync/init-dirs", s.auth(s.handleInit115Dirs))

	mux.Handle("GET /api/sync/incremental/config", s.auth(s.handleGetIncrementalConfig))
	mux.Handle("PUT /api/sync/incremental/config", s.auth(s.handleSaveIncrementalConfig))
	mux.Handle("POST /api/sync/incremental/reset", s.auth(s.handleResetIncrementalConfig))
	mux.Handle("POST /api/sync/incremental/run", s.auth(s.handleRunIncrementalSync))
	mux.Handle("GET /api/sync/cron/preview", s.auth(s.handleCronPreview))

	mux.Handle("GET /api/sync/share/config", s.auth(s.handleGetShareConfig))
	mux.Handle("PUT /api/sync/share/config", s.auth(s.handleSaveShareConfig))
	mux.Handle("POST /api/sync/share/reset", s.auth(s.handleResetShareConfig))
	mux.Handle("POST /api/sync/share/parse", s.auth(s.handleParseShareLink))
	mux.Handle("POST /api/sync/share/run", s.auth(s.handleRunShareSync))

	mux.Handle("GET /api/sync/records", s.auth(s.handleQuerySyncRecords))
	mux.Handle("POST /api/sync/records/delete", s.auth(s.handleDeleteSyncRecords))
	mux.Handle("POST /api/sync/records/clear", s.auth(s.handleClearSyncRecords))

	mux.Handle("GET /api/accounts", s.auth(s.handleListAccounts))
	mux.Handle("POST /api/accounts", s.auth(s.handleSaveAccount))
	mux.Handle("DELETE /api/accounts/{id}", s.auth(s.handleDeleteAccount))
	mux.Handle("POST /api/accounts/{id}/test", s.auth(s.handleTestAccount))

	mux.Handle("GET /api/tasks", s.auth(s.handleListTasks))
	mux.Handle("POST /api/tasks", s.auth(s.handleSaveTask))
	mux.Handle("DELETE /api/tasks/{id}", s.auth(s.handleDeleteTask))
	mux.Handle("POST /api/tasks/{id}/sync", s.auth(s.handleRunTask))

	// Sub-account playback (小号播放: 双轨 115 小号池 & Emby 用户)
	mux.Handle("GET /api/subaccounts", s.auth(s.handleQuerySubAccounts))
	mux.Handle("GET /api/subaccounts/all", s.auth(s.handleListAllSubAccounts))
	mux.Handle("POST /api/subaccounts", s.auth(s.handleSaveSubAccount))
	mux.Handle("POST /api/subaccounts/delete", s.auth(s.handleBatchDeleteSubAccounts))
	mux.Handle("POST /api/subaccounts/{id}/test", s.auth(s.handleTestSubAccount))
	mux.Handle("POST /api/subaccounts/{id}/reset-health", s.auth(s.handleResetSubAccountHealth))
	mux.Handle("POST /api/subaccounts/{id}/clean-cache", s.auth(s.handleCleanSubAccountCache))
	mux.Handle("POST /api/subaccounts/qr/start", s.auth(s.handleStart115QR))
	mux.Handle("GET /api/subaccounts/qr/image", s.auth(s.handleGet115QRImage))
	mux.Handle("GET /api/subaccounts/qr/status", s.auth(s.handleSubAccountQRPoll))

	mux.Handle("GET /api/emby-users", s.auth(s.handleQueryEmbyUsers))
	mux.Handle("POST /api/emby-users", s.auth(s.handleUpsertEmbyUser))
	mux.Handle("POST /api/emby-users/sync", s.auth(s.handleSyncEmbyUsers))
	mux.Handle("PUT /api/emby-users/{embyUserId}/bind", s.auth(s.handleBindEmbyUser))
	mux.Handle("PUT /api/emby-users/{embyUserId}/fallback", s.auth(s.handleToggleEmbyUserFallback))
	mux.Handle("PUT /api/emby-users/{embyUserId}/main-direct", s.auth(s.handleToggleEmbyUserMainDirect))
	mux.Handle("DELETE /api/emby-users/{id}", s.auth(s.handleDeleteEmbyUser))

	// SkyProxy 4-Tier Engine & SHA1 Pool APIs
	mux.Handle("GET /api/skyproxy/stats", s.auth(s.handleSkyProxyStats))
	mux.Handle("POST /api/skyproxy/sha1/sync", s.auth(s.handleSyncSHA1Pool))
	mux.Handle("POST /api/skyproxy/path/deduce", s.auth(s.handleDeducePathMapping))

	// Emby Invite Codes & Registration Management (邀请码与注册用户管理)
	mux.Handle("GET /api/invites", s.auth(s.handleListEmbyInvites))
	mux.Handle("POST /api/invites/generate", s.auth(s.handleGenerateEmbyInvites))
	mux.Handle("POST /api/invites/{id}/renew", s.auth(s.handleRenewEmbyInvite))
	mux.Handle("POST /api/invites/{id}/revoke", s.auth(s.handleRevokeEmbyInvite))
	mux.Handle("GET /api/invites/libraries", s.auth(s.handleListEmbyLibraries))
	mux.Handle("GET /api/invites/non-invite-users", s.auth(s.handleListNonInviteEmbyUsers))

	mux.Handle("GET /api/proxy/config", s.auth(s.handleGetProxyConfig))
	mux.Handle("PUT /api/proxy/config", s.auth(s.handleSaveProxyConfig))
	mux.Handle("POST /api/proxy/toggle", s.auth(s.handleToggleProxyServer))
	mux.Handle("POST /api/proxy/test", s.auth(s.handleTestProxyUpstream))
	mux.Handle("GET /api/proxy/logs", s.auth(s.handleListProxyLogs))

	mux.Handle("GET /api/organizer/config", s.auth(s.handleGetOrgConfig))
	mux.Handle("PUT /api/organizer/config", s.auth(s.handleSaveOrgConfig))
	mux.Handle("PUT /api/organizer/config/skip-metadata", s.auth(s.handleSaveOrgSkipMetadata))
	mux.Handle("GET /api/organizer/category-specs", s.auth(s.handleGetOrgCategorySpecs))
	mux.Handle("PUT /api/organizer/category", s.auth(s.handleSaveOrgCategory))
	mux.Handle("PUT /api/organizer/wash", s.auth(s.handleSaveOrgWash))
	mux.Handle("POST /api/organizer/reset", s.auth(s.handleResetOrgConfig))
	mux.Handle("POST /api/organizer/public-words/update", s.auth(s.handleUpdatePublicWords))
	mux.Handle("POST /api/organizer/debug", s.auth(s.handleDebugOrganize))
	mux.Handle("POST /api/organizer/run", s.auth(s.handleRunConfiguredOrg))
	mux.Handle("GET /api/organizer/cache", s.auth(s.handleListOrgCache))
	mux.Handle("POST /api/organizer/cache", s.auth(s.handleSaveOrgCache))
	mux.Handle("PUT /api/organizer/cache/{id}/toggle", s.auth(s.handleToggleOrgCache))
	mux.Handle("POST /api/organizer/cache/delete", s.auth(s.handleBatchDeleteOrgCache))
	mux.Handle("DELETE /api/organizer/cache/{id}", s.auth(s.handleDeleteOrgCache))
	mux.Handle("POST /api/organizer/cache/clear", s.auth(s.handleClearOrgCache))

	mux.Handle("GET /api/organizer/rules", s.auth(s.handleListOrgRules))
	mux.Handle("POST /api/organizer/rules", s.auth(s.handleSaveOrgRule))
	mux.Handle("DELETE /api/organizer/rules/{id}", s.auth(s.handleDeleteOrgRule))
	mux.Handle("POST /api/organizer/rules/{id}/run", s.auth(s.handleRunOrgRule))
	mux.Handle("GET /api/organizer/records", s.auth(s.handleListOrgRecords))

	mux.Handle("GET /api/watcher/config", s.auth(s.handleGetWatcherConfig))
	mux.Handle("PUT /api/watcher/config", s.auth(s.handleSaveWatcherConfig))
	mux.Handle("POST /api/watcher/reset", s.auth(s.handleResetWatcherConfig))
	mux.Handle("GET /api/fs/browse", s.auth(s.handleBrowseLocalFS))
	mux.Handle("POST /api/fs/mkdir", s.auth(s.handleMkdirLocalFS))

	mux.Handle("GET /api/bot/config", s.auth(s.handleGetBotConfig))
	mux.Handle("PUT /api/bot/config", s.auth(s.handleSaveBotConfig))
	mux.Handle("POST /api/bot/reset", s.auth(s.handleResetBotConfig))
	mux.Handle("POST /api/bot/test", s.auth(s.handleTestBotMessage))

	// Plugins & Extensions (插件扩展)
	mux.Handle("GET /api/plugins", s.auth(s.handleListPlugins))
	mux.Handle("GET /api/plugins/categories", s.auth(s.handleGetPluginCategories))
	mux.Handle("PUT /api/plugins/categories", s.auth(s.handleSavePluginCategories))
	mux.Handle("PUT /api/plugins/{key}", s.auth(s.handleSavePlugin))
	mux.Handle("PUT /api/plugins/{key}/toggle", s.auth(s.handleTogglePlugin))
	mux.Handle("POST /api/plugins/{key}/run", s.auth(s.handleRunPlugin))

	mux.Handle("GET /api/logs", s.auth(s.handleRecentLogs))
	mux.Handle("GET /api/logs/stream", s.auth(s.handleLogStream))

	// Static Web UI (disable cache on HTML so UI upgrades appear immediately without hard refresh)
	if s.webFS != nil {
		fileServer := http.FileServer(http.FS(s.webFS))
		mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.Header().Set("Pragma", "no-cache")
			fileServer.ServeHTTP(w, r)
		}))
	}

	return withCORS(mux)
}

func (s *Server) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := ""
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			tok = strings.TrimPrefix(h, "Bearer ")
		} else if q := r.URL.Query().Get("token"); q != "" {
			tok = q
		}
		if _, err := verifyToken(s.cfg.JWTSecret, tok); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	if req.Username != s.cfg.AdminUser || req.Password != s.cfg.AdminPass {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "用户名或密码错误"})
		return
	}
	tok := signToken(s.cfg.JWTSecret, req.Username, 7*24*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "username": req.Username})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetDashboardStats()
	if err != nil {
		writeErr(w, err)
		return
	}
	st.WatcherActive = s.watchSvc.IsRunning()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAccounts()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSaveAccount(w http.ResponseWriter, r *http.Request) {
	var a model.Account
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SaveAccount(&a); err != nil {
		writeErr(w, err)
		return
	}
	s.drivers.Invalidate(a.ID)
	s.log.Info("api", "保存 115 账号 [%s] (mode=%s)", a.Name, a.Mode)
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteAccount(id); err != nil {
		writeErr(w, err)
		return
	}
	s.drivers.Invalidate(id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTestAccount(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	drv, err := s.drivers.Get(id)
	if err != nil {
		writeErr(w, err)
		return
	}
	msg, err := drv.TestAuth(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSyncTasks()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSaveTask(w http.ResponseWriter, r *http.Request) {
	var t model.SyncTask
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SaveSyncTask(&t); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("api", "保存同步任务 [%s]", t.Name)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteSyncTask(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleRunTask(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	mode := r.URL.Query().Get("mode")
	var (
		res *syncengine.SyncResult
		err error
	)
	if mode == "incremental" {
		res, err = s.syncEng.RunIncrementalSync(r.Context(), id)
	} else {
		res, err = s.syncEng.RunFullSync(r.Context(), id)
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) fillProxyRuntime(cfg *model.ProxyConfig) {
	if cfg == nil {
		return
	}
	if cfg.ListenPort <= 0 || cfg.ListenPort > 65535 {
		cfg.ListenPort = proxy.ParsePortFromAddr(s.cfg.ProxyAddr, 8095)
	}
	if s.proxySvc != nil {
		st := s.proxySvc.ListenerStatus()
		cfg.RuntimeRunning = st.Running
		cfg.RuntimePort = st.Port
		cfg.RuntimeError = st.LastError
	}
	cfg.LanIP = proxy.DetectLANIP()
}

func (s *Server) handleGetProxyConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetProxyConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	s.fillProxyRuntime(cfg)
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveProxyConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.ProxyConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	fallbackPort := proxy.ParsePortFromAddr(s.cfg.ProxyAddr, 8095)
	if cfg.ListenPort == 0 {
		cfg.ListenPort = fallbackPort
	}
	if cfg.ListenPort < 1 || cfg.ListenPort > 65535 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "监听端口必须在 1 ~ 65535 之间"})
		return
	}
	if adminPort := proxy.ParsePortFromAddr(s.cfg.ListenAddr, 9527); cfg.ListenPort == adminPort {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("监听端口 %d 与 SkyStrm 管理后台端口冲突，请更换其他端口（如 8095 或 18096）", cfg.ListenPort)})
		return
	}
	if err := s.store.SaveProxyConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.embyLibCache.Clear()
	if s.proxySvc != nil {
		if err := s.proxySvc.ApplyListenerConfig(fallbackPort); err != nil {
			s.log.Warn("api", "保存 302 反代配置成功，但应用端口 :%d 失败: %v", cfg.ListenPort, err)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "配置已保存，但" + err.Error()})
			return
		}
	}
	s.fillProxyRuntime(&cfg)
	s.log.Info("api", "更新 302 反代配置 (enabled=%v port=%d running=%v upstream=%s)", cfg.Enabled, cfg.ListenPort, cfg.RuntimeRunning, cfg.UpstreamURL)
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleToggleProxyServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled    *bool `json:"enabled"`
		ListenPort int   `json:"listen_port"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	cfg, err := s.store.GetProxyConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	fallbackPort := proxy.ParsePortFromAddr(s.cfg.ProxyAddr, 8095)
	if req.ListenPort > 0 {
		if req.ListenPort > 65535 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "监听端口必须在 1 ~ 65535 之间"})
			return
		}
		if adminPort := proxy.ParsePortFromAddr(s.cfg.ListenAddr, 9527); req.ListenPort == adminPort {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("监听端口 %d 与 SkyStrm 管理后台端口冲突，请更换其他端口", req.ListenPort)})
			return
		}
		cfg.ListenPort = req.ListenPort
	}
	if cfg.ListenPort <= 0 {
		cfg.ListenPort = fallbackPort
	}
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	} else {
		cfg.Enabled = !cfg.Enabled
	}
	if err := s.store.SaveProxyConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	if s.proxySvc != nil {
		if err := s.proxySvc.ApplyListenerConfig(fallbackPort); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	s.fillProxyRuntime(cfg)
	s.log.Info("api", "切换 302 反代服务状态 (enabled=%v port=%d running=%v)", cfg.Enabled, cfg.ListenPort, cfg.RuntimeRunning)
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleTestProxyUpstream(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UpstreamURL string `json:"upstream_url"`
		APIKey      string `json:"api_key"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	pcfg, _ := s.store.GetProxyConfig()
	up := strings.TrimRight(strings.TrimSpace(req.UpstreamURL), "/")
	key := strings.TrimSpace(req.APIKey)
	if up == "" && pcfg != nil {
		up = strings.TrimRight(strings.TrimSpace(pcfg.UpstreamURL), "/")
	}
	if key == "" && pcfg != nil {
		key = strings.TrimSpace(pcfg.APIKey)
	}
	if up == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先填写上游 Emby / Jellyfin 地址（例如 http://192.168.1.100:8096）"})
		return
	}

	target := up + "/System/Info/Public"
	checkedKey := false
	if key != "" {
		target = up + "/System/Info?api_key=" + url.QueryEscape(key)
		checkedKey = true
	}

	start := time.Now()
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "上游地址格式不正确: " + err.Error()})
		return
	}
	resp, err := s.embyHTTPClient().Do(httpReq)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无法连接上游 Emby: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	latencyMs := time.Since(start).Milliseconds()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Emby 连接可达，但 API Key 校验失败（HTTP %d）", resp.StatusCode)})
		return
	}
	if resp.StatusCode >= 400 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("上游 Emby 返回异常状态码 HTTP %d", resp.StatusCode)})
		return
	}

	var info struct {
		ServerName string `json:"ServerName"`
		Version    string `json:"Version"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&info)
	name := info.ServerName
	if name == "" {
		name = "Emby/Jellyfin"
	}
	ver := ""
	if info.Version != "" {
		ver = " v" + info.Version
	}
	msg := fmt.Sprintf("连接成功：%s%s（延迟 %dms）", name, ver, latencyMs)
	if !checkedKey {
		msg += "（未填写 API Key，仅验证网络连通性）"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"server_name": info.ServerName,
		"version":     info.Version,
		"latency_ms":  latencyMs,
		"message":     msg,
	})
}

func (s *Server) handleListProxyLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := s.store.ListProxyPlayLogs(100)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) handleListOrgRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListOrganizeRules()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleSaveOrgRule(w http.ResponseWriter, r *http.Request) {
	var rule model.OrganizeRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SaveOrganizeRule(&rule); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleDeleteOrgRule(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteOrganizeRule(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleRunOrgRule(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	dryRun := r.URL.Query().Get("dry_run") != "false"
	recs, err := s.orgSvc.RunRule(r.Context(), id, dryRun)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, recs)
}

func (s *Server) handleListOrgRecords(w http.ResponseWriter, r *http.Request) {
	recs, err := s.store.ListOrganizeRecords(100)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, recs)
}

func (s *Server) handleGetWatcherConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetWatcherConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	fullCfg, _ := s.store.GetFullSyncConfig()
	fullLocalDir := ""
	if fullCfg != nil {
		fullLocalDir = fullCfg.LocalDir
	}
	st := s.watchSvc.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"config":         cfg,
		"running":        st.Running,
		"status":         st,
		"full_local_dir": fullLocalDir,
	})
}

func (s *Server) handleSaveWatcherConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WatchDir    string `json:"watch_dir"`
		AccountID   int64  `json:"account_id"`
		TaskID      int64  `json:"task_id"`
		IncludeExts string `json:"include_exts"`
		DebounceSec int    `json:"debounce_sec"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cfg := model.WatcherConfig{
		ID:          1,
		WatchDir:    strings.TrimSpace(req.WatchDir),
		AccountID:   req.AccountID,
		TaskID:      req.TaskID,
		IncludeExts: req.IncludeExts,
		DebounceSec: req.DebounceSec,
	}
	fullCfg, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if cfg.WatchDir != "" {
		if err := watcher.ValidateWatchPath(cfg.WatchDir, fullCfg.LocalDir); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if req.Enabled != nil {
			cfg.Enabled = *req.Enabled
		} else {
			cfg.Enabled = true
		}
	} else {
		cfg.Enabled = false
	}
	if cfg.AccountID <= 0 {
		cfg.AccountID = fullCfg.AccountID
	}
	if cfg.DebounceSec <= 0 {
		cfg.DebounceSec = 3
	}
	if err := s.store.SaveWatcherConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	if cfg.Enabled {
		if err := s.watchSvc.Start(s.appCtx); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "启动监控失败: " + err.Error()})
			return
		}
	} else {
		s.watchSvc.Stop()
	}
	_ = s.store.SetPluginEnabled("watcher_upload", cfg.Enabled)
	st := s.watchSvc.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"config":         cfg,
		"running":        st.Running,
		"status":         st,
		"full_local_dir": fullCfg.LocalDir,
	})
}

func (s *Server) handleResetWatcherConfig(w http.ResponseWriter, r *http.Request) {
	cfg := &model.WatcherConfig{
		ID:          1,
		Enabled:     false,
		WatchDir:    "",
		AccountID:   1,
		TaskID:      1,
		IncludeExts: ".jpg,.jpeg,.png,.webp",
		DebounceSec: 3,
	}
	if err := s.store.SaveWatcherConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.watchSvc.Stop()
	_ = s.store.SetPluginEnabled("watcher_upload", false)
	s.log.Info("watcher", "Emby 媒体图片监控上传配置已重置并关闭")
	st := s.watchSvc.Status()
	writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "running": st.Running, "status": st})
}

func (s *Server) handleGetBotConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetBotConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveBotConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.BotConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SaveBotConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.botSvc.Start(s.appCtx)
	s.log.Info("api", "更新消息配置 (wecom=%v tg=%v)", cfg.WeComEnabled, cfg.TGEnabled)
	saved, _ := s.store.GetBotConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleResetBotConfig(w http.ResponseWriter, r *http.Request) {
	ch := r.URL.Query().Get("channel")
	cfg, err := s.store.GetBotConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	switch ch {
	case "wecom":
		cfg.WeComEnabled = false
		cfg.WeComCorpID = ""
		cfg.WeComAgentID = ""
		cfg.WeComSecret = ""
		cfg.WeComAPIProxy = "https://qyapi.weixin.qq.com"
		cfg.WeComToken = ""
		cfg.WeComEncodingAES = ""
	case "tg":
		cfg.TGEnabled = false
		cfg.TGBotToken = ""
		cfg.TGAllowedUsers = ""
	default:
		cfg = &model.BotConfig{ID: 1, WeComAPIProxy: "https://qyapi.weixin.qq.com", DefaultSaveCID: "0", DefaultAccountID: 1}
	}
	if err := s.store.SaveBotConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.botSvc.Start(s.appCtx)
	saved, _ := s.store.GetBotConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleTestBotMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Channel string          `json:"channel"` // "wecom" | "tg"
		Config  model.BotConfig `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	msg := "SkyStrm 测试消息：消息通道配置正常！"
	var err error
	if req.Channel == "wecom" {
		err = s.botSvc.SendTestWeCom(r.Context(), &req.Config, msg)
	} else if req.Channel == "tg" {
		err = s.botSvc.SendTestTelegram(r.Context(), &req.Config, msg)
	} else {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未知渠道"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.log.Info("bot", "测试消息发送成功 (channel=%s)", req.Channel)
	writeJSON(w, http.StatusOK, map[string]string{"message": "测试消息发送成功！"})
}

func (s *Server) handleRecentLogs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.log.Recent(200))
}

func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.log.Subscribe()
	defer unsub()

	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	var lastID int64
	for _, e := range s.log.Recent(200) {
		b, _ := json.Marshal(e)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		lastID = e.ID
	}
	flusher.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
		case e, ok := <-ch:
			if !ok {
				return
			}
			if e.ID <= lastID {
				continue
			}
			b, _ := json.Marshal(e)
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			lastID = e.ID
		}
		flusher.Flush()
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
