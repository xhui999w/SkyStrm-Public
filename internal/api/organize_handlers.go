package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"skystrm/internal/model"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
)

func (s *Server) handleGetOrgConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if cfg.LastRunStatus == "running" && s.orgSvc != nil && !s.orgSvc.IsRunning() {
		cfg, err = s.store.GetOrganizeConfig()
		if err != nil {
			writeErr(w, err)
			return
		}
		if cfg.LastRunStatus == "running" && !s.orgSvc.IsRunning() {
			cfg.LastRunStatus = "interrupted"
			cfg.LastRunSummary = "上一轮整理已中断"
		}
	}
	tmdbConfigured := strings.TrimSpace(cfg.TMDBAPIKey) != ""
	if !tmdbConfigured {
		if coreCfg, cerr := s.store.GetCoreConfig(); cerr == nil && coreCfg != nil {
			tmdbConfigured = strings.TrimSpace(coreCfg.TMDBAPIKey) != ""
		}
	}
	writeJSON(w, http.StatusOK, struct {
		*model.OrganizeConfig
		TMDBConfigured bool `json:"tmdb_configured"`
	}{
		OrganizeConfig: cfg,
		TMDBConfigured: tmdbConfigured,
	})
}

func (s *Server) handleSaveOrgConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.OrganizeConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(cfg.CategoryYAML) != "" {
		if _, err := organizer.ParseCategoryPolicy(cfg.CategoryYAML); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if strings.TrimSpace(cfg.WashYAML) != "" {
		if _, err := organizer.ParseWashPolicy(cfg.WashYAML); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if err := s.store.SaveOrganizeConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "保存自动整理配置 (source_cid=%s gpt_mode=%s)", cfg.SourceCID, cfg.GPTMode)
	saved, _ := s.store.GetOrganizeConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleSaveOrgCategory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CategoryYAML string `json:"category_yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	pol, err := organizer.ParseCategoryPolicy(req.CategoryYAML)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	cfg.CategoryYAML = req.CategoryYAML
	if err := s.store.SaveOrganizeConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "保存二级分类策略成功 (电影 %d 类, 剧集 %d 类)", len(pol.Movie), len(pol.TV))
	writeJSON(w, http.StatusOK, map[string]any{"movie_count": len(pol.Movie), "tv_count": len(pol.TV)})
}

func (s *Server) handleSaveOrgSkipMetadata(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Skip *bool `json:"skip_metadata_files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Skip == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请提供附件跳过设置"})
		return
	}
	if err := s.store.SetOrganizeSkipMetadataFiles(*req.Skip); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) handleGetOrgCategorySpecs(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	specs, err := organizer.ParseCategorySpecs(cfg.CategoryYAML)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"specs": []organizer.CategorySpec{}, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"specs": specs})
}

func (s *Server) handleSaveOrgWash(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WashYAML string `json:"wash_yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	pol, err := organizer.ParseWashPolicy(req.WashYAML)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	cfg.WashYAML = req.WashYAML
	if err := s.store.SaveOrganizeConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "保存洗版策略成功 (共 %d 组策略)", len(pol.Strategies))
	writeJSON(w, http.StatusOK, map[string]any{"strategy_count": len(pol.Strategies)})
}

func (s *Server) handleResetOrgConfig(w http.ResponseWriter, r *http.Request) {
	section := r.URL.Query().Get("section")
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	def := store.DefaultOrganizeConfig()
	switch section {
	case "basic":
		cfg.SourceCID, cfg.SourcePath = "", ""
		cfg.ExistCID, cfg.ExistPath = "", ""
		cfg.RedundantCID, cfg.RedundantPath = "", ""
	case "rules":
		cfg.MinVideoMB = 0
		cfg.Blacklist = ""
		cfg.CustomWords = ""
		cfg.CustomRegex = ""
		cfg.ExtraTeams = ""
	case "gpt":
		cfg.GPTMode = "disabled"
		cfg.OpenAIBaseURL = ""
		cfg.OpenAIModel = ""
		cfg.OpenAIAPIKey = ""
	case "rename":
		cfg.MovieDirRule = def.MovieDirRule
		cfg.MovieFileRule = def.MovieFileRule
		cfg.TVDirRule = def.TVDirRule
		cfg.SeasonDirRule = def.SeasonDirRule
		cfg.EpisodeFileRule = def.EpisodeFileRule
	case "category":
		cfg.CategoryYAML = def.CategoryYAML
	case "wash":
		cfg.WashYAML = def.WashYAML
	default:
		cfg = def
	}
	if err := s.store.SaveOrganizeConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "重置自动整理配置 (section=%s)", section)
	saved, _ := s.store.GetOrganizeConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUpdatePublicWords(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	targetURL := strings.TrimSpace(req.URL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(cfg.PublicWordsURL)
	}
	httpProxy := ""
	if coreCfg, cerr := s.store.GetCoreConfig(); cerr == nil && coreCfg != nil {
		httpProxy = strings.TrimSpace(coreCfg.HTTPProxy)
	}

	content, count, source, err := organizer.FetchPublicWords(r.Context(), httpProxy, targetURL)
	if err != nil {
		s.log.Warn("organizer", "更新公共识别词失败: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SavePublicWords(targetURL, content); err != nil {
		writeErr(w, err)
		return
	}
	saved, _ := s.store.GetOrganizeConfig()
	msg := fmt.Sprintf("公共识别词已更新（共 %d 条，来源：%s）", count, source)
	s.log.Info("organizer", "%s", msg)
	writeJSON(w, http.StatusOK, map[string]any{
		"message":              msg,
		"count":                count,
		"source":               source,
		"public_words":         content,
		"public_words_url":     targetURL,
		"public_words_updated": saved.PublicWordsUpdated,
	})
}

func (s *Server) handleDebugOrganize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FileName string                `json:"file_name"`
		Config   *model.OrganizeConfig `json:"config,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.FileName) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入待调试的文件名"})
		return
	}
	res, err := s.orgSvc.DebugFilename(r.Context(), req.FileName, req.Config)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunConfiguredOrg(w http.ResponseWriter, r *http.Request) {
	sum, err := s.orgSvc.RunConfiguredOrganize(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleListOrgCache(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	res, err := s.store.QueryOrganizeCache(model.OrganizeCacheQuery{
		MediaType: q.Get("media_type"),
		Status:    q.Get("status"),
		Keyword:   q.Get("keyword"),
		TMDBID:    q.Get("tmdb_id"),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSaveOrgCache(w http.ResponseWriter, r *http.Request) {
	var c model.OrganizeCache
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(c.Title) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "片名不能为空"})
		return
	}
	if err := s.store.SaveOrganizeCache(&c); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "保存 TMDB 信息缓存 [%s] (tmdb=%d type=%s)", c.Title, c.TMDBID, c.MediaType)
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleToggleOrgCache(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SetOrganizeCacheEnabled(id, req.Enabled); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "enabled": req.Enabled})
}

func (s *Server) handleBatchDeleteOrgCache(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.BatchDeleteOrganizeCache(req.IDs); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "批量删除 TMDB 信息缓存 %d 条", len(req.IDs))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": len(req.IDs)})
}

func (s *Server) handleDeleteOrgCache(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteOrganizeCache(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleClearOrgCache(w http.ResponseWriter, r *http.Request) {
	if err := s.store.ClearOrganizeCache(); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("organizer", "已清空自动整理识别缓存")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}
