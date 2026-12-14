package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"skystrm/internal/model"
	"skystrm/internal/pt"
)

func writeErrCode(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func sanitizePTSite(site model.PTSite) model.PTSite {
	site.Cookie = ""
	site.APIKey = ""
	site.Passkey = ""
	return site
}

func sanitizePTConfig(cfg model.PTConfig) model.PTConfig {
	cfg.CookieCloudPassword = ""
	cfg.QBPassword = ""
	cfg.TRPassword = ""
	return cfg
}

func (s *Server) handlePTPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, pt.BuiltinSitePresets)
}

func (s *Server) handleGetPTConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetPTConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if s.ptSvc != nil {
		cfg.CheckinTodayTarget = s.ptSvc.TodayCheckinTarget(cfg)
	}
	writeJSON(w, http.StatusOK, sanitizePTConfig(*cfg))
}

func (s *Server) handleSavePTConfig(w http.ResponseWriter, r *http.Request) {
	var in model.PTConfig
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErrCode(w, http.StatusBadRequest, "无效的 PT 配置 JSON")
		return
	}
	if err := s.store.SavePTConfig(&in); err != nil {
		writeErr(w, err)
		return
	}
	saved, err := s.store.GetPTConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if s.ptSvc != nil {
		saved.CheckinTodayTarget = s.ptSvc.TodayCheckinTarget(saved)
	}
	writeJSON(w, http.StatusOK, sanitizePTConfig(*saved))
}

func (s *Server) handlePTCookieCloudSync(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	var req struct {
		AutoImport bool   `json:"auto_import"`
		BrowserUA  string `json:"browser_ua"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ua := strings.TrimSpace(req.BrowserUA)
	if ua == "" {
		ua = strings.TrimSpace(r.Header.Get("User-Agent"))
	}
	res, err := s.ptSvc.SyncCookieCloudWithUA(r.Context(), req.AutoImport, ua)
	if err != nil {
		writeErrCode(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePTQBTest(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	var req struct {
		QBURL      string `json:"qb_url"`
		QBUsername string `json:"qb_username"`
		QBPassword string `json:"qb_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, http.StatusBadRequest, "请求参数无效")
		return
	}
	ver, err := s.ptSvc.TestQBConnection(r.Context(), req.QBURL, req.QBUsername, req.QBPassword)
	if err != nil {
		writeErrCode(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver, "message": "连接成功，qBittorrent " + ver})
}

func (s *Server) handlePTTRTest(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	var req struct {
		TRURL      string `json:"tr_url"`
		TRUsername string `json:"tr_username"`
		TRPassword string `json:"tr_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, http.StatusBadRequest, "请求参数无效")
		return
	}
	info, err := s.ptSvc.TestTRConnection(r.Context(), req.TRURL, req.TRUsername, req.TRPassword)
	if err != nil {
		writeErrCode(w, http.StatusBadGateway, err.Error())
		return
	}
	msg := "连接成功，Transmission " + strings.TrimSpace(info.Version)
	if strings.TrimSpace(info.DownloadDir) != "" {
		msg += " · 默认目录: " + strings.TrimSpace(info.DownloadDir)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"version":      info.Version,
		"download_dir": info.DownloadDir,
		"message":      msg,
	})
}

func (s *Server) handleListPTSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.store.ListPTSites()
	if err != nil {
		writeErr(w, err)
		return
	}
	out := make([]model.PTSite, 0, len(sites))
	for _, st := range sites {
		out = append(out, sanitizePTSite(st))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSavePTSite(w http.ResponseWriter, r *http.Request) {
	var in model.PTSite
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErrCode(w, http.StatusBadRequest, "无效的站点 JSON")
		return
	}
	if idStr := strings.TrimSpace(r.PathValue("id")); idStr != "" {
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || id <= 0 {
			writeErrCode(w, http.StatusBadRequest, "无效的站点 ID")
			return
		}
		in.ID = id
	}
	if strings.TrimSpace(in.BaseURL) == "" && strings.TrimSpace(in.Domain) == "" {
		writeErrCode(w, http.StatusBadRequest, "请填写站点域名或网址")
		return
	}
	if strings.TrimSpace(in.BaseURL) == "" {
		in.BaseURL = "https://" + strings.TrimSpace(in.Domain)
	}
	if err := s.store.SavePTSite(&in); err != nil {
		writeErr(w, err)
		return
	}
	saved, err := s.store.GetPTSite(in.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, sanitizePTSite(in))
		return
	}
	writeJSON(w, http.StatusOK, sanitizePTSite(*saved))
}

func (s *Server) handleDeletePTSite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的站点 ID")
		return
	}
	if err := s.store.DeletePTSite(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePatchPTSiteFlags(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的站点 ID")
		return
	}
	var req struct {
		CheckinEnabled *bool `json:"checkin_enabled"`
		LoginEnabled   *bool `json:"login_enabled"`
		SearchEnabled  *bool `json:"search_enabled"`
		UseProxy       *bool `json:"use_proxy"`
		OnlyFree       *bool `json:"only_free"`
		Enabled        *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, http.StatusBadRequest, "无效的参数")
		return
	}
	site, err := s.store.PatchPTSiteFlags(id, req.CheckinEnabled, req.LoginEnabled, req.SearchEnabled, req.UseProxy, req.OnlyFree, req.Enabled)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sanitizePTSite(*site))
}

func (s *Server) handleProbePTSite(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的站点 ID")
		return
	}
	rep, err := s.ptSvc.AutoDetectProxyOne(r.Context(), id)
	if err != nil {
		writeErrCode(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleProbeAllPTSites(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	items := s.ptSvc.AutoDetectProxyAll(r.Context())
	okCnt, proxyCnt, changedCnt := 0, 0, 0
	for _, it := range items {
		if it.OK {
			okCnt++
		}
		if it.UseProxy {
			proxyCnt++
		}
		if it.Changed {
			changedCnt++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":   len(items),
		"ok":      okCnt,
		"proxy":   proxyCnt,
		"changed": changedCnt,
		"items":   items,
		"message": "测连完成：正常 " + strconv.Itoa(okCnt) + "/" + strconv.Itoa(len(items)) + "，其中 " + strconv.Itoa(proxyCnt) + " 个走代理，已自动调整 " + strconv.Itoa(changedCnt) + " 个站点",
	})
}

func (s *Server) handlePTCheckinSite(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的站点 ID")
		return
	}
	res, err := s.ptSvc.CheckinOne(r.Context(), id)
	if err != nil {
		writeErrCode(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePTCheckinAll(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	res := s.ptSvc.CheckinAll(r.Context())
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePTLoginAll(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	res := s.ptSvc.SimulateLoginAll(r.Context(), false)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePTCheckinLogs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	logs, err := s.store.ListPTCheckinLogs(limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func parseCommaInt64s(raw string) []int64 {
	var out []int64
	for _, part := range strings.Split(strings.TrimSpace(raw), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if id, err := strconv.ParseInt(part, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func (s *Server) handlePTSearch(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeErrCode(w, http.StatusBadRequest, "请输入搜索关键词")
		return
	}
	siteIDs := parseCommaInt64s(r.URL.Query().Get("site_ids"))
	onlyFree := r.URL.Query().Get("only_free") == "1" || r.URL.Query().Get("only_free") == "true"
	items, errs := s.ptSvc.SearchSelected(r.Context(), q, siteIDs, onlyFree)
	if items == nil {
		items = []pt.SearchResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"errors": errs,
	})
}

func (s *Server) handleListPTDownloads(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	jobs, err := s.store.ListPTDownloadJobs(status, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) handlePushPTDownload(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	var req pt.PushToQBRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, http.StatusBadRequest, "请求参数无效")
		return
	}
	job, err := s.ptSvc.PushToQB(r.Context(), req)
	if err != nil {
		writeErrCode(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleRetryPTUpload(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	forceReal := r.URL.Query().Get("force_real") == "1" || r.URL.Query().Get("force_real") == "true"
	if err := s.ptSvc.RetryUploadJob(r.Context(), id, forceReal); err != nil {
		writeErrCode(w, http.StatusBadRequest, err.Error())
		return
	}
	msg := "已重新加入 115 秒传队列"
	if forceReal {
		msg = "已放行真实上传并加入 115 上传队列"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (s *Server) handleTransferPTToTR(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	if err := s.ptSvc.TransferJobToTR(r.Context(), id); err != nil {
		writeErrCode(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已加入 Transmission 转种校验队列（原文件不移动，校验 100% 后自动从 qB 仅删种）"})
}

func (s *Server) handlePatchPTDownloadSeedHours(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	var req struct {
		MinSeedHours *int `json:"min_seed_hours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MinSeedHours == nil {
		writeErrCode(w, http.StatusBadRequest, "请提供有效的保种时长 min_seed_hours")
		return
	}
	hours := *req.MinSeedHours
	if hours < -1 || hours > 87600 {
		writeErrCode(w, http.StatusBadRequest, "保种时长范围应为 -1（永久保种）或 1 ~ 87600 小时")
		return
	}
	if hours == 0 {
		hours = -1
	}
	job, err := s.store.GetPTDownloadJob(id)
	if err != nil || job == nil {
		writeErrCode(w, http.StatusNotFound, "任务不存在")
		return
	}
	job.MinSeedHours = hours
	if err := s.store.UpdatePTDownloadJob(job); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCleanupPTDownload(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	var req struct {
		DeleteFiles *bool `json:"delete_files"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	delFiles := true
	if req.DeleteFiles != nil {
		delFiles = *req.DeleteFiles
	}
	if err := s.ptSvc.CleanupJob(r.Context(), id, delFiles); err != nil {
		writeErrCode(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已从 qBittorrent 清理该种子"})
}

func (s *Server) handleDeletePTDownload(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErrCode(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	if err := s.store.DeletePTDownloadJob(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePollPTDownloads(w http.ResponseWriter, r *http.Request) {
	if s.ptSvc == nil {
		writeErrCode(w, http.StatusServiceUnavailable, "PT 服务未初始化")
		return
	}
	if err := s.ptSvc.PollAndProcessJobs(r.Context()); err != nil {
		writeErrCode(w, http.StatusBadGateway, err.Error())
		return
	}
	jobs, err := s.store.ListPTDownloadJobs("", 100)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}
