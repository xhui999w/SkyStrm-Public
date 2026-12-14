package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
)

// --- 115 Sub Accounts (公共负载均衡小号池 / 观众自绑 / 额外源盘) ---

func (s *Server) handleQuerySubAccounts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	res, err := s.store.QuerySubAccounts(q.Get("nickname"), q.Get("role"), page, pageSize)
	if err != nil {
		writeErr(w, err)
		return
	}
	leases := s.proxySvc.ActiveLeases()
	for i := range res.Items {
		res.Items[i].ActiveLeases = leases[res.Items[i].ID]
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListAllSubAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAllSubAccounts()
	if err != nil {
		writeErr(w, err)
		return
	}
	leases := s.proxySvc.ActiveLeases()
	for i := range list {
		list[i].ActiveLeases = leases[list[i].ID]
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSaveSubAccount(w http.ResponseWriter, r *http.Request) {
	var a model.SubAccount
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(a.Nickname) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "账号昵称不能为空"})
		return
	}
	// Preserve existing credentials & runtime fields when editing metadata only
	if a.ID > 0 {
		if existing, err := s.store.GetSubAccount(a.ID); err == nil {
			if strings.TrimSpace(a.Cookie) == "" {
				a.Cookie = existing.Cookie
			}
			if strings.TrimSpace(a.AccessToken) == "" {
				a.AccessToken = existing.AccessToken
			}
			if strings.TrimSpace(a.RefreshToken) == "" {
				a.RefreshToken = existing.RefreshToken
			}
			if strings.TrimSpace(a.RecyclePassword) == "" {
				a.RecyclePassword = existing.RecyclePassword
			}
			if strings.TrimSpace(a.CacheCID) == "" {
				a.CacheCID = existing.CacheCID
			}
			if a.OwnerEmbyUserID == "" {
				a.OwnerEmbyUserID = existing.OwnerEmbyUserID
			}
			a.HitCount = existing.HitCount
			a.IsVIP = existing.IsVIP
			a.VIPExpire = existing.VIPExpire
			if a.HealthStatus == "" {
				a.HealthStatus = "healthy"
			}
		}
	} else {
		a.Enabled = true
		a.HealthStatus = "healthy"
	}
	if strings.TrimSpace(a.Cookie) != "" {
		detCtx, detCancel := context.WithTimeout(r.Context(), 8*time.Second)
		if isVIP, vipExp := p115.DetectCookieVIP(detCtx, a.Cookie, a.UserAgent); isVIP || vipExp > 0 || a.ID == 0 {
			a.IsVIP = isVIP
			a.VIPExpire = vipExp
		}
		detCancel()
	}
	if err := s.store.SaveSubAccount(&a); err != nil {
		writeErr(w, err)
		return
	}
	s.drivers.InvalidateSubAccount(a.ID)
	s.log.Info("subaccount", "保存 115 小号 [%s] (role=%s type=%s cookie_type=%s)", a.Nickname, a.PoolRole, a.Type, a.CookieType)
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleBatchDeleteSubAccounts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.BatchDeleteSubAccounts(req.IDs); err != nil {
		writeErr(w, err)
		return
	}
	for _, id := range req.IDs {
		s.drivers.InvalidateSubAccount(id)
	}
	s.log.Info("subaccount", "批量删除 115 小号 %d 个", len(req.IDs))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": len(req.IDs)})
}

func (s *Server) handleTestSubAccount(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	drv, err := s.drivers.GetSubAccount(id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	msg, err := drv.TestAuth(r.Context())
	if err != nil {
		_ = s.store.UpdateSubAccountHealth(id, "expired", 0, err.Error())
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.UpdateSubAccountHealth(id, "healthy", 0, "")
	vipTag := ""
	if sub, serr := s.store.GetSubAccount(id); serr == nil && strings.TrimSpace(sub.Cookie) != "" {
		isVIP, vipExp := p115.DetectCookieVIP(r.Context(), sub.Cookie, sub.UserAgent)
		_ = s.store.UpdateSubAccountVIP(id, isVIP, vipExp)
		if isVIP {
			vipTag = " · 👑 115 VIP"
		} else {
			vipTag = " · 非会员"
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg + vipTag})
}

func (s *Server) handleResetSubAccountHealth(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.UpdateSubAccountHealth(id, "healthy", 0, ""); err != nil {
		writeErr(w, err)
		return
	}
	s.drivers.InvalidateSubAccount(id)
	s.log.Info("subaccount", "已重置 115 小号 #%d 健康与熔断状态", id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "healthy"})
}

func (s *Server) handleCleanSubAccountCache(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	forceAll := r.URL.Query().Get("all") == "true"
	deleted, freed, err := s.proxySvc.CleanSubAccountCache(r.Context(), id, forceAll)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":     deleted,
		"freed_bytes": freed,
		"message":     fmt.Sprintf("已清理 %d 个缓存文件，释放 %.2f GB", deleted, float64(freed)/(1024*1024*1024)),
	})
}

// --- Emby Users ---

func (s *Server) handleQueryEmbyUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	res, err := s.store.QueryEmbyUsers(q.Get("keyword"), page, pageSize)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpsertEmbyUser(w http.ResponseWriter, r *http.Request) {
	var u model.EmbyUser
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(u.EmbyUserID) == "" || strings.TrimSpace(u.Username) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Emby 用户 ID 和用户名不能为空"})
		return
	}
	if err := s.store.UpsertEmbyUser(&u); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleSyncEmbyUsers(w http.ResponseWriter, r *http.Request) {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || strings.TrimSpace(pcfg.UpstreamURL) == "" || strings.TrimSpace(pcfg.APIKey) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先在「302 直链反代」中配置 Emby/Jellyfin 地址和 API Key"})
		return
	}
	endpoint := strings.TrimRight(pcfg.UpstreamURL, "/") + "/Users?api_key=" + url.QueryEscape(pcfg.APIKey)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		writeErr(w, err)
		return
	}
	cli := &http.Client{Timeout: 10 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "连接 Emby/Jellyfin 失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Emby/Jellyfin 返回 HTTP %d", resp.StatusCode)})
		return
	}
	var users []struct {
		Id               string `json:"Id"`
		Name             string `json:"Name"`
		LastActivityDate string `json:"LastActivityDate"`
		Policy           struct {
			IsAdministrator bool `json:"IsAdministrator"`
		} `json:"Policy"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&users); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "解析 Emby 用户列表失败: " + err.Error()})
		return
	}
	for _, u := range users {
		_ = s.store.UpsertEmbyUser(&model.EmbyUser{
			EmbyUserID:        u.Id,
			Username:          u.Name,
			AllowPoolFallback: true,
			IsAdmin:           u.Policy.IsAdministrator,
			LastActivityAt:    u.LastActivityDate,
		})
	}
	s.log.Info("subaccount", "已从 %s 同步 %d 个用户", pcfg.UpstreamType, len(users))
	writeJSON(w, http.StatusOK, map[string]any{"synced": len(users)})
}

func (s *Server) handleBindEmbyUser(w http.ResponseWriter, r *http.Request) {
	embyUserID := r.PathValue("embyUserId")
	var req struct {
		SubAccountID      int64 `json:"sub_account_id"`
		AllowPoolFallback *bool `json:"allow_pool_fallback"`
		AllowMainDirect   *bool `json:"allow_main_direct"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.BindEmbyUserSubAccount(embyUserID, req.SubAccountID); err != nil {
		writeErr(w, err)
		return
	}
	if req.AllowPoolFallback != nil {
		if err := s.store.SetEmbyUserPoolFallback(embyUserID, *req.AllowPoolFallback); err != nil {
			writeErr(w, err)
			return
		}
	}
	if req.AllowMainDirect != nil {
		if err := s.store.SetEmbyUserMainDirect(embyUserID, *req.AllowMainDirect); err != nil {
			writeErr(w, err)
			return
		}
	}
	s.log.Info("subaccount", "更新 Emby 用户 [%s] 绑定小号 ID=%d, allow_pool=%v, allow_main=%v",
		embyUserID, req.SubAccountID, req.AllowPoolFallback != nil && *req.AllowPoolFallback, req.AllowMainDirect != nil && *req.AllowMainDirect)
	resp := map[string]any{"emby_user_id": embyUserID, "sub_account_id": req.SubAccountID}
	if req.AllowPoolFallback != nil {
		resp["allow_pool_fallback"] = *req.AllowPoolFallback
	}
	if req.AllowMainDirect != nil {
		resp["allow_main_direct"] = *req.AllowMainDirect
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleToggleEmbyUserMainDirect(w http.ResponseWriter, r *http.Request) {
	embyUserID := r.PathValue("embyUserId")
	var req struct {
		AllowMainDirect bool `json:"allow_main_direct"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SetEmbyUserMainDirect(embyUserID, req.AllowMainDirect); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("subaccount", "更新 Emby 用户 [%s] 允许直连 115 主号=%v", embyUserID, req.AllowMainDirect)
	writeJSON(w, http.StatusOK, map[string]any{"emby_user_id": embyUserID, "allow_main_direct": req.AllowMainDirect})
}

func (s *Server) handleToggleEmbyUserFallback(w http.ResponseWriter, r *http.Request) {
	embyUserID := r.PathValue("embyUserId")
	var req struct {
		AllowPoolFallback bool `json:"allow_pool_fallback"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SetEmbyUserPoolFallback(embyUserID, req.AllowPoolFallback); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("subaccount", "更新 Emby 用户 [%s] 公共小号池降级开关=%v", embyUserID, req.AllowPoolFallback)
	writeJSON(w, http.StatusOK, map[string]any{"emby_user_id": embyUserID, "allow_pool_fallback": req.AllowPoolFallback})
}

func (s *Server) handleDeleteEmbyUser(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteEmbyUser(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
