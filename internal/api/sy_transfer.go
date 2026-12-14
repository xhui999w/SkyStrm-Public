package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

func syIsQuickSaveAdJunk(item p115.FileItem) bool {
	if item.IsDir || organizer.IsVideoFile(item.Name) {
		return false
	}
	ext := strings.ToLower(path.Ext(item.Name))
	switch ext {
	case ".txt", ".url", ".html", ".htm", ".apk", ".exe", ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return true
	}
	return syReSkipExtra.MatchString(item.Name)
}

var (
	syPostTransferMu       sync.Mutex
	syPostTransferDelay    = 1 * time.Second
	syPostOrgTimer         *time.Timer
	syPostOrgRunning       bool
	syPostOrgPending       bool
	syPostSyncTimer        *time.Timer
	syPostSyncRunning      bool
	syPostSyncPending      bool
	syPostOrgTestHook      func(context.Context) (int, error) // optional override in tests
	syPostSyncTestHook     func(context.Context) error        // optional override in tests
)

// scheduleSYPostTransfer triggers debounced background Auto-Organize (+ immediate STRM sync)
// when files are saved into the configured 待整理 directory, or direct STRM incremental sync
// when saved straight into the configured 影视库根目录.
func (s *Server) scheduleSYPostTransfer(targetCID, reason string) string {
	targetCID = strings.TrimSpace(targetCID)
	if s == nil || s.store == nil || targetCID == "" || targetCID == "0" {
		return ""
	}
	if s.appCtx == nil && syPostOrgTestHook == nil && syPostSyncTestHook == nil {
		return ""
	}
	if cfg, err := s.store.GetOrganizeConfig(); err == nil && cfg != nil && strings.TrimSpace(cfg.SourceCID) == targetCID {
		if s.orgSvc != nil || syPostOrgTestHook != nil {
			s.triggerSYAutoOrganize(reason)
			return "organize"
		}
	}
	if fullCfg, err := s.store.GetFullSyncConfig(); err == nil && fullCfg != nil && strings.TrimSpace(fullCfg.RemoteCID) == targetCID {
		if s.syncEng != nil || syPostSyncTestHook != nil {
			s.triggerSYAutoSync(reason)
			return "sync"
		}
	}
	return ""
}

var syOfflineCheckDelays = []time.Duration{15 * time.Second, 60 * time.Second, 180 * time.Second}

func (s *Server) scheduleSYPostOfflineTransfer(targetCID, reason string) string {
	targetCID = strings.TrimSpace(targetCID)
	if targetCID == "" || targetCID == "0" || s.store == nil {
		return ""
	}
	action := ""
	if cfg, err := s.store.GetOrganizeConfig(); err == nil && cfg != nil && strings.TrimSpace(cfg.SourceCID) == targetCID {
		if s.orgSvc != nil || syPostOrgTestHook != nil {
			action = "organize"
		}
	} else if fullCfg, err := s.store.GetFullSyncConfig(); err == nil && fullCfg != nil && strings.TrimSpace(fullCfg.RemoteCID) == targetCID {
		if s.syncEng != nil || syPostSyncTestHook != nil {
			action = "sync"
		}
	}
	if action == "" {
		return ""
	}
	baseCtx := s.postTransferBaseCtx()
	for _, d := range syOfflineCheckDelays {
		delay := d
		time.AfterFunc(delay, func() {
			if baseCtx.Err() != nil {
				return
			}
			if action == "organize" {
				s.triggerSYAutoOrganize(fmt.Sprintf("%s（%ds 延迟整理）", reason, int(delay.Seconds())))
			} else {
				s.triggerSYAutoSync(fmt.Sprintf("%s（%ds 延迟同步）", reason, int(delay.Seconds())))
			}
		})
	}
	return action
}

func (s *Server) startAutoOrganizeScheduler(appCtx context.Context) {
	if appCtx == nil {
		appCtx = context.Background()
	}
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-appCtx.Done():
				return
			case <-ticker.C:
				if s.store == nil || s.orgSvc == nil {
					continue
				}
				cfg, err := s.store.GetOrganizeConfig()
				if err != nil || cfg == nil || cfg.AutoScanIntervalMin <= 0 || strings.TrimSpace(cfg.SourceCID) == "" {
					continue
				}
				if cfg.LastRunAt != nil && time.Since(*cfg.LastRunAt) < time.Duration(cfg.AutoScanIntervalMin)*time.Minute {
					continue
				}
				s.triggerSYAutoOrganize(fmt.Sprintf("定时自动扫描待整理目录（每 %d 分钟）", cfg.AutoScanIntervalMin))
			}
		}
	}()
}

func (s *Server) postTransferBaseCtx() context.Context {
	if s != nil && s.appCtx != nil {
		return s.appCtx
	}
	return context.Background()
}

func (s *Server) triggerSYAutoOrganize(reason string) {
	syPostTransferMu.Lock()
	defer syPostTransferMu.Unlock()
	if syPostOrgRunning {
		syPostOrgPending = true
		return
	}
	if syPostOrgTimer != nil {
		syPostOrgTimer.Stop()
	}
	delay := syPostTransferDelay
	syPostOrgTimer = time.AfterFunc(delay, func() {
		go s.runSYAutoOrganizeLoop(reason)
	})
}

func (s *Server) runSYAutoOrganizeLoop(reason string) {
	syPostTransferMu.Lock()
	if syPostOrgRunning {
		syPostOrgPending = true
		syPostTransferMu.Unlock()
		return
	}
	syPostOrgRunning = true
	syPostOrgPending = false
	syPostTransferMu.Unlock()

	defer func() {
		syPostTransferMu.Lock()
		syPostOrgRunning = false
		syPostTransferMu.Unlock()
	}()

	for {
		baseCtx := s.postTransferBaseCtx()
		if baseCtx.Err() != nil {
			return
		}
		if s.log != nil {
			s.log.Info("skymedia", "%s，已自动启动后台整理任务", reason)
		}
		orgCtx, cancel := context.WithTimeout(baseCtx, 15*time.Minute)
		var organized int
		var err error
		if syPostOrgTestHook != nil {
			organized, err = syPostOrgTestHook(orgCtx)
		} else if s.orgSvc != nil {
			sum, runErr := s.orgSvc.RunConfiguredOrganize(orgCtx)
			err = runErr
			if sum != nil {
				organized = sum.Organized + sum.Washed
				if s.log != nil {
					s.log.Info("skymedia", "转存自动整理完成: 扫描 %d, 入库 %d, 洗版 %d, 已存在 %d, 冗余 %d, 失败 %d",
						sum.Scanned, sum.Organized, sum.Washed, sum.Existed, sum.Redundant, sum.Failed)
				}
				// If 115 API hasn't indexed the newly transferred file yet, retry once after 10s
				if sum.Scanned == 0 && strings.Contains(reason, "转存") && baseCtx.Err() == nil {
					time.Sleep(10 * time.Second)
					if sum2, err2 := s.orgSvc.RunConfiguredOrganize(orgCtx); err2 == nil && sum2 != nil {
						organized = sum2.Organized + sum2.Washed
					}
				}
			}
		}
		cancel()
		if err != nil {
			if s.log != nil {
				s.log.Warn("skymedia", "转存自动整理失败: %v", err)
			}
		} else if organized > 0 && (s.syncEng != nil || syPostSyncTestHook != nil) {
			syncCtx, scancel := context.WithTimeout(baseCtx, 5*time.Minute)
			if syPostSyncTestHook != nil {
				_ = syPostSyncTestHook(syncCtx)
			} else if res, serr := s.syncEng.RunConfiguredIncrementalSync(syncCtx); serr != nil {
				if s.log != nil {
					s.log.Warn("skymedia", "整理后自动补写 STRM 失败: %v", serr)
				}
			} else if res != nil && s.log != nil {
				s.log.Info("skymedia", "整理后自动补写 STRM 完成: 新增STRM %d, 整理补写 %d, 更新 %d",
					res.STRMCreated, res.OrganizedApplied, res.STRMUpdated)
			}
			scancel()
		}

		syPostTransferMu.Lock()
		if !syPostOrgPending {
			syPostTransferMu.Unlock()
			return
		}
		syPostOrgPending = false
		syPostTransferMu.Unlock()
	}
}

func (s *Server) triggerSYAutoSync(reason string) {
	syPostTransferMu.Lock()
	defer syPostTransferMu.Unlock()
	if syPostSyncRunning {
		syPostSyncPending = true
		return
	}
	if syPostSyncTimer != nil {
		syPostSyncTimer.Stop()
	}
	delay := syPostTransferDelay
	syPostSyncTimer = time.AfterFunc(delay, func() {
		go s.runSYAutoSyncLoop(reason)
	})
}

func (s *Server) runSYAutoSyncLoop(reason string) {
	syPostTransferMu.Lock()
	if syPostSyncRunning {
		syPostSyncPending = true
		syPostTransferMu.Unlock()
		return
	}
	syPostSyncRunning = true
	syPostSyncPending = false
	syPostTransferMu.Unlock()

	defer func() {
		syPostTransferMu.Lock()
		syPostSyncRunning = false
		syPostTransferMu.Unlock()
	}()

	for {
		baseCtx := s.postTransferBaseCtx()
		if baseCtx.Err() != nil {
			return
		}
		syncCtx, cancel := context.WithTimeout(baseCtx, 5*time.Minute)
		if syPostSyncTestHook != nil {
			_ = syPostSyncTestHook(syncCtx)
		} else if s.syncEng != nil {
			if res, err := s.syncEng.RunConfiguredIncrementalSync(syncCtx); err != nil {
				if s.log != nil {
					s.log.Warn("skymedia", "%s触发增量同步失败: %v", reason, err)
				}
			} else if res != nil && s.log != nil {
				s.log.Info("skymedia", "%s触发增量同步完成: 新增STRM %d, 更新 %d", reason, res.STRMCreated, res.STRMUpdated)
			}
		}
		cancel()

		syPostTransferMu.Lock()
		if !syPostSyncPending {
			syPostTransferMu.Unlock()
			return
		}
		syPostSyncPending = false
		syPostTransferMu.Unlock()
	}
}

type syTransferInput struct {
	URL            string `json:"url"`
	Password       string `json:"password"`
	SubscriptionID int64  `json:"subscription_id"`
	FileID         string `json:"file_id"`
	FolderID       string `json:"folder_id"`
	TargetCID      string `json:"target_cid"`
	QuickSave      bool   `json:"quick_save"`
}

func syIsOfflineURL(raw string) bool {
	lu := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lu, "ed2k://") || strings.HasPrefix(lu, "magnet:?")
}

func (s *Server) handleSYTransfer(w http.ResponseWriter, r *http.Request) {
	var input syTransferInput
	if err := decodeSY(w, r, &input, 8192); err != nil {
		syProblem(w, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()
	input.URL = strings.TrimSpace(input.URL)
	isOffline := syIsOfflineURL(input.URL)
	if !isOffline && !syValid115ShareURL(input.URL) {
		syProblem(w, http.StatusBadRequest, errors.New("请输入有效的 115 分享链接，或 ed2k / magnet 离线链接"))
		return
	}
	var code, password string
	if !isOffline {
		code, password = syncengine.ParseShareLink(input.URL)
		if input.Password != "" {
			password = normalizeSYSharePassword(input.Password)
			if password == "" {
				syProblem(w, http.StatusBadRequest, errors.New("115 提取码格式无效"))
				return
			}
		}
	}
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	accountID, target := cfg.AccountID, strings.TrimSpace(cfg.SourceCID)
	var subscription store.SYManagedSubscription
	if input.SubscriptionID > 0 {
		subs, err := s.store.ListSYManagedSubscriptions(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		found := false
		for _, sub := range subs {
			if sub.ID == input.SubscriptionID {
				found = true
				subscription = sub
				if sub.Details.TargetCID != "" {
					target = sub.Details.TargetCID
				}
				break
			}
		}
		if !found {
			syProblem(w, http.StatusNotFound, errors.New("订阅不存在"))
			return
		}
	}
	if isOffline && subscription.Details.TargetCID == "" && strings.TrimSpace(input.TargetCID) == "" {
		if syCfg, serr := s.store.GetSYSettings(ctx); serr == nil && strings.TrimSpace(syCfg.OfflineTargetCID) != "" {
			target = strings.TrimSpace(syCfg.OfflineTargetCID)
		}
	}
	if customTarget := strings.TrimSpace(input.TargetCID); customTarget != "" {
		if !syDigits.MatchString(customTarget) {
			syProblem(w, http.StatusBadRequest, errors.New("转存目录 CID 必须为数字"))
			return
		}
		target = customTarget
	}
	if target == "" || target == "0" {
		syProblem(w, http.StatusConflict, errors.New("请先选择 115 转存目录（或在自动整理中配置待整理目录）"))
		return
	}
	if accountID <= 0 {
		accountID = 1
	}
	account, err := s.store.GetAccount(accountID)
	if err != nil || strings.TrimSpace(account.Cookie) == "" {
		syProblem(w, http.StatusConflict, errors.New("请先登录 115 的 Cookie 通道"))
		return
	}
	driver, err := s.drivers.Get(accountID)
	if err != nil {
		syProblem(w, http.StatusConflict, errors.New("请先登录自动整理所用的 115 账号"))
		return
	}
	if isOffline {
		if err := driver.AddOfflineTask(ctx, []string{input.URL}, target); err != nil {
			syProblem(w, http.StatusBadGateway, errors.New("提交 115 离线下载失败: "+err.Error()))
			return
		}
		autoAction := s.scheduleSYPostOfflineTransfer(target, "115 离线下载已提交")
		writeJSON(w, http.StatusOK, map[string]any{"status": "saved", "mode": "offline", "auto_action": autoAction})
		return
	}
	folder := input.FolderID
	if folder == "" {
		folder = "0"
	}
	if !syDigits.MatchString(folder) || (input.FileID != "" && !syDigits.MatchString(input.FileID)) {
		syProblem(w, http.StatusBadRequest, errors.New("分享文件或目录编号无效"))
		return
	}
	items, err := driver.ListShareFiles(ctx, code, password, folder)
	if err != nil {
		syProblem(w, http.StatusBadGateway, errors.New("读取 115 分享失败，请检查提取码和分享状态"))
		return
	}
	if input.FileID == "" && input.QuickSave {
		if len(items) == 0 {
			syProblem(w, http.StatusBadGateway, errors.New("该 115 分享为空"))
			return
		}
		// Skip obvious ad txt/images when real directories or video files are present
		hasMediaOrDir := false
		for _, item := range items {
			if item.IsDir || organizer.IsVideoFile(item.Name) {
				hasMediaOrDir = true
				break
			}
		}
		saved := 0
		for _, item := range items {
			if hasMediaOrDir && syIsQuickSaveAdJunk(item) {
				continue
			}
			ep := 0
			if !item.IsDir && subscription.Details.Season > 0 {
				ep = syEpisodeNumber(item.Name, subscription.Details.Season)
			}
			if _, err := s.trackSYIngest(ctx, driver, subscription, accountID, target, code, password, item, ep); err != nil {
				if errors.Is(err, errSYTransferClaimed) {
					continue
				}
				if saved == 0 {
					syProblem(w, http.StatusBadGateway, err)
					return
				}
			} else {
				saved++
			}
		}
		autoAction := ""
		if saved > 0 {
			autoAction = s.scheduleSYPostTransfer(target, "资源一键转存完成")
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "saved", "count": saved, "auto_action": autoAction})
		return
	}
	if input.FileID == "" {
		writeJSON(w, http.StatusOK, items)
		return
	}
	index := slices.IndexFunc(items, func(item p115.FileItem) bool { return item.FileID == input.FileID })
	if index < 0 {
		syProblem(w, http.StatusBadRequest, errors.New("请选择分享目录中的文件"))
		return
	}
	episode := 0
	if !items[index].IsDir && subscription.Details.Season > 0 {
		episode = syEpisodeNumber(items[index].Name, subscription.Details.Season)
	}
	if _, err := s.trackSYIngest(ctx, driver, subscription, accountID, target, code, password, items[index], episode); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errSYTransferClaimed) {
			status = http.StatusConflict
		}
		syProblem(w, status, err)
		return
	}
	autoAction := s.scheduleSYPostTransfer(target, "资源转存完成")
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved", "auto_action": autoAction})
}

func (s *Server) handleSYTransferFolders(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	accountID := max(int64(1), cfg.AccountID)
	account, err := s.store.GetAccount(accountID)
	if err != nil || strings.TrimSpace(account.Cookie) == "" {
		syProblem(w, http.StatusConflict, errors.New("请先登录自动整理使用的 115 Cookie 账号"))
		return
	}
	cid := r.URL.Query().Get("cid")
	if !syDigits.MatchString(cid) {
		syProblem(w, http.StatusBadRequest, errors.New("目录编号无效"))
		return
	}
	driver, err := s.drivers.Get(accountID)
	if err != nil {
		writeErr(w, err)
		return
	}
	browser, ok := driver.(folderBrowser)
	if !ok {
		syProblem(w, http.StatusServiceUnavailable, errors.New("当前账号不支持目录浏览"))
		return
	}
	folders, err := browser.BrowseFolder(r.Context(), cid)
	if err != nil {
		syProblem(w, http.StatusBadGateway, errors.New("读取 115 目录失败"))
		return
	}
	writeJSON(w, http.StatusOK, folders)
}

type syTransferTarget struct {
	CID            string `json:"cid"`
	Label          string `json:"label"`
	Path           string `json:"path"`
	OfflineDefault bool   `json:"offline_default,omitempty"`
}

func (s *Server) handleSYTransferTargets(w http.ResponseWriter, r *http.Request) {
	var targets []syTransferTarget
	seen := map[string]int{}
	add := func(cid, label, path string, offlineDefault bool) {
		cid = strings.TrimSpace(cid)
		if cid == "" || cid == "0" {
			return
		}
		if idx, exists := seen[cid]; exists {
			if offlineDefault {
				targets[idx].OfflineDefault = true
			}
			return
		}
		seen[cid] = len(targets)
		targets = append(targets, syTransferTarget{CID: cid, Label: label, Path: path, OfflineDefault: offlineDefault})
	}
	if orgCfg, err := s.store.GetOrganizeConfig(); err == nil && orgCfg != nil {
		p := strings.TrimSpace(orgCfg.SourcePath)
		if p == "" {
			p = "自动整理待整理目录"
		}
		add(orgCfg.SourceCID, "待整理（推荐·自动刮削）", p, false)
	}
	if syCfg, err := s.store.GetSYSettings(r.Context()); err == nil && strings.TrimSpace(syCfg.OfflineTargetCID) != "" {
		p := strings.TrimSpace(syCfg.OfflineTargetPath)
		if p == "" {
			p = "CID " + strings.TrimSpace(syCfg.OfflineTargetCID)
		}
		add(syCfg.OfflineTargetCID, "离线下载目录（磁力/种子/ED2K）", p, true)
	}
	if fullCfg, err := s.store.GetFullSyncConfig(); err == nil && fullCfg != nil {
		add(fullCfg.RemoteCID, "影视库根目录", strings.TrimSpace(fullCfg.RemotePath), false)
	}
	if shCfg, err := s.store.GetShareSyncConfig(); err == nil && shCfg != nil {
		add(shCfg.ReceiveSaveCID, "分享接收目录", "", false)
	}
	writeJSON(w, http.StatusOK, targets)
}
