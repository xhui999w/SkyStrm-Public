package syncengine

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

const (
	FullSyncTaskID  int64 = 1
	ShareSyncTaskID int64 = 2
)

type DriverGetter interface {
	Get(accountID int64) (p115.Driver, error)
}

type SyncResult struct {
	Mode              string `json:"mode"`
	ScannedDirs       int    `json:"scanned_dirs"`
	ScannedFiles      int    `json:"scanned_files"`
	STRMCreated       int    `json:"strm_created"`
	STRMUpdated       int    `json:"strm_updated"`
	ImagesSaved       int    `json:"images_saved"`
	MetaSaved         int    `json:"meta_saved"`
	SkippedTooSmall   int    `json:"skipped_too_small"`
	OrphansClean      int    `json:"orphans_cleaned"`
	EventsApplied     int    `json:"events_applied"`
	OrganizedApplied  int    `json:"organized_applied"`
	OrganizedDeferred int    `json:"organized_deferred"`
	DurationMs        int64  `json:"duration_ms"`
	mediaUpdates      map[string]string
}

type Engine struct {
	store   *store.Store
	drivers DriverGetter
	log     *logger.Hub
	baseURL string

	mu          sync.Mutex
	running     map[string]bool
	lastCronMin string
	stopCh      chan struct{}
}

func NewEngine(st *store.Store, drivers DriverGetter, log *logger.Hub, baseURL string) *Engine {
	return &Engine{
		store:   st,
		drivers: drivers,
		log:     log,
		baseURL: strings.TrimRight(baseURL, "/"),
		running: make(map[string]bool),
		stopCh:  make(chan struct{}),
	}
}

func (e *Engine) StartScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-e.stopCh:
				return
			case now := <-ticker.C:
				e.checkIncrementalCron(ctx, now)
			}
		}
	}()
}

func (e *Engine) Stop() {
	select {
	case <-e.stopCh:
	default:
		close(e.stopCh)
	}
}

func (e *Engine) checkIncrementalCron(ctx context.Context, now time.Time) {
	cfg, err := e.store.GetIncrementalSyncConfig()
	if err != nil || !cfg.Enabled || strings.TrimSpace(cfg.CronExpr) == "" {
		return
	}
	fullCfg, ferr := e.store.GetFullSyncConfig()
	if ferr != nil || fullCfg == nil || strings.TrimSpace(fullCfg.LocalDir) == "" {
		return
	}
	sched, err := ParseCron(cfg.CronExpr)
	if err != nil || !sched.Match(now) {
		return
	}
	minKey := now.Format("2006-01-02 15:04")
	e.mu.Lock()
	if e.lastCronMin == minKey {
		e.mu.Unlock()
		return
	}
	e.lastCronMin = minKey
	e.mu.Unlock()

	go func() {
		_, _ = e.RunConfiguredIncrementalSync(ctx)
	}()
}

func (e *Engine) lockKey(key string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running[key] || (key == "full" && e.running["incremental"]) || (key == "incremental" && e.running["full"]) {
		return false
	}
	e.running[key] = true
	return true
}

func (e *Engine) unlockKey(key string) {
	e.mu.Lock()
	delete(e.running, key)
	e.mu.Unlock()
}

func (e *Engine) IsFullSyncRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running["full"]
}

type downloadJob struct {
	localPath string
	thumbURL  string
	pickcode  string
	isImage   bool
	strategy  string
}

// StartConfiguredFullSync reserves the sync slot before reporting HTTP 202.
func (e *Engine) StartConfiguredFullSync(ctx context.Context) error {
	if !e.lockKey("full") {
		return fmt.Errorf("已有全量或增量同步正在运行，请稍后重试")
	}
	if err := e.store.UpdateFullSyncState("running", "全量同步已在后台启动..."); err != nil {
		e.unlockKey("full")
		return err
	}
	go e.runLockedFullSync(ctx)
	return nil
}

// RunConfiguredFullSync executes the dedicated "全量同步" workflow.
func (e *Engine) RunConfiguredFullSync(ctx context.Context) (result *SyncResult, runErr error) {
	if !e.lockKey("full") {
		return nil, fmt.Errorf("已有全量或增量同步正在运行，请稍后重试")
	}
	return e.runLockedFullSync(ctx)
}

func (e *Engine) runLockedFullSync(ctx context.Context) (result *SyncResult, runErr error) {
	defer e.unlockKey("full")
	defer func() {
		if runErr != nil {
			_ = e.store.UpdateFullSyncState("failed", runErr.Error())
		}
		e.recordSYSyncRun("full", result, runErr)
	}()

	start := time.Now()
	cfg, err := e.store.GetFullSyncConfig()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.LocalDir) == "" {
		err := fmt.Errorf("请先在「01 全量同步」点击「选择文件夹」选定本地媒体库目录后再执行同步")
		_ = e.store.UpdateFullSyncState("failed", err.Error())
		return nil, err
	}
	if strings.TrimSpace(cfg.RemoteCID) == "" {
		err := fmt.Errorf("请先在「01 全量同步」选择 115 媒体库目录后再执行同步")
		_ = e.store.UpdateFullSyncState("failed", err.Error())
		return nil, err
	}
	drv, err := e.drivers.Get(cfg.AccountID)
	if err != nil {
		_ = e.store.UpdateFullSyncState("failed", err.Error())
		return nil, err
	}

	if err := os.MkdirAll(cfg.LocalDir, 0o755); err != nil {
		_ = e.store.UpdateFullSyncState("failed", err.Error())
		return nil, err
	}

	if err := e.store.ActivateSyncLibrary(FullSyncTaskID, cfg); err != nil {
		return nil, err
	}
	e.log.Info("sync", "开始全量同步 (模式=%s, CID=%s -> %s, 图片策略=%s, 线程=%d)",
		cfg.SyncMode, cfg.RemoteCID, cfg.LocalDir, cfg.ImageStrategy, cfg.ImageThreads)
	_ = e.store.UpdateFullSyncState("running", "全量同步进行中...")

	if cfg.SyncMode == "fast" {
		if fastDrv, ok := drv.(p115.FastSyncDriver); ok {
			return e.runFastFullSync(ctx, cfg, fastDrv, start)
		}
	}

	videoSet := sliceToExtSet(cfg.VideoExts)
	imageSet := sliceToExtSet(cfg.ImageExts)
	metaSet := sliceToExtSet(cfg.MetaExts)
	minBytes := int64(cfg.MinVideoMB) * 1024 * 1024

	res := &SyncResult{Mode: "full:" + cfg.SyncMode}
	seenFileIDs := make(map[string]struct{})
	seenSTRMPaths := make(map[string]struct{})
	var dlJobs []downloadJob

	rootName := path.Base(strings.TrimRight(cfg.RemotePath, "/"))
	if rootName == "" || rootName == "." || rootName == "/" {
		rootName = "根目录"
	}

	type dirNode struct {
		cid     string
		name    string
		relPath string
	}

	coreCfg, err := e.store.GetCoreConfig()
	if err != nil {
		return nil, err
	}
	var writeErr error
	var once sync.Once
	checkWrite := func(err error) {
		if err != nil {
			once.Do(func() { writeErr = err })
		}
	}
	// Collect all items via sequential BFS (normal) or bounded concurrent BFS (fast)
	var mu sync.Mutex
	processItems := func(cur dirNode, items []p115.FileItem) []dirNode {
		var nextDirs []dirNode
		for _, it := range items {
			rel := path.Join(cur.relPath, it.Name)
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(it.Name)), ".")

			mu.Lock()
			seenFileIDs[it.FileID] = struct{}{}
			mu.Unlock()

			if it.IsDir {
				checkWrite(e.store.UpsertFileIndex(&model.FileIndex{
					TaskID:       FullSyncTaskID,
					AccountID:    cfg.AccountID,
					FileID:       it.FileID,
					ParentID:     cur.cid,
					ParentName:   cur.name,
					PickCode:     it.PickCode,
					Name:         it.Name,
					Ext:          "",
					FileCategory: "dir",
					RelPath:      rel,
					SourceType:   "full",
					IsDir:        true,
					ModTime:      it.ModTime,
				}))
				nextDirs = append(nextDirs, dirNode{cid: it.FileID, name: it.Name, relPath: rel})
				continue
			}

			mu.Lock()
			res.ScannedFiles++
			mu.Unlock()

			cat := classifyFile(ext, videoSet, imageSet, metaSet)
			localSTRM := ""

			switch cat {
			case "video", "audio":
				if minBytes > 0 && it.Size > 0 && it.Size < minBytes {
					mu.Lock()
					res.SkippedTooSmall++
					mu.Unlock()
				} else {
					strmPath, created, updated, err := e.writeSTRMConfigWithCore(coreCfg, cfg.LocalDir, cfg.STRMMode, cfg.STRMBaseURL, cfg.RemotePath, cfg.AccountID, rel, it.PickCode, it.Name)
					if err != nil {
						checkWrite(err)
						e.log.Warn("sync", "写入 STRM 失败 (%s): %v", rel, err)
						continue
					} else {
						localSTRM = strmPath
						mu.Lock()
						seenSTRMPaths[filepath.Clean(strmPath)] = struct{}{}
						res.recordSTRMWrite(strmPath, created, updated)
						mu.Unlock()
					}
				}
			case "image":
				localPath := filepath.Join(cfg.LocalDir, filepath.FromSlash(rel))
				mu.Lock()
				dlJobs = append(dlJobs, downloadJob{
					localPath: localPath,
					thumbURL:  it.ThumbURL,
					pickcode:  it.PickCode,
					isImage:   true,
					strategy:  cfg.ImageStrategy,
				})
				mu.Unlock()
			case "meta":
				localPath := filepath.Join(cfg.LocalDir, filepath.FromSlash(rel))
				mu.Lock()
				dlJobs = append(dlJobs, downloadJob{
					localPath: localPath,
					pickcode:  it.PickCode,
					isImage:   false,
					strategy:  "download_api",
				})
				mu.Unlock()
			}

			checkWrite(e.store.UpsertFileIndex(&model.FileIndex{
				TaskID:       FullSyncTaskID,
				AccountID:    cfg.AccountID,
				FileID:       it.FileID,
				ParentID:     cur.cid,
				ParentName:   cur.name,
				PickCode:     it.PickCode,
				Name:         it.Name,
				Ext:          ext,
				FileCategory: cat,
				RelPath:      rel,
				LocalSTRM:    localSTRM,
				ThumbURL:     it.ThumbURL,
				SourceType:   "full",
				Size:         it.Size,
				SHA1:         it.SHA1,
				IsDir:        false,
				ModTime:      it.ModTime,
			}))
		}
		return nextDirs
	}

	queue := []dirNode{{cid: cfg.RemoteCID, name: rootName, relPath: ""}}
	if cfg.SyncMode == "fast" {
		// Bounded concurrent level-order scan (4 workers)
		for len(queue) > 0 {
			level := queue
			queue = nil
			var wg sync.WaitGroup
			sem := make(chan struct{}, 4)
			var firstErr error
			var errOnce sync.Once
			for _, node := range level {
				res.ScannedDirs++
				wg.Add(1)
				sem <- struct{}{}
				go func(n dirNode) {
					defer wg.Done()
					defer func() { <-sem }()
					items, err := drv.ListFiles(ctx, n.cid)
					if err != nil {
						errOnce.Do(func() { firstErr = err })
						return
					}
					next := processItems(n, items)
					mu.Lock()
					queue = append(queue, next...)
					mu.Unlock()
				}(node)
			}
			wg.Wait()
			if firstErr != nil {
				_ = e.store.UpdateFullSyncState("failed", firstErr.Error())
				e.log.Error("sync", "快速全量同步失败: %v", firstErr)
				return nil, firstErr
			}
		}
	} else {
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			res.ScannedDirs++
			items, err := drv.ListFiles(ctx, cur.cid)
			if err != nil {
				_ = e.store.UpdateFullSyncState("failed", err.Error())
				e.log.Error("sync", "全量同步遍历 CID=%s 失败: %v", cur.cid, err)
				return nil, err
			}
			queue = append(queue, processItems(cur, items)...)
		}
	}

	if writeErr != nil {
		return nil, writeErr
	}
	// Execute image & metadata downloads with worker pool
	imgSaved, metaSaved := e.runDownloadPool(ctx, drv, dlJobs, cfg.ImageThreads)
	res.ImagesSaved = imgSaved
	res.MetaSaved = metaSaved

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.DeleteOrphans {
		existing, err := e.store.ListFileIndexByTask(FullSyncTaskID)
		if err != nil {
			return nil, err
		}
		if err := e.cleanOrphans(ctx, cfg, existing, seenFileIDs, seenSTRMPaths, res); err != nil {
			return nil, err
		}
	}
	res.DurationMs = time.Since(start).Milliseconds()
	summary := fmt.Sprintf("全量完成(%s): 目录 %d, 文件 %d, 新增STRM %d, 更新 %d, 图片 %d, 元数据 %d, 过滤小视频 %d, 清理 %d (%dms)",
		cfg.SyncMode, res.ScannedDirs, res.ScannedFiles, res.STRMCreated, res.STRMUpdated, res.ImagesSaved, res.MetaSaved, res.SkippedTooSmall, res.OrphansClean, res.DurationMs)
	if err := e.finishFullSync(start, summary); err != nil {
		return nil, err
	}
	e.log.Info("sync", "%s", summary)

	if cfg.EmbyRefreshEnabled {
		e.notifyMediaServerRefresh(ctx, res.mediaUpdates)
	}
	return res, nil
}

// RunConfiguredIncrementalSync executes the dedicated "增量同步" workflow using 115 life events.
func (e *Engine) RunConfiguredIncrementalSync(ctx context.Context) (result *SyncResult, runErr error) {
	if !e.lockKey("incremental") {
		return nil, fmt.Errorf("已有全量或增量同步正在运行，请稍后重试")
	}
	defer e.unlockKey("incremental")
	defer func() { e.recordSYSyncRun("incremental", result, runErr) }()

	start := time.Now()
	defer func() {
		if runErr != nil {
			_ = e.store.UpdateIncrementalSyncState("failed", runErr.Error(), 0)
		}
	}()
	fullCfg, err := e.store.GetFullSyncConfig()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(fullCfg.LocalDir) == "" {
		err := fmt.Errorf("请先在「01 全量同步」点击「选择文件夹」选定本地媒体库目录后再执行增量同步")
		_ = e.store.UpdateIncrementalSyncState("failed", err.Error(), 0)
		return nil, err
	}
	if strings.TrimSpace(fullCfg.RemoteCID) == "" {
		err := fmt.Errorf("请先在「01 全量同步」中配置 115 媒体库目录")
		_ = e.store.UpdateIncrementalSyncState("failed", err.Error(), 0)
		return nil, err
	}
	if err := e.store.ActivateSyncLibrary(FullSyncTaskID, fullCfg); err != nil {
		return nil, err
	}
	incCfg, err := e.store.GetIncrementalSyncConfig()
	if err != nil {
		return nil, err
	}
	acctID := incCfg.AccountID
	if acctID == 0 {
		acctID = fullCfg.AccountID
	}
	if acctID != fullCfg.AccountID {
		return nil, fmt.Errorf("全量和增量账号不同，请重新保存同步配置")
	}
	drv, err := e.drivers.Get(acctID)
	if err != nil {
		_ = e.store.UpdateIncrementalSyncState("failed", err.Error(), 0)
		return nil, err
	}

	since := incCfg.LastEventCursor
	if since == 0 {
		since = time.Now().Add(-10 * time.Minute).Unix()
	}

	events, nextCursor, lifeErr := drv.ListLifeEvents(ctx, since)
	if lifeErr != nil {
		events = nil
		e.log.Error("sync", "增量同步拉取生活事件失败: %v", lifeErr)
	}

	existing, err := e.store.ListFileIndexByTask(FullSyncTaskID)
	if err != nil {
		return nil, err
	}
	remoteBase := strings.TrimRight(strings.TrimSpace(fullCfg.RemotePath), "/")
	rootName := path.Base(remoteBase)
	if rootName == "" || rootName == "." || rootName == "/" {
		rootName = "根目录"
	}
	dirRelByID := map[string]string{fullCfg.RemoteCID: ""}
	dirNameByID := map[string]string{fullCfg.RemoteCID: rootName}
	outsideDirs := make(map[string]bool)
	dirLookupBudget := 20
	resolveParent := func(parentID string) (string, string, bool) {
		if parentID == "" {
			return "", "", false
		}
		if rel, ok := dirRelByID[parentID]; ok {
			return rel, dirNameByID[parentID], true
		}
		if outsideDirs[parentID] || remoteBase == "" || remoteBase == "/" || dirLookupBudget <= 0 {
			return "", "", false
		}
		dirLookupBudget--
		p, perr := drv.GetDirPath(ctx, parentID)
		if perr != nil {
			outsideDirs[parentID] = true
			return "", "", false
		}
		cleanP := strings.TrimRight(strings.TrimSpace(p), "/")
		if cleanP == remoteBase {
			dirRelByID[parentID] = ""
			dirNameByID[parentID] = rootName
			return "", rootName, true
		}
		if strings.HasPrefix(cleanP, remoteBase+"/") {
			rel := strings.TrimPrefix(cleanP, remoteBase+"/")
			name := path.Base(cleanP)
			dirRelByID[parentID] = rel
			dirNameByID[parentID] = name
			return rel, name, true
		}
		outsideDirs[parentID] = true
		return "", "", false
	}

	fileByID := make(map[string]model.FileIndex, len(existing))
	for _, ex := range existing {
		if ex.AccountID != acctID {
			continue
		}
		if ex.LocalSTRM != "" {
			if _, ok := managedPath(fullCfg, ex); !ok {
				continue
			}
		}
		fileByID[ex.FileID] = ex
		if ex.IsDir {
			dirRelByID[ex.FileID] = ex.RelPath
			dirNameByID[ex.FileID] = ex.Name
		}
	}

	videoSet := sliceToExtSet(fullCfg.VideoExts)
	imageSet := sliceToExtSet(fullCfg.ImageExts)
	metaSet := sliceToExtSet(fullCfg.MetaExts)
	minBytes := int64(fullCfg.MinVideoMB) * 1024 * 1024

	res := &SyncResult{Mode: "incremental"}
	var dlJobs []downloadJob
	jobs, jobErr := e.store.OrganizeSTRMJobs(ctx, acctID, fullCfg.RemoteCID)
	if jobErr != nil {
		e.log.Warn("sync", "读取整理增量记录失败: %v", jobErr)
	}
	queuedFiles := make(map[string]string, len(jobs))
	for _, job := range jobs {
		queuedFiles[job.FileID] = job.ParentID
	}

	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		switch ev.Type {
		case p115.EventAdd, p115.EventMove, p115.EventRename:
			if !ev.IsDir && ev.ParentID != "" && queuedFiles[ev.FileID] == ev.ParentID {
				continue
			}
			parentRel, parentName, ok := resolveParent(ev.ParentID)
			if !ok {
				continue
			}
			rel := path.Join(parentRel, ev.FileName)
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(ev.FileName)), ".")

			if ev.IsDir {
				dirRelByID[ev.FileID] = rel
				dirNameByID[ev.FileID] = ev.FileName
				entry := &model.FileIndex{
					TaskID:       FullSyncTaskID,
					AccountID:    acctID,
					FileID:       ev.FileID,
					ParentID:     ev.ParentID,
					ParentName:   parentName,
					PickCode:     ev.PickCode,
					Name:         ev.FileName,
					FileCategory: "dir",
					RelPath:      rel,
					SourceType:   "incremental",
					IsDir:        true,
					ModTime:      ev.UpdateTime,
				}
				if err := e.store.UpsertFileIndex(entry); err != nil {
					return res, err
				}
				fileByID[ev.FileID] = *entry
				res.EventsApplied++
				continue
			}

			old, existed := fileByID[ev.FileID]
			cat := classifyFile(ext, videoSet, imageSet, metaSet)
			localSTRM := ""
			switch cat {
			case "video", "audio":
				if minBytes > 0 && ev.Size > 0 && ev.Size < minBytes {
					res.SkippedTooSmall++
				} else {
					strmPath, created, updated, err := e.writeSTRMConfig(fullCfg.LocalDir, fullCfg.STRMMode, fullCfg.STRMBaseURL, fullCfg.RemotePath, acctID, rel, ev.PickCode, ev.FileName)
					if err != nil {
						return res, fmt.Errorf("写入 STRM 失败 (%s): %w", rel, err)
					}
					localSTRM = strmPath
					res.recordSTRMWrite(strmPath, created, updated)
				}
			case "image":
				dlJobs = append(dlJobs, downloadJob{
					localPath: filepath.Join(fullCfg.LocalDir, filepath.FromSlash(rel)),
					thumbURL:  ev.ThumbURL,
					pickcode:  ev.PickCode,
					isImage:   true,
					strategy:  fullCfg.ImageStrategy,
				})
			case "meta":
				dlJobs = append(dlJobs, downloadJob{
					localPath: filepath.Join(fullCfg.LocalDir, filepath.FromSlash(rel)),
					pickcode:  ev.PickCode,
					isImage:   false,
					strategy:  "download_api",
				})
			}

			entry := &model.FileIndex{
				TaskID:       FullSyncTaskID,
				AccountID:    acctID,
				FileID:       ev.FileID,
				ParentID:     ev.ParentID,
				ParentName:   parentName,
				PickCode:     ev.PickCode,
				Name:         ev.FileName,
				Ext:          ext,
				FileCategory: cat,
				RelPath:      rel,
				LocalSTRM:    localSTRM,
				ThumbURL:     ev.ThumbURL,
				SourceType:   "incremental",
				Size:         ev.Size,
				SHA1:         ev.SHA1,
				IsDir:        false,
				ModTime:      ev.UpdateTime,
			}
			if err := e.store.UpsertFileIndex(entry); err != nil {
				return res, err
			}
			fileByID[ev.FileID] = *entry
			if existed && old.LocalSTRM != "" && filepath.Clean(old.LocalSTRM) != filepath.Clean(localSTRM) {
				oldInfo, _ := os.Stat(old.LocalSTRM)
				newInfo, _ := os.Stat(localSTRM)
				if oldInfo == nil || newInfo == nil || !os.SameFile(oldInfo, newInfo) {
					removed, err := removeManagedSTRM(fullCfg, old)
					if err != nil {
						if restoreErr := e.store.UpsertFileIndex(&old); restoreErr != nil {
							return res, fmt.Errorf("清理失败: %v，恢复索引失败: %w", err, restoreErr)
						}
						return res, err
					}
					if removed {
						res.recordMediaUpdate(old.LocalSTRM, "Deleted")
					}
				}
			}
			res.EventsApplied++
		case p115.EventDelete:
			if old, existed := fileByID[ev.FileID]; existed {
				removed, err := removeManagedSTRM(fullCfg, old)
				if err != nil {
					return res, err
				}
				if removed {
					res.OrphansClean++
					res.recordMediaUpdate(old.LocalSTRM, "Deleted")
				}
				if err := e.store.DeleteFileIndex(FullSyncTaskID, ev.FileID); err != nil {
					return res, err
				}
				delete(fileByID, ev.FileID)
				delete(dirRelByID, ev.FileID)
				delete(dirNameByID, ev.FileID)
				res.EventsApplied++
			}
		}
	}

	res.ImagesSaved, res.MetaSaved = e.runDownloadPool(ctx, drv, dlJobs, fullCfg.ImageThreads)
	e.applyOrganizedSTRMJobs(ctx, drv, fullCfg, acctID, videoSet, jobs, res)
	res.DurationMs = time.Since(start).Milliseconds()

	summary := fmt.Sprintf("增量完成: 事件 %d, 整理补写 %d, 新增STRM %d, 更新 %d, 图片 %d, 元数据 %d, 清理 %d (%dms)",
		res.EventsApplied, res.OrganizedApplied, res.STRMCreated, res.STRMUpdated, res.ImagesSaved, res.MetaSaved, res.OrphansClean, res.DurationMs)
	if res.OrganizedDeferred > 0 {
		summary += fmt.Sprintf("，整理记录待重试 %d", res.OrganizedDeferred)
	}
	if lifeErr != nil {
		_ = e.store.UpdateIncrementalSyncState("failed", "生活事件拉取失败: "+lifeErr.Error()+"。"+summary, 0)
	} else {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := e.store.UpdateIncrementalSyncState("success", summary, nextCursor); err != nil {
			return res, err
		}
	}
	if res.EventsApplied > 0 || res.OrganizedApplied > 0 || res.OrganizedDeferred > 0 {
		e.log.Info("sync", "%s", summary)
	}
	if fullCfg.EmbyRefreshEnabled {
		e.notifyMediaServerRefresh(ctx, res.mediaUpdates)
	}
	if lifeErr != nil {
		return res, lifeErr
	}
	return res, nil
}

// RunConfiguredShareSync executes the dedicated "115分享同步" workflow.
func (e *Engine) RunConfiguredShareSync(ctx context.Context) (result *SyncResult, runErr error) {
	if !e.lockKey("share") {
		return nil, fmt.Errorf("分享同步正在运行中")
	}
	defer e.unlockKey("share")
	defer func() { e.recordSYSyncRun("share", result, runErr) }()

	start := time.Now()
	cfg, err := e.store.GetShareSyncConfig()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.ShareCode) == "" {
		return nil, fmt.Errorf("请先填写分享码并保存配置")
	}
	drv, err := e.drivers.Get(cfg.AccountID)
	if err != nil {
		_ = e.store.UpdateShareSyncState("failed", err.Error())
		return nil, err
	}
	if err := os.MkdirAll(cfg.LocalDir, 0o755); err != nil {
		_ = e.store.UpdateShareSyncState("failed", err.Error())
		return nil, err
	}

	e.log.Info("sync", "开始 115 分享同步 (share=%s cid=%s -> %s)", cfg.ShareCode, cfg.ShareCID, cfg.LocalDir)
	_ = e.store.UpdateShareSyncState("running", "分享同步进行中...")

	videoSet := sliceToExtSet(cfg.VideoExts)
	imageSet := sliceToExtSet(cfg.ImageExts)
	metaSet := sliceToExtSet(cfg.MetaExts)
	minBytes := int64(cfg.MinVideoMB) * 1024 * 1024
	interval := time.Duration(cfg.APIIntervalSec * float64(time.Second))

	res := &SyncResult{Mode: "share"}
	var dlJobs []downloadJob

	type dirNode struct {
		cid     string
		name    string
		relPath string
	}
	queue := []dirNode{{cid: cfg.ShareCID, name: "分享根目录", relPath: ""}}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		res.ScannedDirs++

		if interval > 0 && res.ScannedDirs > 1 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(interval):
			}
		}

		items, err := drv.ListShareFiles(ctx, cfg.ShareCode, cfg.ReceiveCode, cur.cid)
		if err != nil {
			_ = e.store.UpdateShareSyncState("failed", err.Error())
			e.log.Error("sync", "分享同步遍历 CID=%s 失败: %v", cur.cid, err)
			return nil, err
		}

		for _, it := range items {
			rel := path.Join(cur.relPath, it.Name)
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(it.Name)), ".")
			if it.IsDir {
				_ = e.store.UpsertFileIndex(&model.FileIndex{
					TaskID:       ShareSyncTaskID,
					AccountID:    cfg.AccountID,
					FileID:       it.FileID,
					ParentID:     cur.cid,
					ParentName:   cur.name,
					PickCode:     it.PickCode,
					Name:         it.Name,
					FileCategory: "dir",
					RelPath:      rel,
					SourceType:   "share",
					ShareCode:    cfg.ShareCode,
					ReceiveCode:  cfg.ReceiveCode,
					IsDir:        true,
					ModTime:      it.ModTime,
				})
				queue = append(queue, dirNode{cid: it.FileID, name: it.Name, relPath: rel})
				continue
			}

			res.ScannedFiles++
			cat := classifyFile(ext, videoSet, imageSet, metaSet)
			localSTRM := ""

			switch cat {
			case "video", "audio":
				if minBytes > 0 && it.Size > 0 && it.Size < minBytes {
					res.SkippedTooSmall++
				} else {
					base := strings.TrimRight(cfg.STRMBaseURL, "/")
					if base == "" {
						base = e.baseURL
					}
					content := fmt.Sprintf("%s/d/115/share/%d/%s/%s/%s/%s",
						base, cfg.AccountID, url.PathEscape(cfg.ShareCode), url.PathEscape(cfg.ReceiveCode), url.PathEscape(it.FileID), url.PathEscape(it.Name))
					strmPath, created, updated, err := writeRawSTRM(cfg.LocalDir, rel, content)
					if err == nil {
						localSTRM = strmPath
						res.recordSTRMWrite(strmPath, created, updated)
					}
				}
			case "image":
				if it.ThumbURL != "" {
					dlJobs = append(dlJobs, downloadJob{
						localPath: filepath.Join(cfg.LocalDir, filepath.FromSlash(rel)),
						thumbURL:  it.ThumbURL,
						isImage:   true,
						strategy:  "cdn",
					})
				}
			}

			_ = e.store.UpsertFileIndex(&model.FileIndex{
				TaskID:       ShareSyncTaskID,
				AccountID:    cfg.AccountID,
				FileID:       it.FileID,
				ParentID:     cur.cid,
				ParentName:   cur.name,
				PickCode:     it.PickCode,
				Name:         it.Name,
				Ext:          ext,
				FileCategory: cat,
				RelPath:      rel,
				LocalSTRM:    localSTRM,
				ThumbURL:     it.ThumbURL,
				SourceType:   "share",
				ShareCode:    cfg.ShareCode,
				ReceiveCode:  cfg.ReceiveCode,
				Size:         it.Size,
				SHA1:         it.SHA1,
				IsDir:        false,
				ModTime:      it.ModTime,
			})
		}
	}

	res.ImagesSaved, res.MetaSaved = e.runDownloadPool(ctx, drv, dlJobs, cfg.ImageThreads)
	res.DurationMs = time.Since(start).Milliseconds()

	summary := fmt.Sprintf("分享同步完成: 目录 %d, 文件 %d, 新增STRM %d, 更新 %d, 图片 %d, 过滤小视频 %d (%dms)",
		res.ScannedDirs, res.ScannedFiles, res.STRMCreated, res.STRMUpdated, res.ImagesSaved, res.SkippedTooSmall, res.DurationMs)
	_ = e.store.UpdateShareSyncState("success", summary)
	e.log.Info("sync", "%s", summary)
	e.notifyMediaServerRefresh(ctx, res.mediaUpdates)
	return res, nil
}

var (
	reShareCode = regexp.MustCompile(`(?i)(?:115(?:cdn)?\.com|anxia\.com)/s/([a-z0-9]+)`)
	reSharePwd  = regexp.MustCompile(`(?i)(?:password=|访问码[:：\s]*|提取码[:：\s]*|密码[:：\s]*)([a-z0-9]{4})`)
)

// ParseShareLink extracts share_code and receive_code from a pasted 115 share URL or text snippet.
func ParseShareLink(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	code, pwd := "", ""
	if m := reShareCode.FindStringSubmatch(raw); len(m) >= 2 {
		code = m[1]
	}
	if m := reSharePwd.FindStringSubmatch(raw); len(m) >= 2 {
		pwd = m[1]
	}
	return code, pwd
}

func (e *Engine) runDownloadPool(ctx context.Context, drv p115.Driver, jobs []downloadJob, threads int) (int, int) {
	if len(jobs) == 0 {
		return 0, 0
	}
	if threads <= 0 {
		threads = 10
	}
	var imgCount, metaCount int64
	ch := make(chan downloadJob, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)

	workers := threads
	if workers > len(jobs) {
		workers = len(jobs)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				if _, err := os.Stat(j.localPath); err == nil {
					continue // already exists locally
				}
				var data []byte
				var err error
				if j.isImage && j.strategy == "cdn" && j.thumbURL != "" {
					data, err = drv.DownloadBytes(ctx, j.thumbURL, nil)
				} else if j.pickcode != "" {
					info, derr := drv.GetDownloadURL(ctx, j.pickcode, "")
					if derr == nil && info != nil && info.URL != "" {
						data, err = drv.DownloadBytes(ctx, info.URL, info.Headers)
					} else {
						err = derr
					}
				} else {
					continue
				}
				if err != nil || len(data) == 0 {
					continue
				}
				if os.MkdirAll(filepath.Dir(j.localPath), 0o755) == nil && os.WriteFile(j.localPath, data, 0o644) == nil {
					if j.isImage {
						atomic.AddInt64(&imgCount, 1)
					} else {
						atomic.AddInt64(&metaCount, 1)
					}
				}
			}
		}()
	}
	wg.Wait()
	return int(imgCount), int(metaCount)
}

func (e *Engine) writeSTRMConfig(localDir, strmMode, strmBaseURL, remotePath string, accountID int64, relPath, pickcode, fileName string) (string, bool, bool, error) {
	coreCfg, _ := e.store.GetCoreConfig()
	return e.writeSTRMConfigWithCore(coreCfg, localDir, strmMode, strmBaseURL, remotePath, accountID, relPath, pickcode, fileName)
}

func (e *Engine) writeSTRMConfigWithCore(coreCfg *model.CoreConfig, localDir, strmMode, strmBaseURL, remotePath string, accountID int64, relPath, pickcode, fileName string) (string, bool, bool, error) {
	existMode := "overwrite"
	if coreCfg != nil && coreCfg.STRMExistMode != "" {
		existMode = coreCfg.STRMExistMode
	}

	var content string
	switch strmMode {
	case "relative":
		content = "/" + strings.TrimLeft(relPath, "/")
	case "raw_path":
		content = path.Join(remotePath, relPath)
	default:
		base := strings.TrimRight(strmBaseURL, "/")
		if base == "" && coreCfg != nil && coreCfg.STRMBaseURL != "" {
			base = strings.TrimRight(coreCfg.STRMBaseURL, "/")
		}
		if base == "" {
			base = e.baseURL
		}
		if coreCfg != nil && (coreCfg.STRMFormat == "pick_code" || coreCfg.STRMFormat == "pick_code_name") {
			tmpCfg := *coreCfg
			tmpCfg.STRMBaseURL = base
			content = BuildCoreSTRMURL(&tmpCfg, base, pickcode, fileName)
		} else {
			content = fmt.Sprintf("%s/d/115/%d/%s/%s", base, accountID, url.PathEscape(pickcode), url.PathEscape(fileName))
		}
	}
	return writeRawSTRMWithMode(localDir, relPath, content, existMode)
}

func writeRawSTRM(localDir, relPath, content string) (string, bool, bool, error) {
	return writeRawSTRMWithMode(localDir, relPath, content, "overwrite")
}

func writeRawSTRMWithMode(localDir, relPath, content, existMode string) (string, bool, bool, error) {
	ext := filepath.Ext(relPath)
	root, err := filepath.Abs(localDir)
	if err != nil {
		return "", false, false, err
	}
	if err = validateSTRMPath(root, relPath); err != nil {
		return "", false, false, err
	}
	strmRel := strings.TrimSuffix(relPath, ext) + ".strm"
	fullPath := filepath.Join(localDir, filepath.FromSlash(strmRel))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return "", false, false, err
	}
	existing, err := os.ReadFile(fullPath)
	if err == nil {
		rawExisting := string(existing)
		trimmedExisting := strings.TrimSpace(rawExisting)
		// Always repair legacy .strm files containing illegal raw spaces or trailing newline
		needsRepair := strings.ContainsAny(trimmedExisting, " \t") || rawExisting != trimmedExisting
		if (existMode == "skip" && !needsRepair) || rawExisting == content {
			return fullPath, false, false, nil
		}
		if err := replaceSTRM(fullPath, content); err != nil {
			return "", false, false, err
		}
		return fullPath, false, true, nil
	}
	if !os.IsNotExist(err) {
		return "", false, false, err
	}
	if err := replaceSTRM(fullPath, content); err != nil {
		return "", false, false, err
	}
	return fullPath, true, false, nil
}

// Legacy task-based entrypoints kept for Bot / backward compatibility.
func (e *Engine) RunFullSync(ctx context.Context, taskID int64) (*SyncResult, error) {
	if taskID == FullSyncTaskID {
		return e.RunConfiguredFullSync(ctx)
	}
	return e.RunConfiguredFullSync(ctx)
}

func (e *Engine) RunIncrementalSync(ctx context.Context, taskID int64) (*SyncResult, error) {
	return e.RunConfiguredIncrementalSync(ctx)
}

func sliceToExtSet(exts []string) map[string]bool {
	out := make(map[string]bool, len(exts))
	for _, x := range exts {
		x = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(x)), ".")
		if x != "" {
			out[x] = true
		}
	}
	return out
}

func classifyFile(ext string, videoSet, imageSet, metaSet map[string]bool) string {
	if ext == "mp3" || ext == "flac" || ext == "wav" || ext == "ape" {
		if videoSet[ext] {
			return "audio"
		}
	}
	if videoSet[ext] {
		return "video"
	}
	if imageSet[ext] {
		return "image"
	}
	if metaSet[ext] {
		return "meta"
	}
	return "other"
}
