package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListPlugins()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetPluginCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := s.store.GetPluginCategories()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) handleSavePluginCategories(w http.ResponseWriter, r *http.Request) {
	var cats []store.PluginCategory
	if err := json.NewDecoder(r.Body).Decode(&cats); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无法解析插件分类数据"})
		return
	}
	cleaned := make([]store.PluginCategory, 0, len(cats))
	for _, c := range cats {
		name := strings.TrimSpace(c.Name)
		id := strings.TrimSpace(c.ID)
		if name == "" || id == "" {
			continue
		}
		if c.Keys == nil {
			c.Keys = []string{}
		}
		cleaned = append(cleaned, store.PluginCategory{ID: id, Name: name, Keys: c.Keys})
	}
	if err := s.store.SavePluginCategories(cleaned); err != nil {
		writeErr(w, err)
		return
	}
	out, _ := s.store.GetPluginCategories()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSavePlugin(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var req struct {
		Enabled  bool           `json:"enabled"`
		CronExpr string         `json:"cron_expr"`
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.CronExpr) != "" {
		if _, err := syncengine.ParseCron(req.CronExpr); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "定时表达式错误: " + err.Error()})
			return
		}
	}
	if err := s.store.SavePluginConfig(key, req.Enabled, strings.TrimSpace(req.CronExpr), req.Settings); err != nil {
		writeErr(w, err)
		return
	}
	p, _ := s.store.GetPlugin(key)
	s.log.Info("plugin", "更新插件配置 [%s] (enabled=%v cron=%s)", key, req.Enabled, req.CronExpr)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleTogglePlugin(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if key == "watcher_upload" {
		wcfg, err := s.store.GetWatcherConfig()
		if err != nil {
			writeErr(w, err)
			return
		}
		if req.Enabled {
			if strings.TrimSpace(wcfg.WatchDir) == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先点击「配置规则」填写 Emby 媒体图片监控路径"})
				return
			}
			wcfg.Enabled = true
			if err := s.store.SaveWatcherConfig(wcfg); err != nil {
				writeErr(w, err)
				return
			}
			if err := s.watchSvc.Start(s.appCtx); err != nil {
				wcfg.Enabled = false
				_ = s.store.SaveWatcherConfig(wcfg)
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "启动监控失败: " + err.Error()})
				return
			}
		} else {
			wcfg.Enabled = false
			_ = s.store.SaveWatcherConfig(wcfg)
			s.watchSvc.Stop()
		}
	}
	if err := s.store.SetPluginEnabled(key, req.Enabled); err != nil {
		writeErr(w, err)
		return
	}
	p, _ := s.store.GetPlugin(key)
	s.log.Info("plugin", "切换插件 [%s] 状态 -> %v", key, req.Enabled)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleRunPlugin(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	summary, err := s.pluginSvc.Run(r.Context(), key)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"summary": summary})
}
