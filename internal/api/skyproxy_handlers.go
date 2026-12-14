package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
	"skystrm/internal/proxy"
	"skystrm/internal/store"
)

type viewerCtxKey struct{}

// --- Admin SkyProxy Pool / SHA1 / Path Deduce / SubAccount QR APIs ---

func (s *Server) handleSkyProxyStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.proxySvc.Stats())
}

func (s *Server) handleSyncSHA1Pool(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.SyncSHA1PoolFromFileIndex()
	if err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("skyproxy", "已从同步索引导入 %d 条记录至 SkyFind SHA1 资源池", n)
	writeJSON(w, http.StatusOK, map[string]any{
		"synced": n,
		"stats":  s.proxySvc.Stats(),
	})
}

func (s *Server) handleDeducePathMapping(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmbyPath   string `json:"emby_path"`
		TargetPath string `json:"target_path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	src, dst, rule := proxy.DeducePathMapping(req.EmbyPath, req.TargetPath)
	if rule == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入有效的 Emby 路径与目标路径"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"source_prefix": src,
		"target_prefix": dst,
		"rule":          rule,
	})
}

// Admin QR scan specifically for adding/updating a 115 sub-account (does not overwrite main account cookie).
func (s *Server) handleSubAccountQRPoll(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	uid := q.Get("uid")
	ts, _ := strconv.ParseInt(q.Get("time"), 10, 64)
	sign := q.Get("sign")
	app := q.Get("app")
	if app == "" {
		app = "wechatmini"
	}
	if uid == "" || sign == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing qr params"})
		return
	}
	st, err := p115.PollQRStatus(r.Context(), uid, ts, sign, app)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// --- Viewer Self-Service Portal (/portal & /api/portal/*) ---

// PortalHandler exposes a standalone handler for /portal and /api/portal/* so it can be
// mounted on BOTH the admin port (:9527) and the Emby 302 proxy port (:8095).
func (s *Server) PortalHandler() http.Handler {
	mux := http.NewServeMux()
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
	return withCORS(mux)
}

func (s *Server) handleServePortalPage(w http.ResponseWriter, r *http.Request) {
	pcfg, _ := s.store.GetProxyConfig()
	if pcfg != nil && !pcfg.EnableSelfPortal {
		http.Error(w, "观众自助绑定中心未开启，请联系管理员", http.StatusForbidden)
		return
	}
	if s.webFS == nil {
		http.Error(w, "portal ui missing", http.StatusNotFound)
		return
	}
	b, err := fs.ReadFile(s.webFS, "portal.html")
	if err != nil {
		http.Error(w, "portal.html not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func (s *Server) viewerAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pcfg, _ := s.store.GetProxyConfig()
		if pcfg != nil && !pcfg.EnableSelfPortal {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "观众自助绑定功能已关闭"})
			return
		}
		tok := ""
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			tok = strings.TrimPrefix(h, "Bearer ")
		} else if q := r.URL.Query().Get("token"); q != "" {
			tok = q
		}
		claims, err := verifyTokenClaims(s.cfg.JWTSecret, tok)
		if err != nil || claims.Role != "viewer" || claims.EmbyUID == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先使用 Emby 账号登录"})
			return
		}
		ctx := context.WithValue(r.Context(), viewerCtxKey{}, claims)
		next(w, r.WithContext(ctx))
	})
}

func viewerFromCtx(ctx context.Context) *jwtClaims {
	c, _ := ctx.Value(viewerCtxKey{}).(*jwtClaims)
	return c
}

// handlePortalLogin authenticates a viewer directly against the configured upstream Emby/Jellyfin
// using the standard POST /Users/AuthenticateByName endpoint (zero separate registration needed).
func (s *Server) handlePortalLogin(w http.ResponseWriter, r *http.Request) {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || !pcfg.EnableSelfPortal {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "观众自助绑定功能未开启"})
		return
	}
	if strings.TrimSpace(pcfg.UpstreamURL) == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "管理员尚未配置 Emby 服务器地址"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式无效"})
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入 Emby 用户名"})
		return
	}

	payload, _ := json.Marshal(map[string]string{
		"Username": req.Username,
		"Pw":       req.Password,
	})
	authURL := strings.TrimRight(pcfg.UpstreamURL, "/") + "/Users/AuthenticateByName"
	embyReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, authURL, bytes.NewReader(payload))
	if err != nil {
		writeErr(w, err)
		return
	}
	embyReq.Header.Set("Content-Type", "application/json")
	embyReq.Header.Set("X-Emby-Authorization", `MediaBrowser Client="SkyStrm-Portal", Device="Web", DeviceId="skystrm-portal-web", Version="1.0.0"`)
	if pcfg.APIKey != "" {
		embyReq.Header.Set("X-Emby-Token", pcfg.APIKey)
	}

	cli := &http.Client{Timeout: 10 * time.Second}
	resp, err := cli.Do(embyReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "连接 Emby 服务器失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Emby 用户名或密码错误"})
		return
	}
	if resp.StatusCode >= 400 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Emby 登录验证返回 HTTP %d", resp.StatusCode)})
		return
	}

	var embyResp struct {
		User struct {
			Id     string `json:"Id"`
			Name   string `json:"Name"`
			Policy struct {
				IsAdministrator bool `json:"IsAdministrator"`
			} `json:"Policy"`
		} `json:"User"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&embyResp); err != nil || embyResp.User.Id == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "解析 Emby 登录响应失败"})
		return
	}

	// Ensure user exists in emby_users table
	_ = s.store.UpsertEmbyUser(&model.EmbyUser{
		EmbyUserID:        embyResp.User.Id,
		Username:          embyResp.User.Name,
		AllowPoolFallback: true,
		IsAdmin:           embyResp.User.Policy.IsAdministrator,
		LastActivityAt:    time.Now().Format(time.RFC3339),
	})

	tok := signViewerToken(s.cfg.JWTSecret, embyResp.User.Name, embyResp.User.Id, 7*24*time.Hour)
	s.store.AppendInviteActivityByEmbyUID(embyResp.User.Id, "用户已登录设置中心")
	s.log.Info("portal", "Emby 观众 [%s] 登录自助绑定中心", embyResp.User.Name)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":        tok,
		"username":     embyResp.User.Name,
		"emby_user_id": embyResp.User.Id,
	})
}

func (s *Server) handlePortalMe(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	eu, err := s.store.GetEmbyUserByEmbyID(vc.EmbyUID)
	if err != nil {
		eu = &model.EmbyUser{EmbyUserID: vc.EmbyUID, Username: vc.Sub, AllowPoolFallback: true}
	}
	pcfg, _ := s.store.GetProxyConfig()
	stats := s.proxySvc.Stats()

	var boundInfo map[string]any
	if eu.SubAccountID > 0 {
		if sub, serr := s.store.GetSubAccount(eu.SubAccountID); serr == nil {
			boundInfo = map[string]any{
				"id":                sub.ID,
				"nickname":          sub.Nickname,
				"account_uid":       sub.AccountUID,
				"cookie_type":       sub.CookieType,
				"pool_role":         sub.PoolRole,
				"is_self_owned":     sub.OwnerEmbyUserID == vc.EmbyUID,
				"share_p2p":         sub.ShareP2P,
				"cache_cid":         sub.CacheCID,
				"max_cache_gb":      sub.MaxCacheGB,
				"max_cache_files":   sub.MaxCacheFiles,
				"health_status":     sub.HealthStatus,
				"cooldown_until":    sub.CooldownUntil,
				"last_error":        sub.LastError,
				"hit_count":         sub.HitCount,
				"cache_file_count":  sub.CacheFileCount,
				"cache_total_bytes": sub.CacheTotalBytes,
				"updated_at":        sub.UpdatedAt,
			}
		}
	}

	var inviteInfo map[string]any
	if inv, ierr := s.store.FindActiveInviteByEmbyUserID(vc.EmbyUID); ierr == nil && inv != nil {
		inviteInfo = map[string]any{
			"valid_days":    inv.ValidDays,
			"expires_at":    inv.ExpiresAt,
			"library_scope": inv.LibraryScope,
			"library_names": inv.LibraryNames,
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"emby_user_id":        eu.EmbyUserID,
		"username":            eu.Username,
		"allow_pool_fallback": eu.AllowPoolFallback,
		"worker_pool_enabled": pcfg != nil && pcfg.EnableWorkerPool,
		"worker_healthy":      stats.WorkerHealthy,
		"forbid_main_direct":  pcfg != nil && pcfg.ForbidMainDirect,
		"bound_account":       boundInfo,
		"invite_info":         inviteInfo,
	})
}

func (s *Server) handlePortalQRPoll(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	q := r.URL.Query()
	uid := q.Get("uid")
	ts, _ := strconv.ParseInt(q.Get("time"), 10, 64)
	sign := q.Get("sign")
	app := q.Get("app")
	if app == "" {
		app = "wechatmini"
	}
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
		if err := s.bindViewer115Cookie(vc, st.Cookie, st.UserID, app); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存个人 115 失败: " + err.Error()})
			return
		}
		// Never echo raw cookie back to browser once stored encrypted
		st.Cookie = ""
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePortalBindCookie(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	var req struct {
		Cookie     string `json:"cookie"`
		CookieType string `json:"cookie_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.CookieType == "" {
		req.CookieType = "web"
	}
	sum, err := p115.CheckCookieAvailability(r.Context(), req.Cookie, store.DefaultUAForCookieType(req.CookieType))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Cookie 校验失败: " + err.Error()})
		return
	}
	if err := s.bindViewer115Cookie(vc, req.Cookie, sum.UserID, req.CookieType); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "绑定成功！" + sum.SummaryText,
		"summary": sum,
	})
}

func (s *Server) bindViewer115Cookie(vc *jwtClaims, cookieStr, p115UID, cookieType string) error {
	existing, _ := s.store.FindSubAccountByOwner(vc.EmbyUID)
	ua := store.DefaultUAForCookieType(cookieType)
	detCtx, detCancel := context.WithTimeout(context.Background(), 10*time.Second)
	isVIP, vipExp := p115.DetectCookieVIP(detCtx, cookieStr, ua)
	detCancel()
	sub := &model.SubAccount{
		Type:            "cookie",
		Nickname:        fmt.Sprintf("用户:%s", vc.Sub),
		AccountUID:      p115UID,
		CookieType:      cookieType,
		Cookie:          cookieStr,
		UserAgent:       ua,
		RateLimitQPS:    2.0,
		Enabled:         true,
		PoolRole:        "user",
		OwnerEmbyUserID: vc.EmbyUID,
		ShareP2P:        true,
		IsVIP:           isVIP,
		VIPExpire:       vipExp,
		MaxConcurrency:  3,
		MaxCacheGB:      500,
		MaxCacheFiles:   500,
		HealthStatus:    "healthy",
		CooldownUntil:   0,
		LastError:       "",
	}
	if existing != nil {
		sub.ID = existing.ID
		sub.ShareP2P = existing.ShareP2P
		sub.MaxCacheGB = existing.MaxCacheGB
		sub.MaxCacheFiles = existing.MaxCacheFiles
		sub.CacheCID = existing.CacheCID
		sub.HitCount = existing.HitCount
	}
	if err := s.store.SaveSubAccount(sub); err != nil {
		return err
	}
	s.drivers.InvalidateSubAccount(sub.ID)
	if err := s.store.BindEmbyUserSubAccount(vc.EmbyUID, sub.ID); err != nil {
		return err
	}
	s.store.AppendInviteActivityByEmbyUID(vc.EmbyUID, "已绑定个人 115 网盘")
	s.log.Info("portal", "观众 [%s] 已自助绑定个人 115 (UID=%s, subID=%d, device=%s)", vc.Sub, p115UID, sub.ID, cookieType)
	return nil
}

func (s *Server) handlePortalUpdateSettings(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	sub, err := s.store.FindSubAccountByOwner(vc.EmbyUID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "你尚未绑定个人 115 账号"})
		return
	}
	var req struct {
		ShareP2P      bool   `json:"share_p2p"`
		MaxCacheGB    int    `json:"max_cache_gb"`
		MaxCacheFiles int    `json:"max_cache_files"`
		CacheCID      string `json:"cache_cid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sub.ShareP2P = req.ShareP2P
	if req.MaxCacheGB >= 0 {
		sub.MaxCacheGB = req.MaxCacheGB
	}
	if req.MaxCacheFiles >= 0 {
		sub.MaxCacheFiles = req.MaxCacheFiles
	}
	if cid := strings.TrimSpace(req.CacheCID); cid != "" && cid != sub.CacheCID {
		sub.CacheCID = cid
		s.store.AppendInviteActivityByEmbyUID(vc.EmbyUID, "已更新网盘接收目录 (CID="+cid+")")
	} else {
		s.store.AppendInviteActivityByEmbyUID(vc.EmbyUID, "已更新缓存与 P2P 设置")
	}
	if err := s.store.SaveSubAccount(sub); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "个人缓存与接收目录设置已保存"})
}

func (s *Server) handlePortalTest(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	sub, err := s.store.FindSubAccountByOwner(vc.EmbyUID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "尚未绑定个人 115 账号"})
		return
	}
	drv, err := s.drivers.GetSubAccount(sub.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	msg, err := drv.TestAuth(r.Context())
	if err != nil {
		_ = s.store.UpdateSubAccountHealth(sub.ID, "expired", 0, err.Error())
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "115 连接异常，请重新扫码绑定: " + err.Error()})
		return
	}
	_ = s.store.UpdateSubAccountHealth(sub.ID, "healthy", 0, "")
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}

func (s *Server) handlePortalCleanCache(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	sub, err := s.store.FindSubAccountByOwner(vc.EmbyUID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "尚未绑定个人 115 账号"})
		return
	}
	deleted, freed, err := s.proxySvc.CleanSubAccountCache(r.Context(), sub.ID, true)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":     deleted,
		"freed_bytes": freed,
		"message":     fmt.Sprintf("已清理 %d 个个人缓存文件，释放 %.2f GB", deleted, float64(freed)/(1024*1024*1024)),
	})
}

func (s *Server) handlePortalUnbind(w http.ResponseWriter, r *http.Request) {
	vc := viewerFromCtx(r.Context())
	sub, err := s.store.FindSubAccountByOwner(vc.EmbyUID)
	if err == nil && sub != nil {
		_ = s.store.BatchDeleteSubAccounts([]int64{sub.ID})
		s.drivers.InvalidateSubAccount(sub.ID)
	} else {
		_ = s.store.BindEmbyUserSubAccount(vc.EmbyUID, 0)
	}
	s.log.Info("portal", "观众 [%s] 已自助解绑并清除个人 115 凭据", vc.Sub)
	writeJSON(w, http.StatusOK, map[string]string{"message": "已解绑并彻底删除你的 115 凭据"})
}
