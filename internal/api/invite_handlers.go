package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/model"
	"skystrm/internal/proxy"
)

const inviteAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func generateInviteCode() (plain string, tail string, hash string, err error) {
	buf := make([]byte, 16)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	chars := make([]byte, 16)
	for i, b := range buf {
		chars[i] = inviteAlphabet[int(b)%len(inviteAlphabet)]
	}
	s := string(chars)
	plain = fmt.Sprintf("%s-%s-%s-%s", s[0:4], s[4:8], s[8:12], s[12:16])
	tail = fmt.Sprintf("%s-%s", s[8:12], s[12:16])
	hash = hashInviteCode(plain)
	return plain, tail, hash, nil
}

func hashInviteCode(raw string) string {
	norm := strings.ToUpper(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "-", "")
	norm = strings.ReplaceAll(norm, " ", "")
	sum := sha256.Sum256([]byte("skystrm-invite:" + norm))
	return hex.EncodeToString(sum[:])
}

// StartInviteReconciler periodically expires unused/active non-permanent invites
// and automatically deletes expired Emby users and their self-bound 115 credentials.
func (s *Server) StartInviteReconciler(ctx context.Context) {
	go func() {
		timer := time.NewTimer(1 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.ReconcileExpiredInvites(ctx)
				timer.Reset(5 * time.Minute)
			}
		}
	}()
}

// ReconcileExpiredInvites scans expired invites and deletes associated Emby users + bound data.
func (s *Server) ReconcileExpiredInvites(ctx context.Context) int {
	expired, err := s.store.ListExpiredEmbyInvites(time.Now())
	if err != nil || len(expired) == 0 {
		return 0
	}
	cleaned := 0
	for _, inv := range expired {
		if inv.Status == "active" && inv.EmbyUserID != "" {
			if derr := s.deleteUpstreamEmbyUser(ctx, inv.EmbyUserID); derr != nil {
				s.log.Warn("invite", "到期清理上游 Emby 用户 [%s/%s] 失败（继续清理本地资料）: %v", inv.Username, inv.EmbyUserID, derr)
			}
			s.cleanupLocalUserData(inv.EmbyUserID)
			_ = s.store.MarkEmbyInviteStatus(inv.ID, "expired", "邀请码已到期，自动删除 Emby 账号及绑定资料")
			s.log.Info("invite", "邀请码 #%d (用户 %s) 已到期，已自动清理 Emby 账号与本地 115 绑定", inv.ID, inv.Username)
		} else {
			_ = s.store.MarkEmbyInviteStatus(inv.ID, "expired", "邀请码已过期失效")
		}
		cleaned++
	}
	return cleaned
}

func (s *Server) cleanupLocalUserData(embyUserID string) {
	if strings.TrimSpace(embyUserID) == "" {
		return
	}
	if sub, err := s.store.FindSubAccountByOwner(embyUserID); err == nil && sub != nil {
		_ = s.store.BatchDeleteSubAccounts([]int64{sub.ID})
		s.drivers.InvalidateSubAccount(sub.ID)
	}
	_ = s.store.DeleteEmbyUserByEmbyID(embyUserID)
}

// --- Admin Invite Endpoints ---

func (s *Server) handleListEmbyInvites(w http.ResponseWriter, r *http.Request) {
	// Opportunistically expire overdue invites on refresh
	s.ReconcileExpiredInvites(r.Context())
	includeHistory := r.URL.Query().Get("history") == "true"
	list, err := s.store.ListEmbyInvites(includeHistory)
	if err != nil {
		writeErr(w, err)
		return
	}
	pcfg, _ := s.store.GetProxyConfig()
	extBase := ""
	proxyEnabled := false
	upstreamURL := ""
	proxyAddr := s.cfg.ProxyAddr
	listenPort := 0
	if pcfg != nil {
		extBase = strings.TrimRight(strings.TrimSpace(pcfg.ExternalBaseURL), "/")
		proxyEnabled = pcfg.Enabled
		upstreamURL = strings.TrimSpace(pcfg.UpstreamURL)
		if pcfg.ListenPort > 0 && pcfg.ListenPort <= 65535 {
			listenPort = pcfg.ListenPort
			proxyAddr = fmt.Sprintf(":%d", pcfg.ListenPort)
		}
	}
	proxyRunning := false
	if s.proxySvc != nil {
		st := s.proxySvc.ListenerStatus()
		proxyRunning = st.Running
		if st.Running && st.Port > 0 {
			listenPort = st.Port
			proxyAddr = fmt.Sprintf(":%d", st.Port)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":             list,
		"proxy_addr":        proxyAddr,
		"listen_port":       listenPort,
		"external_base_url": extBase,
		"proxy_enabled":     proxyEnabled,
		"proxy_running":     proxyRunning,
		"upstream_url":      upstreamURL,
		"lan_ip":            proxy.DetectLANIP(),
	})
}

func (s *Server) handleGenerateEmbyInvites(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Count             int      `json:"count"`
		ValidDays         int      `json:"valid_days"` // 0 = permanent
		Note              string   `json:"note"`
		LibraryScope      string   `json:"library_scope"` // "all" | "selected"
		LibraryIDs        []string `json:"library_ids"`
		LibraryNames      []string `json:"library_names"`
		AllowPoolFallback *bool    `json:"allow_pool_fallback"`
		AllowMainDirect   bool     `json:"allow_main_direct"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.Count <= 0 {
		req.Count = 1
	}
	if req.Count > 50 {
		req.Count = 50
	}
	if req.ValidDays < 0 {
		req.ValidDays = 0
	}
	scope := "all"
	if req.LibraryScope == "selected" {
		if len(req.LibraryIDs) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "选择「指定媒体库」时请至少勾选一个媒体库"})
			return
		}
		scope = "selected"
	}
	allowFb := true
	if req.AllowPoolFallback != nil {
		allowFb = *req.AllowPoolFallback
	}

	var expPtr *time.Time
	if req.ValidDays > 0 {
		t := time.Now().Add(time.Duration(req.ValidDays) * 24 * time.Hour)
		expPtr = &t
	}

	type generatedCode struct {
		ID       int64  `json:"id"`
		Code     string `json:"code"`
		CodeTail string `json:"code_tail"`
	}
	created := make([]generatedCode, 0, req.Count)
	now := time.Now()
	for i := 0; i < req.Count; i++ {
		plain, tail, hash, err := generateInviteCode()
		if err != nil {
			writeErr(w, err)
			return
		}
		inv := &model.EmbyInvite{
			CodeHash:          hash,
			CodeTail:          tail,
			Status:            "unused",
			Note:              req.Note,
			LibraryScope:      scope,
			LibraryIDs:        req.LibraryIDs,
			LibraryNames:      req.LibraryNames,
			AllowPoolFallback: allowFb,
			AllowMainDirect:   req.AllowMainDirect,
			ValidDays:         req.ValidDays,
			ExpiresAt:         expPtr,
			Activities: []model.InviteActivity{
				{Action: "邀请码已生成", Time: now.Format("2006/1/2 15:04:05")},
			},
		}
		if err := s.store.CreateEmbyInvite(inv); err != nil {
			writeErr(w, err)
			return
		}
		created = append(created, generatedCode{ID: inv.ID, Code: plain, CodeTail: tail})
	}
	s.log.Info("invite", "生成一次性邀请码 %d 个 (valid_days=%d, scope=%s, note=%s)", len(created), req.ValidDays, scope, req.Note)
	writeJSON(w, http.StatusOK, map[string]any{
		"codes":         created,
		"valid_days":    req.ValidDays,
		"expires_at":    expPtr,
		"library_scope": scope,
		"library_names": req.LibraryNames,
	})
}

// handlePortalInvitePreview lets the /emby-signup page display invite validity & expiration before submitting.
func (s *Server) handlePortalInvitePreview(w http.ResponseWriter, r *http.Request) {
	pcfg, _ := s.store.GetProxyConfig()
	if pcfg != nil && !pcfg.EnableSelfPortal {
		writeJSON(w, http.StatusForbidden, map[string]any{"valid": false, "message": "注册入口已关闭"})
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if len(strings.ReplaceAll(strings.ReplaceAll(code, "-", ""), " ", "")) < 12 {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": ""})
		return
	}
	inv, err := s.store.FindEmbyInviteByHash(hashInviteCode(code))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": "邀请码无效，请检查是否输入正确"})
		return
	}
	if inv.Status != "unused" {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "status": inv.Status, "message": "该邀请码已被使用或已撤销"})
		return
	}
	if inv.ExpiresAt != nil && time.Now().After(*inv.ExpiresAt) {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "status": "expired", "message": "该邀请码已过期"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":         true,
		"status":        inv.Status,
		"valid_days":    inv.ValidDays,
		"expires_at":    inv.ExpiresAt,
		"library_scope": inv.LibraryScope,
		"library_names": inv.LibraryNames,
		"message":       "邀请码有效",
	})
}

func (s *Server) handleRenewEmbyInvite(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		AddDays   int  `json:"add_days"`
		Permanent bool `json:"permanent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	inv, err := s.store.RenewEmbyInvite(id, req.AddDays, req.Permanent)
	if err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("invite", "续期邀请码 #%d (user=%s, add_days=%d, permanent=%v)", id, inv.Username, req.AddDays, req.Permanent)
	writeJSON(w, http.StatusOK, inv)
}

func (s *Server) handleRevokeEmbyInvite(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	inv, err := s.store.GetEmbyInvite(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邀请码记录不存在"})
		return
	}
	embyDeleted := false
	embyErr := ""
	if inv.EmbyUserID != "" {
		if derr := s.deleteUpstreamEmbyUser(r.Context(), inv.EmbyUserID); derr != nil {
			embyErr = derr.Error()
			s.log.Warn("invite", "撤销邀请码 #%d 删除上游 Emby 用户 [%s] 失败: %v", id, inv.Username, derr)
		} else {
			embyDeleted = true
		}
		s.cleanupLocalUserData(inv.EmbyUserID)
	}
	if err := s.store.DeleteEmbyInvite(id); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("invite", "已删除邀请码 #%d (tail=%s, user=%s, emby_deleted=%v)", id, inv.CodeTail, inv.Username, embyDeleted)
	msg := "已删除邀请码记录"
	if inv.EmbyUserID != "" {
		if embyDeleted {
			msg = fmt.Sprintf("已删除邀请码及 Emby 用户 [%s] 与关联 115 资料", inv.Username)
		} else {
			msg = fmt.Sprintf("已删除邀请码并清理本地绑定（上游 Emby 删除提示: %s）", embyErr)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg, "emby_deleted": embyDeleted})
}

func (s *Server) handleListEmbyLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.fetchUpstreamEmbyLibraries(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, libs)
}

func (s *Server) handleListNonInviteEmbyUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListNonInviteEmbyUsers(r.URL.Query().Get("keyword"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

// --- Public Signup Page & API (/emby-signup & POST /api/portal/signup) ---

func (s *Server) handleServeSignupPage(w http.ResponseWriter, r *http.Request) {
	pcfg, _ := s.store.GetProxyConfig()
	if pcfg != nil && !pcfg.EnableSelfPortal {
		http.Error(w, "邀请码注册入口未开启，请联系管理员", http.StatusForbidden)
		return
	}
	if s.webFS == nil {
		http.Error(w, "signup ui missing", http.StatusNotFound)
		return
	}
	b, err := fs.ReadFile(s.webFS, "signup.html")
	if err != nil {
		http.Error(w, "signup.html not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func (s *Server) handlePortalSignup(w http.ResponseWriter, r *http.Request) {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || !pcfg.EnableSelfPortal {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "自助注册功能已关闭"})
		return
	}
	if strings.TrimSpace(pcfg.UpstreamURL) == "" || strings.TrimSpace(pcfg.APIKey) == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "管理员尚未在「SkyProxy -> 加速引擎与策略」中配置 Emby 地址和 API Key"})
		return
	}

	var req struct {
		InviteCode string `json:"invite_code"`
		Username   string `json:"username"`
		Password   string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	req.InviteCode = strings.TrimSpace(req.InviteCode)
	req.Username = strings.TrimSpace(req.Username)
	if req.InviteCode == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入邀请码"})
		return
	}
	if len(req.Username) < 2 || len(req.Username) > 32 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "用户名长度需为 2~32 个字符"})
		return
	}
	if len(req.Password) < 4 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "密码长度至少 4 位"})
		return
	}

	inv, err := s.store.FindEmbyInviteByHash(hashInviteCode(req.InviteCode))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邀请码无效，请核对后重试"})
		return
	}
	if inv.Status != "unused" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "该邀请码已被使用或已撤销"})
		return
	}
	if inv.ExpiresAt != nil && time.Now().After(*inv.ExpiresAt) {
		_ = s.store.MarkEmbyInviteStatus(inv.ID, "expired", "尝试注册时已过期")
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "该邀请码已过期，请联系管理员重新获取"})
		return
	}

	// Create user in upstream Emby (standard Emby API)
	embyUserID, createdName, err := s.createUpstreamEmbyUser(r.Context(), req.Username, req.Password, inv.LibraryScope, inv.LibraryIDs)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "创建 Emby 账号失败: " + err.Error()})
		return
	}

	claimed, err := s.store.ClaimEmbyInvite(inv.ID, embyUserID, createdName, "已通过邀请码注册 Emby 账号")
	if err != nil || !claimed {
		// Roll back created Emby user if another concurrent request won the invite code
		_ = s.deleteUpstreamEmbyUser(r.Context(), embyUserID)
		writeJSON(w, http.StatusConflict, map[string]string{"error": "该邀请码刚被占用，请换一个邀请码重试"})
		return
	}

	_ = s.store.UpsertEmbyUser(&model.EmbyUser{
		EmbyUserID:        embyUserID,
		Username:          createdName,
		SubAccountID:      0,
		AllowPoolFallback: inv.AllowPoolFallback,
		AllowMainDirect:   inv.AllowMainDirect,
		IsAdmin:           false,
		LastActivityAt:    time.Now().Format(time.RFC3339),
	})

	tok := signViewerToken(s.cfg.JWTSecret, createdName, embyUserID, 7*24*time.Hour)
	s.log.Info("invite", "新用户 [%s] (embyID=%s) 通过邀请码尾码 [%s] 注册成功", createdName, embyUserID, inv.CodeTail)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":        tok,
		"username":     createdName,
		"emby_user_id": embyUserID,
		"message":      "Emby 账号注册成功！即将进入个人中心绑定 115 网盘",
	})
}

// --- Upstream Emby REST Helpers (compatible with Official Emby & standard Go Emby) ---

func (s *Server) embyHTTPClient() *http.Client {
	if s.embyClient != nil {
		return s.embyClient
	}
	return &http.Client{Timeout: 12 * time.Second}
}

func (s *Server) fetchUpstreamEmbyLibraries(ctx context.Context) ([]model.EmbyMediaFolder, error) {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || strings.TrimSpace(pcfg.UpstreamURL) == "" || strings.TrimSpace(pcfg.APIKey) == "" {
		return nil, errors.New("请先在「SkyProxy -> 加速引擎与策略」中配置上游 Emby 地址和 API Key")
	}
	u := strings.TrimRight(pcfg.UpstreamURL, "/") + "/Library/MediaFolders?api_key=" + url.QueryEscape(pcfg.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.embyHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Emby 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Emby /Library/MediaFolders 返回 HTTP %d", resp.StatusCode)
	}

	var wrapper struct {
		Items []struct {
			Id             string `json:"Id"`
			Name           string `json:"Name"`
			CollectionType string `json:"CollectionType"`
		} `json:"Items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&wrapper); err != nil {
		return nil, err
	}
	out := make([]model.EmbyMediaFolder, 0, len(wrapper.Items))
	for _, it := range wrapper.Items {
		if it.Id != "" {
			out = append(out, model.EmbyMediaFolder{
				ID:             it.Id,
				Name:           it.Name,
				CollectionType: it.CollectionType,
			})
		}
	}
	return out, nil
}

func (s *Server) createUpstreamEmbyUser(ctx context.Context, username, password, libraryScope string, libraryIDs []string) (string, string, error) {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || strings.TrimSpace(pcfg.UpstreamURL) == "" || strings.TrimSpace(pcfg.APIKey) == "" {
		return "", "", errors.New("未配置 Emby 地址或 API Key")
	}
	base := strings.TrimRight(pcfg.UpstreamURL, "/")
	keyQ := "?api_key=" + url.QueryEscape(pcfg.APIKey)
	cli := s.embyHTTPClient()

	// 1. POST /Users/New
	bodyBytes, _ := json.Marshal(map[string]string{"Name": username})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/Users/New"+keyQ, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", "", fmt.Errorf("Emby /Users/New 返回 HTTP %d（用户名可能已存在）", resp.StatusCode)
	}
	var created struct {
		Id     string         `json:"Id"`
		Name   string         `json:"Name"`
		Policy map[string]any `json:"Policy"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil || created.Id == "" {
		return "", "", errors.New("解析 Emby 创建用户响应失败")
	}
	if created.Name == "" {
		created.Name = username
	}

	// 2. POST /Users/{id}/Password
	if password != "" {
		pwBody, _ := json.Marshal(map[string]any{
			"Id":            created.Id,
			"CurrentPw":     "",
			"NewPw":         password,
			"ResetPassword": false,
		})
		pwReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/Users/"+url.PathEscape(created.Id)+"/Password"+keyQ, bytes.NewReader(pwBody))
		pwReq.Header.Set("Content-Type", "application/json")
		pwResp, perr := cli.Do(pwReq)
		if perr != nil {
			_ = s.deleteUpstreamEmbyUser(ctx, created.Id)
			return "", "", fmt.Errorf("设置密码失败: %w", perr)
		}
		_ = pwResp.Body.Close()
		if pwResp.StatusCode >= 400 {
			_ = s.deleteUpstreamEmbyUser(ctx, created.Id)
			return "", "", fmt.Errorf("设置密码返回 HTTP %d", pwResp.StatusCode)
		}
	}

	// 3. POST /Users/{id}/Policy (enforce non-admin & library visibility scope)
	policy := created.Policy
	if policy == nil {
		policy = map[string]any{}
	}
	policy["IsAdministrator"] = false
	policy["EnableContentDeletion"] = false
	policy["EnableRemoteAccess"] = true
	policy["EnableMediaPlayback"] = true
	if libraryScope == "selected" {
		policy["EnableAllFolders"] = false
		policy["EnabledFolders"] = libraryIDs
	} else {
		policy["EnableAllFolders"] = true
		policy["EnabledFolders"] = []string{}
	}
	polBody, _ := json.Marshal(policy)
	polReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/Users/"+url.PathEscape(created.Id)+"/Policy"+keyQ, bytes.NewReader(polBody))
	polReq.Header.Set("Content-Type", "application/json")
	if polResp, err := cli.Do(polReq); err == nil {
		_ = polResp.Body.Close()
	}

	return created.Id, created.Name, nil
}

func (s *Server) deleteUpstreamEmbyUser(ctx context.Context, embyUserID string) error {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || strings.TrimSpace(pcfg.UpstreamURL) == "" || strings.TrimSpace(pcfg.APIKey) == "" {
		return errors.New("未配置 Emby 地址或 API Key")
	}
	base := strings.TrimRight(pcfg.UpstreamURL, "/")
	u := fmt.Sprintf("%s/Users/%s?api_key=%s", base, url.PathEscape(embyUserID), url.QueryEscape(pcfg.APIKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	resp, err := s.embyHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
