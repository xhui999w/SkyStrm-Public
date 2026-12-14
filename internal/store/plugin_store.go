package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"skystrm/internal/model"
)

func DefaultPlugins() []model.PluginConfig {
	return []model.PluginConfig{
		{
			Key:         "org_recognition",
			Name:        "识别规则",
			Description: "配置最小视频过滤、整理黑名单、自定义识别词、自定义正则与发布组扩展，增强媒体识别准确率",
			Enabled:     true,
			CronExpr:    "",
			Settings:    map[string]any{},
			SortOrder:   -4,
		},
		{
			Key:         "org_rename",
			Name:        "重命名规则",
			Description: "配置电影/剧集文件夹、季目录与文件名命名模板，支持变量与可选块语法",
			Enabled:     true,
			CronExpr:    "",
			Settings:    map[string]any{},
			SortOrder:   -3,
		},
		{
			Key:         "org_category",
			Name:        "二级分类策略",
			Description: "自动整理时按电影/剧集类型、地区、语言自动归类到对应 115 文件夹 CID（YAML 规则）",
			Enabled:     true,
			CronExpr:    "",
			Settings:    map[string]any{},
			SortOrder:   -2,
		},
		{
			Key:         "org_wash",
			Name:        "洗版策略",
			Description: "自动整理遇到重复资源时，按分辨率、介质质量与特效优先级自动洗版（需先启用二级分类）",
			Enabled:     true,
			CronExpr:    "",
			Settings:    map[string]any{},
			SortOrder:   -1,
		},
		{
			Key:         "watcher_upload",
			Name:        "监控上传",
			Description: "实时监控本地 Emby 媒体图片变动并自动回传至 115 网盘（监控路径须位于全量同步本地目录内）",
			Enabled:     false,
			CronExpr:    "",
			Settings:    map[string]any{},
			SortOrder:   0,
		},
		{
			Key:         "alist_sync",
			Name:        "ALIST同步",
			Description: "用于生成基于alist的strm，不要用来同步115，记得关闭alist里面的签名（有两处），OpenList应该也是可以的。",
			CronExpr:    "0 */6 * * *",
			Settings: map[string]any{
				"alist_url":   "http://127.0.0.1:5244",
				"token":       "",
				"remote_path": "/",
				"local_dir":   "./strm/alist",
				"video_exts":  "mp4,mkv,iso,avi,ts,rmvb,wmv",
			},
			SortOrder: 1,
		},
		{
			Key:         "library_cover",
			Name:        "媒体库封面生成",
			Description: "自动为你的媒体库生成精美海报，可定时执行",
			CronExpr:    "0 4 * * *",
			Settings: map[string]any{
				"media_dir":    "./strm",
				"output_dir":   "./data/covers",
				"library_name": "影视库",
				"subtitle":     "SkyStrm Collection",
			},
			SortOrder: 2,
		},
		{
			Key:         "p115_clean_folder",
			Name:        "115文件夹清空",
			Description: "可以定时清空115文件夹，一定要保证cid是对的",
			CronExpr:    "0 3 * * *",
			Settings: map[string]any{
				"account_id": 1,
				"cids":       "",
				"keep_days":  0,
			},
			SortOrder: 3,
		},
		{
			Key:         "p115_clean_recycle",
			Name:        "115回收站清空",
			Description: "可以定时清空115回收站，数据无价，清空了就真没了",
			CronExpr:    "30 3 * * *",
			Settings: map[string]any{
				"account_id": 1,
				"password":   "",
			},
			SortOrder: 4,
		},
		{
			Key:         "aliyun_clean_folder",
			Name:        "阿里云盘文件夹清空",
			Description: "可以定时清空阿里云盘的文件夹，id一定要对",
			CronExpr:    "0 3 * * *",
			Settings: map[string]any{
				"refresh_token": "",
				"drive_id":      "",
				"folder_ids":    "",
			},
			SortOrder: 5,
		},
		{
			Key:         "aliyun_clean_recycle",
			Name:        "阿里云盘回收站清空",
			Description: "可以定时清空阿里云盘回收站，数据无价，清空了就真没了",
			CronExpr:    "30 3 * * *",
			Settings: map[string]any{
				"refresh_token": "",
				"drive_id":      "",
			},
			SortOrder: 6,
		},
		{
			Key:         "pan123_clean_folder",
			Name:        "123文件夹清空",
			Description: "可以定时清空123文件夹，一定要保证id是对的",
			CronExpr:    "0 3 * * *",
			Settings: map[string]any{
				"access_token": "",
				"folder_ids":   "",
			},
			SortOrder: 7,
		},
		{
			Key:         "pan123_clean_recycle",
			Name:        "123回收站清空",
			Description: "可以定时清空123回收站，数据无价，清空了就真没了",
			CronExpr:    "30 3 * * *",
			Settings: map[string]any{
				"access_token": "",
			},
			SortOrder: 8,
		},
		{
			Key:         "strm_replace",
			Name:        "STRM字符串替换",
			Description: "对.strm文件中的字符串进行替换，用于当SkyStrm地址发生变化时，替换strm文件中的地址",
			CronExpr:    "",
			Settings: map[string]any{
				"strm_dir": "./strm",
				"old_str":  "",
				"new_str":  "",
			},
			SortOrder: 9,
		},
	}
}

func (s *Store) EnsureDefaultPlugins() error {
	_, _ = s.db.Exec(`DELETE FROM plugins WHERE plugin_key = 'sy_subscribe_rules'`)
	for _, p := range DefaultPlugins() {
		raw, _ := json.Marshal(p.Settings)
		_, err := s.db.Exec(`INSERT OR IGNORE INTO plugins (plugin_key,name,description,enabled,cron_expr,settings_json,sort_order) VALUES (?,?,?,?,?,?,?)`,
			p.Key, p.Name, p.Description, boolToInt(p.Enabled), p.CronExpr, string(raw), p.SortOrder)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListPlugins() ([]model.PluginConfig, error) {
	_ = s.EnsureDefaultPlugins()
	rows, err := s.db.Query(`SELECT plugin_key,name,description,enabled,cron_expr,settings_json,last_run_at,last_run_status,last_run_summary,sort_order,updated_at FROM plugins ORDER BY sort_order ASC, plugin_key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.PluginConfig, 0, 10)
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetPlugin(key string) (*model.PluginConfig, error) {
	_ = s.EnsureDefaultPlugins()
	row := s.db.QueryRow(`SELECT plugin_key,name,description,enabled,cron_expr,settings_json,last_run_at,last_run_status,last_run_summary,sort_order,updated_at FROM plugins WHERE plugin_key=?`, key)
	return scanPlugin(row)
}

func scanPlugin(sc scanner) (*model.PluginConfig, error) {
	var p model.PluginConfig
	var en int
	var raw string
	var lastRun sql.NullTime
	if err := sc.Scan(&p.Key, &p.Name, &p.Description, &en, &p.CronExpr, &raw, &lastRun, &p.LastRunStatus, &p.LastRunSummary, &p.SortOrder, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Enabled = en == 1
	p.Settings = make(map[string]any)
	_ = json.Unmarshal([]byte(raw), &p.Settings)
	if lastRun.Valid {
		t := lastRun.Time
		p.LastRunAt = &t
	}
	return &p, nil
}

func (s *Store) SavePluginConfig(key string, enabled bool, cronExpr string, settings map[string]any) error {
	raw, _ := json.Marshal(settings)
	_, err := s.db.Exec(`UPDATE plugins SET enabled=?,cron_expr=?,settings_json=?,updated_at=? WHERE plugin_key=?`,
		boolToInt(enabled), cronExpr, string(raw), time.Now(), key)
	return err
}

func (s *Store) SetPluginEnabled(key string, enabled bool) error {
	_, err := s.db.Exec(`UPDATE plugins SET enabled=?,updated_at=? WHERE plugin_key=?`, boolToInt(enabled), time.Now(), key)
	return err
}

func (s *Store) UpdatePluginRunState(key, status, summary string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE plugins SET last_run_at=?,last_run_status=?,last_run_summary=?,updated_at=? WHERE plugin_key=?`, now, status, summary, now, key)
	return err
}

// PluginCategory defines a user-customizable group of plugins on the 插件扩展 page.
type PluginCategory struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Keys []string `json:"keys"`
}

func DefaultPluginCategories() []PluginCategory {
	return []PluginCategory{
		{
			ID:   "strm",
			Name: "STRM 管理插件",
			Keys: []string{
				"org_recognition", "org_rename", "org_category", "org_wash",
				"watcher_upload", "alist_sync", "cover_gen",
				"clean_115_dir", "clean_115_recycle", "clean_ali_dir", "clean_ali_recycle",
				"clean_123_dir", "clean_123_recycle", "strm_replace",
			},
		},
	}
}

func (s *Store) GetPluginCategories() ([]PluginCategory, error) {
	var raw string
	err := s.db.QueryRow(`SELECT categories_json FROM plugin_layout WHERE id=1`).Scan(&raw)
	var cats []PluginCategory
	if err == nil && raw != "" && raw != "[]" {
		_ = json.Unmarshal([]byte(raw), &cats)
	}
	if len(cats) == 0 {
		cats = DefaultPluginCategories()
	}
	// Drop retired sy_subscribe_rules key from any saved categories
	for i := range cats {
		filtered := make([]string, 0, len(cats[i].Keys))
		for _, k := range cats[i].Keys {
			if k != "sy_subscribe_rules" {
				filtered = append(filtered, k)
			}
		}
		cats[i].Keys = filtered
	}
	// Ensure all existing plugins appear in some category (append any newly introduced plugin to its default category or first category)
	plugins, perr := s.ListPlugins()
	if perr == nil && len(plugins) > 0 {
		assigned := map[string]bool{}
		for _, c := range cats {
			for _, k := range c.Keys {
				assigned[k] = true
			}
		}
		defMap := map[string]string{}
		for _, dc := range DefaultPluginCategories() {
			for _, k := range dc.Keys {
				defMap[k] = dc.ID
			}
		}
		for _, p := range plugins {
			if assigned[p.Key] {
				continue
			}
			targetID := defMap[p.Key]
			placed := false
			for i := range cats {
				if cats[i].ID == targetID {
					cats[i].Keys = append(cats[i].Keys, p.Key)
					placed = true
					break
				}
			}
			if !placed {
				cats[0].Keys = append(cats[0].Keys, p.Key)
			}
		}
	}
	return cats, nil
}

func (s *Store) SavePluginCategories(cats []PluginCategory) error {
	if len(cats) == 0 {
		cats = DefaultPluginCategories()
	}
	raw, err := json.Marshal(cats)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO plugin_layout(id, categories_json, updated_at) VALUES(1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET categories_json=excluded.categories_json, updated_at=excluded.updated_at`,
		string(raw), time.Now().Unix(),
	)
	return err
}
