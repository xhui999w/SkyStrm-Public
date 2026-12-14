package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

// --- Full Sync ---

func (s *Server) handleGetFullSyncConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if cfg != nil && cfg.LastSyncStatus == "running" && s.syncEng != nil && !s.syncEng.IsFullSyncRunning() {
		cfg.LastSyncStatus = "failed"
		cfg.LastSyncSummary = "上次全量同步因服务重启中断，可重新启动"
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveFullSyncConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.FullSyncConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(cfg.RemoteCID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "115媒体库cid不能为空"})
		return
	}
	if strings.TrimSpace(cfg.LocalDir) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先点击「选择文件夹」选定本地媒体库目录"})
		return
	}
	if len(cfg.VideoExts) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请至少配置一个视频文件后缀"})
		return
	}
	if cfg.RemotePath == "" && cfg.AccountID > 0 {
		if drv, err := s.drivers.Get(cfg.AccountID); err == nil {
			if p, err := drv.GetDirPath(r.Context(), cfg.RemoteCID); err == nil {
				cfg.RemotePath = p
			}
		}
	}
	if err := s.store.SaveFullSyncConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("sync", "保存全量同步配置 (mode=%s cid=%s dir=%s)", cfg.SyncMode, cfg.RemoteCID, cfg.LocalDir)
	saved, _ := s.store.GetFullSyncConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleResetFullSyncConfig(w http.ResponseWriter, r *http.Request) {
	def := store.DefaultFullSyncConfig()
	if err := s.store.SaveFullSyncConfig(def); err != nil {
		writeErr(w, err)
		return
	}
	// Since LocalDir is cleared on reset, pause scheduled incremental sync until a media folder is selected again.
	if inc, err := s.store.GetIncrementalSyncConfig(); err == nil && inc != nil && inc.Enabled {
		inc.Enabled = false
		_ = s.store.SaveIncrementalSyncConfig(inc)
	}
	s.log.Info("sync", "全量同步配置已重置为默认值（需重新选择本地媒体库目录后方可同步）")
	saved, _ := s.store.GetFullSyncConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleRunFullSync(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if strings.TrimSpace(cfg.LocalDir) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先在「01 全量同步」点击「选择文件夹」选定本地媒体库目录后再执行同步"})
		return
	}
	if strings.TrimSpace(cfg.RemoteCID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先在「01 全量同步」选择 115 媒体库目录后再执行同步"})
		return
	}
	bgCtx := s.appCtx
	if bgCtx == nil {
		bgCtx = context.Background()
	}
	if err := s.syncEng.StartConfiguredFullSync(bgCtx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"started": true,
		"message": "全量同步已在后台启动，刷新或关闭页面不会中断，可查看状态栏或实时日志",
	})
}

type folderBrowser interface {
	BrowseFolder(ctx context.Context, cid string) (*p115.BrowseResult, error)
}

func (s *Server) resolve115Driver(acctID int64) (int64, p115.Driver, error) {
	if acctID <= 0 {
		if fc, err := s.store.GetFullSyncConfig(); err == nil && fc != nil && fc.AccountID > 0 {
			acctID = fc.AccountID
		}
	}
	hasCreds := func(a *model.Account) bool {
		return a != nil && (strings.TrimSpace(a.Cookie) != "" || strings.TrimSpace(a.AccessToken) != "")
	}
	if acctID > 0 {
		if a, err := s.store.GetAccount(acctID); err == nil && hasCreds(a) {
			if drv, derr := s.drivers.Get(a.ID); derr == nil && drv != nil {
				return a.ID, drv, nil
			}
		}
	}
	if list, lerr := s.store.ListAccounts(); lerr == nil && len(list) > 0 {
		for i := range list {
			a := &list[i]
			if a.Enabled && hasCreds(a) {
				if drv, derr := s.drivers.Get(a.ID); derr == nil && drv != nil {
					return a.ID, drv, nil
				}
			}
		}
		for i := range list {
			a := &list[i]
			if hasCreds(a) {
				if drv, derr := s.drivers.Get(a.ID); derr == nil && drv != nil {
					return a.ID, drv, nil
				}
			}
		}
	}
	return 0, nil, fmt.Errorf("尚未登录 115 账号，请先在「同步与整理」顶部「115 账号登录」扫码登录")
}

func (s *Server) handleBrowse115(w http.ResponseWriter, r *http.Request) {
	acctID, _ := strconv.ParseInt(r.URL.Query().Get("account_id"), 10, 64)
	cid := strings.TrimSpace(r.URL.Query().Get("cid"))
	if cid == "" {
		cid = "0"
	}

	_, drv, err := s.resolve115Driver(acctID)
	if err != nil || drv == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":      "尚未登录 115 账号，请先在「同步与整理」顶部「115 账号登录」扫码登录",
			"no_account": true,
		})
		return
	}

	if fb, ok := drv.(folderBrowser); ok {
		res, berr := fb.BrowseFolder(r.Context(), cid)
		if berr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": berr.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	dirPath, _ := drv.GetDirPath(r.Context(), cid)
	if dirPath == "" {
		dirPath = "/"
	}
	items, err := drv.ListFiles(r.Context(), cid)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	dirs := make([]p115.BrowseDir, 0)
	for _, it := range items {
		if it.IsDir {
			dirs = append(dirs, p115.BrowseDir{CID: it.FileID, Name: it.Name})
		}
	}
	writeJSON(w, http.StatusOK, &p115.BrowseResult{
		CID:         cid,
		Path:        dirPath,
		Breadcrumbs: []p115.DirCrumb{{CID: "0", Name: "根目录"}},
		Dirs:        dirs,
	})
}

type init115DirsRequest struct {
	AccountID         int64                    `json:"account_id"`
	ParentCID         string                   `json:"parent_cid"`
	ParentPath        string                   `json:"parent_path"`
	MediaName         string                   `json:"media_name"`
	SourceName        string                   `json:"source_name"`
	ExistedName       string                   `json:"existed_name"`
	RedundantName     string                   `json:"redundant_name"`
	OnlySubCategories bool                     `json:"only_sub_categories"`
	MediaCID          string                   `json:"media_cid"`
	MediaPath         string                   `json:"media_path"`
	InitSubCategories *bool                    `json:"init_sub_categories"`
	SubCategories     []string                 `json:"sub_categories"`
	CategoryRules     []organizer.CategorySpec `json:"category_rules"`
	SaveConfig        *bool                    `json:"save_config"`
}

var defaultMediaSubCategories = []string{
	"动画电影", "华语电影", "外语电影",
	"日番", "国漫", "国产剧", "欧美剧", "日韩剧", "儿童", "其他",
	"音乐", "未分类",
}

type init115DirItem struct {
	Role   string `json:"role"`
	Label  string `json:"label"`
	Name   string `json:"name"`
	CID    string `json:"cid"`
	Path   string `json:"path"`
	Status string `json:"status"` // "created" | "existed"
}

type init115DirsResponse struct {
	AccountID       int64                     `json:"account_id"`
	ParentCID       string                    `json:"parent_cid"`
	ParentPath      string                    `json:"parent_path"`
	MediaCID        string                    `json:"media_cid"`
	MediaPath       string                    `json:"media_path"`
	Saved           bool                      `json:"saved"`
	CreatedCount    int                       `json:"created_count"`
	ReusedCount     int                       `json:"reused_count"`
	SubCreatedCount int                       `json:"sub_created_count"`
	SubReusedCount  int                       `json:"sub_reused_count"`
	CategoryBound   bool                      `json:"category_bound"`
	Dirs            map[string]init115DirItem `json:"dirs"`
	SubDirs         []init115DirItem          `json:"sub_dirs,omitempty"`
}

func join115Path(parentPath, child string) string {
	p := strings.TrimSpace(parentPath)
	if p == "" || p == "/" {
		return "/" + child
	}
	return "/" + strings.Trim(p, "/") + "/" + child
}

func (s *Server) handleInit115Dirs(w http.ResponseWriter, r *http.Request) {
	var req init115DirsRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	acctID, drv, err := s.resolve115Driver(req.AccountID)
	if err != nil || drv == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":      "尚未登录 115 账号，请先在「同步与整理」顶部「115 账号登录」扫码登录后再一键生成目录",
			"no_account": true,
		})
		return
	}
	res, err := s.init115DirsWithDriver(r.Context(), acctID, drv, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) list115ChildMap(ctx context.Context, drv p115.Driver, parentCID string) (map[string]string, string, error) {
	existing := make(map[string]string)
	resolvedPath := ""
	if fb, ok := drv.(folderBrowser); ok {
		br, berr := fb.BrowseFolder(ctx, parentCID)
		if berr != nil {
			return nil, "", berr
		}
		resolvedPath = br.Path
		for _, d := range br.Dirs {
			if d.Name != "" && d.CID != "" {
				existing[strings.ToLower(strings.TrimSpace(d.Name))] = d.CID
			}
		}
		return existing, resolvedPath, nil
	}
	items, lerr := drv.ListFiles(ctx, parentCID)
	if lerr != nil {
		return nil, "", lerr
	}
	for _, it := range items {
		if it.IsDir && it.Name != "" && it.FileID != "" {
			existing[strings.ToLower(strings.TrimSpace(it.Name))] = it.FileID
		}
	}
	return existing, resolvedPath, nil
}

func (s *Server) init115DirsWithDriver(ctx context.Context, acctID int64, drv p115.Driver, req init115DirsRequest) (*init115DirsResponse, error) {
	parentCID := strings.TrimSpace(req.ParentCID)
	if parentCID == "" {
		parentCID = "0"
	}
	parentPath := strings.TrimSpace(req.ParentPath)
	resultDirs := make(map[string]init115DirItem)
	createdCount := 0
	reusedCount := 0

	mediaCID := strings.TrimSpace(req.MediaCID)
	mediaPath := strings.TrimSpace(req.MediaPath)

	if req.OnlySubCategories {
		if mediaCID == "" && s.store != nil {
			if fc, err := s.store.GetFullSyncConfig(); err == nil && fc != nil {
				mediaCID = strings.TrimSpace(fc.RemoteCID)
				if mediaPath == "" {
					mediaPath = strings.TrimSpace(fc.RemotePath)
				}
			}
		}
		if mediaCID == "" || mediaCID == "0" {
			return nil, fmt.Errorf("请先配置 115 媒体库目录（或切换为「全部一键生成」）")
		}
	} else {
		mediaName := strings.TrimSpace(req.MediaName)
		if mediaName == "" {
			mediaName = "影视库"
		}
		sourceName := strings.TrimSpace(req.SourceName)
		if sourceName == "" {
			sourceName = "待整理"
		}
		existedName := strings.TrimSpace(req.ExistedName)
		if existedName == "" {
			existedName = "已存在"
		}
		redundantName := strings.TrimSpace(req.RedundantName)
		if redundantName == "" {
			redundantName = "冗余数据"
		}

		specs := []struct {
			role  string
			label string
			name  string
		}{
			{"media", "115 媒体库", mediaName},
			{"source", "待整理目录", sourceName},
			{"existed", "已存在目录", existedName},
			{"redundant", "冗余目录", redundantName},
		}

		seenNames := make(map[string]string, len(specs))
		for _, sp := range specs {
			if strings.ContainsAny(sp.name, `/\:*?"<>|`) {
				return nil, fmt.Errorf("%s名称「%s」包含非法字符", sp.label, sp.name)
			}
			low := strings.ToLower(sp.name)
			if prev, dup := seenNames[low]; dup {
				return nil, fmt.Errorf("%s与%s不能使用相同文件夹名称「%s」", prev, sp.label, sp.name)
			}
			seenNames[low] = sp.label
		}

		existing, brPath, err := s.list115ChildMap(ctx, drv, parentCID)
		if err != nil {
			return nil, fmt.Errorf("读取 115 目录失败: %w", err)
		}
		if parentPath == "" && brPath != "" {
			parentPath = brPath
		}
		if parentPath == "" {
			if parentCID == "0" {
				parentPath = "/"
			} else if p, err := drv.GetDirPath(ctx, parentCID); err == nil && p != "" {
				parentPath = p
			} else {
				parentPath = "/"
			}
		}

		for _, sp := range specs {
			low := strings.ToLower(sp.name)
			if cid, ok := existing[low]; ok && cid != "" {
				resultDirs[sp.role] = init115DirItem{
					Role:   sp.role,
					Label:  sp.label,
					Name:   sp.name,
					CID:    cid,
					Path:   join115Path(parentPath, sp.name),
					Status: "existed",
				}
				reusedCount++
				continue
			}
			cid, merr := drv.Mkdir(ctx, parentCID, sp.name)
			if merr != nil {
				return nil, fmt.Errorf("创建%s「%s」失败: %w", sp.label, sp.name, merr)
			}
			if strings.TrimSpace(cid) == "" {
				if existing2, _, lerr := s.list115ChildMap(ctx, drv, parentCID); lerr == nil {
					existing = existing2
					cid = existing[low]
				}
			}
			if strings.TrimSpace(cid) == "" {
				return nil, fmt.Errorf("创建%s「%s」后未能获取目录 CID", sp.label, sp.name)
			}
			existing[low] = cid
			resultDirs[sp.role] = init115DirItem{
				Role:   sp.role,
				Label:  sp.label,
				Name:   sp.name,
				CID:    cid,
				Path:   join115Path(parentPath, sp.name),
				Status: "created",
			}
			createdCount++
		}
		mediaCID = resultDirs["media"].CID
		mediaPath = resultDirs["media"].Path
	}

	// Optional Step 2: Create/reuse secondary category sub-libraries inside 115 媒体库 & auto-bind CategoryYAML CIDs.
	hasCustomRules := len(req.CategoryRules) > 0
	shouldInitSubs := req.OnlySubCategories || hasCustomRules || (req.InitSubCategories != nil && *req.InitSubCategories) || len(req.SubCategories) > 0
	var subDirs []init115DirItem
	subCreatedCount := 0
	subReusedCount := 0
	subCIDMap := make(map[string]string)
	var resolvedCustomRules []organizer.CategorySpec

	if shouldInitSubs && mediaCID != "" {
		var cleanSubs []string
		seenSub := make(map[string]bool)

		if hasCustomRules {
			for _, rule := range req.CategoryRules {
				nm := strings.TrimSpace(rule.Name)
				if nm == "" {
					continue
				}
				if strings.ContainsAny(nm, `/\:*?"<>|`) {
					return nil, fmt.Errorf("分类子目录「%s」包含非法字符", nm)
				}
				sec := strings.ToLower(strings.TrimSpace(rule.Section))
				if sec != "movie" && sec != "tv" {
					sec = "extra"
				}
				rule.Section = sec
				rule.Name = nm
				resolvedCustomRules = append(resolvedCustomRules, rule)
				low := strings.ToLower(nm)
				if !seenSub[low] {
					seenSub[low] = true
					cleanSubs = append(cleanSubs, nm)
				}
			}
		} else {
			rawSubs := req.SubCategories
			if len(rawSubs) == 0 {
				rawSubs = defaultMediaSubCategories
			}
			for _, nm := range rawSubs {
				nm = strings.TrimSpace(nm)
				if nm == "" {
					continue
				}
				if strings.ContainsAny(nm, `/\:*?"<>|`) {
					return nil, fmt.Errorf("分类子目录「%s」包含非法字符", nm)
				}
				low := strings.ToLower(nm)
				if seenSub[low] {
					continue
				}
				seenSub[low] = true
				cleanSubs = append(cleanSubs, nm)
			}
		}

		if len(cleanSubs) == 0 && req.OnlySubCategories {
			return nil, fmt.Errorf("请至少勾选或添加一个需要生成的二级分类媒体库")
		}

		if len(cleanSubs) > 0 {
			existingSubs, mPath, err := s.list115ChildMap(ctx, drv, mediaCID)
			if err != nil {
				return nil, fmt.Errorf("读取 115 媒体库子目录失败: %w", err)
			}
			if mediaPath == "" && mPath != "" {
				mediaPath = mPath
			}
			if mediaPath == "" {
				if p, err := drv.GetDirPath(ctx, mediaCID); err == nil && p != "" {
					mediaPath = p
				} else {
					mediaPath = "/影视库"
				}
			}

			cidByLower := make(map[string]string, len(cleanSubs))
			for _, subName := range cleanSubs {
				low := strings.ToLower(subName)
				if cid, ok := existingSubs[low]; ok && cid != "" {
					subDirs = append(subDirs, init115DirItem{
						Role:   "category",
						Label:  subName,
						Name:   subName,
						CID:    cid,
						Path:   join115Path(mediaPath, subName),
						Status: "existed",
					})
					subCIDMap[subName] = cid
					cidByLower[low] = cid
					subReusedCount++
					continue
				}
				cid, merr := drv.Mkdir(ctx, mediaCID, subName)
				if merr != nil {
					return nil, fmt.Errorf("创建分类目录「%s」失败: %w", subName, merr)
				}
				if strings.TrimSpace(cid) == "" {
					if existing2, _, lerr := s.list115ChildMap(ctx, drv, mediaCID); lerr == nil {
						existingSubs = existing2
						cid = existingSubs[low]
					}
				}
				if strings.TrimSpace(cid) == "" {
					return nil, fmt.Errorf("创建分类目录「%s」后未能获取 CID", subName)
				}
				existingSubs[low] = cid
				subDirs = append(subDirs, init115DirItem{
					Role:   "category",
					Label:  subName,
					Name:   subName,
					CID:    cid,
					Path:   join115Path(mediaPath, subName),
					Status: "created",
				})
				subCIDMap[subName] = cid
				cidByLower[low] = cid
				subCreatedCount++
			}
			for i := range resolvedCustomRules {
				low := strings.ToLower(resolvedCustomRules[i].Name)
				if cid := cidByLower[low]; cid != "" {
					resolvedCustomRules[i].CID = cid
				}
			}
		}
	}

	shouldSave := req.SaveConfig == nil || *req.SaveConfig
	saved := false
	categoryBound := false
	if shouldSave && s.store != nil {
		if !req.OnlySubCategories {
			fc, err := s.store.GetFullSyncConfig()
			if err != nil || fc == nil {
				fc = store.DefaultFullSyncConfig()
			}
			fc.AccountID = acctID
			fc.RemoteCID = resultDirs["media"].CID
			fc.RemotePath = resultDirs["media"].Path
			if err := s.store.SaveFullSyncConfig(fc); err != nil {
				return nil, fmt.Errorf("保存全量同步配置失败: %w", err)
			}
		}

		oc, err := s.store.GetOrganizeConfig()
		if err != nil || oc == nil {
			oc = store.DefaultOrganizeConfig()
		}
		oc.AccountID = acctID
		if !req.OnlySubCategories {
			oc.SourceCID = resultDirs["source"].CID
			oc.SourcePath = resultDirs["source"].Path
			oc.ExistCID = resultDirs["existed"].CID
			oc.ExistPath = resultDirs["existed"].Path
			oc.RedundantCID = resultDirs["redundant"].CID
			oc.RedundantPath = resultDirs["redundant"].Path
		}
		if len(resolvedCustomRules) > 0 {
			oc.CategoryYAML = organizer.BuildCategoryYAMLFromSpecs(resolvedCustomRules)
			categoryBound = true
		} else if len(subCIDMap) > 0 {
			oc.CategoryYAML = organizer.BuildCategoryYAMLWithCIDs(subCIDMap)
			categoryBound = true
		}
		if err := s.store.SaveOrganizeConfig(oc); err != nil {
			return nil, fmt.Errorf("保存自动整理配置失败: %w", err)
		}
		saved = true
	}

	if s.log != nil {
		s.log.Info("sync", "一键初始化 115 目录完成 (顶层新建=%d 复用=%d, 分类子库新建=%d 复用=%d, 已绑定分类=%v, 媒体库=%s)",
			createdCount, reusedCount, subCreatedCount, subReusedCount, categoryBound, mediaPath)
	}

	return &init115DirsResponse{
		AccountID:       acctID,
		ParentCID:       parentCID,
		ParentPath:      parentPath,
		MediaCID:        mediaCID,
		MediaPath:       mediaPath,
		Saved:           saved,
		CreatedCount:    createdCount,
		ReusedCount:     reusedCount,
		SubCreatedCount: subCreatedCount,
		SubReusedCount:  subReusedCount,
		CategoryBound:   categoryBound,
		Dirs:            resultDirs,
		SubDirs:         subDirs,
	}, nil
}

// --- Incremental Sync ---

func (s *Server) handleGetIncrementalConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetIncrementalSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveIncrementalConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.IncrementalSyncConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if _, err := syncengine.ParseCron(cfg.CronExpr); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if cfg.Enabled {
		if fc, err := s.store.GetFullSyncConfig(); err != nil || fc == nil || strings.TrimSpace(fc.LocalDir) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先在「01 全量同步」选择并保存本地媒体库文件夹，再启用定时增量同步"})
			return
		}
	}
	if err := s.store.SaveIncrementalSyncConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("sync", "保存增量同步配置 (cron=%s enabled=%v)", cfg.CronExpr, cfg.Enabled)
	saved, _ := s.store.GetIncrementalSyncConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleResetIncrementalConfig(w http.ResponseWriter, r *http.Request) {
	def := store.DefaultIncrementalSyncConfig()
	if err := s.store.SaveIncrementalSyncConfig(def); err != nil {
		writeErr(w, err)
		return
	}
	saved, _ := s.store.GetIncrementalSyncConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleRunIncrementalSync(w http.ResponseWriter, r *http.Request) {
	res, err := s.syncEng.RunConfiguredIncrementalSync(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCronPreview(w http.ResponseWriter, r *http.Request) {
	expr := r.URL.Query().Get("expr")
	sched, err := syncengine.ParseCron(expr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	next := sched.NextRuns(time.Now(), 5)
	formatted := make([]string, 0, len(next))
	for _, t := range next {
		formatted = append(formatted, t.Format("2006-01-02 15:04:05"))
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "next_runs": formatted})
}

// --- 115 Share Sync ---

func (s *Server) handleGetShareConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetShareSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveShareConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.ShareSyncConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(cfg.ShareCode) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "分享码不能为空"})
		return
	}
	if strings.TrimSpace(cfg.LocalDir) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "本地strm目录不能为空"})
		return
	}
	if err := s.store.SaveShareSyncConfig(&cfg); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("sync", "保存 115 分享同步配置 (share=%s cid=%s dir=%s)", cfg.ShareCode, cfg.ShareCID, cfg.LocalDir)
	saved, _ := s.store.GetShareSyncConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleResetShareConfig(w http.ResponseWriter, r *http.Request) {
	def := store.DefaultShareSyncConfig()
	if err := s.store.SaveShareSyncConfig(def); err != nil {
		writeErr(w, err)
		return
	}
	saved, _ := s.store.GetShareSyncConfig()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleParseShareLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	code, pwd := syncengine.ParseShareLink(req.Text)
	if code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未能从文本中识别出 115 分享码"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"share_code": code, "receive_code": pwd})
}

func (s *Server) handleRunShareSync(w http.ResponseWriter, r *http.Request) {
	res, err := s.syncEng.RunConfiguredShareSync(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Sync Records ---

func (s *Server) handleQuerySyncRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	days, _ := strconv.Atoi(q.Get("days"))
	res, err := s.store.QuerySyncRecords(model.SyncRecordQuery{
		Type:     q.Get("type"),
		Ext:      q.Get("ext"),
		FileID:   q.Get("fid"),
		ParentID: q.Get("pid"),
		Name:     q.Get("name"),
		Source:   q.Get("source"),
		Days:     days,
		Sort:     q.Get("sort"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteSyncRecords(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs         []int64 `json:"ids"`
		RemoveLocal bool    `json:"remove_local"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	strms, err := s.store.BatchDeleteFileIndex(req.IDs)
	if err != nil {
		writeErr(w, err)
		return
	}
	removedFiles := 0
	if req.RemoveLocal {
		for _, p := range strms {
			if os.Remove(p) == nil {
				removedFiles++
			}
		}
	}
	s.log.Info("sync", "批量删除同步记录 %d 条 (同步删除本地STRM %d 个)", len(req.IDs), removedFiles)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": len(req.IDs), "removed_files": removedFiles})
}

func (s *Server) handleClearSyncRecords(w http.ResponseWriter, r *http.Request) {
	if err := s.store.ClearFileIndex(); err != nil {
		writeErr(w, err)
		return
	}
	s.log.Info("sync", "已清空全部同步记录")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}
