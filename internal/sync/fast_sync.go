package syncengine

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
)

var (
	reSTRMLongPickCode  = regexp.MustCompile(`/d/115/\d+/([A-Za-z0-9_-]+)`)
	reSTRMShortPickCode = regexp.MustCompile(`/d/([A-Za-z0-9_-]+)(?:\.[A-Za-z0-9]+)?(?:[?#]|$)`)
)

func extractPickCodeFromSTRMContent(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if nl := strings.IndexAny(s, "\r\n"); nl >= 0 {
		s = strings.TrimSpace(s[:nl])
	}
	if m := reSTRMLongPickCode.FindStringSubmatch(s); len(m) >= 2 {
		return m[1]
	}
	if m := reSTRMShortPickCode.FindStringSubmatch(s); len(m) >= 2 {
		return m[1]
	}
	return ""
}

// scanLocalSTRMPickCodes walks localDir once and extracts pickcode -> relative directory path
// from existing SkyStrm / SkyStrm .strm files so deep TV season folders resolve with 0 115 API calls.
func scanLocalSTRMPickCodes(localDir string) (map[string]string, int) {
	out := make(map[string]string, 4096)
	count := 0
	if strings.TrimSpace(localDir) == "" {
		return out, 0
	}
	_ = filepath.WalkDir(localDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".strm") {
			return nil
		}
		count++
		f, oerr := os.Open(p)
		if oerr != nil {
			return nil
		}
		buf, rerr := io.ReadAll(io.LimitReader(f, 2048))
		_ = f.Close()
		if rerr != nil || len(buf) == 0 {
			return nil
		}
		pc := extractPickCodeFromSTRMContent(string(buf))
		if pc == "" {
			return nil
		}
		rel, rerr := filepath.Rel(localDir, filepath.Dir(p))
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			rel = ""
		}
		out[pc] = rel
		return nil
	})
	return out, count
}

func hasAudioExtInSet(set map[string]bool) bool {
	for _, ext := range []string{"mp3", "flac", "wav", "aac", "m4a", "ogg", "ape", "wma", "dsf", "dff", "alac"} {
		if set[ext] {
			return true
		}
	}
	return false
}

func stripRemoteRootPrefix(fullPath, rootPath string) (string, bool) {
	full := "/" + strings.Trim(strings.ReplaceAll(strings.TrimSpace(fullPath), "\\", "/"), "/")
	root := "/" + strings.Trim(strings.ReplaceAll(strings.TrimSpace(rootPath), "\\", "/"), "/")
	if full == root {
		return "", true
	}
	if root == "/" {
		return strings.TrimPrefix(full, "/"), true
	}
	if strings.HasPrefix(full, root+"/") {
		return strings.TrimPrefix(full, root+"/"), true
	}
	return "", false
}

// runFastFullSync executes SkyStrm-grade flat media sync:
// [1/4] Local .strm pre-scan (pickcode -> relDir, 0 API calls)
// [2/4] Shallow depth-0 + depth-1 exact folder CID map (~20-40 API calls)
// [3/4] Flat paginated media pull (show_dir=0&type=4 video [+ type=3 audio if configured])
// [4/4] Zero-API path resolution + STRM update + batch SQLite file_index + auto sha1_pool refresh.
func (e *Engine) runFastFullSync(
	ctx context.Context,
	cfg *model.FullSyncConfig,
	fastDrv p115.FastSyncDriver,
	start time.Time,
) (*SyncResult, error) {
	videoSet := sliceToExtSet(cfg.VideoExts)
	imageSet := sliceToExtSet(cfg.ImageExts)
	metaSet := sliceToExtSet(cfg.MetaExts)
	minBytes := int64(cfg.MinVideoMB) * 1024 * 1024
	coreCfg, err := e.store.GetCoreConfig()
	if err != nil {
		return nil, err
	}

	res := &SyncResult{Mode: "full:fast"}
	seenFileIDs := make(map[string]struct{})
	seenSTRMPaths := make(map[string]struct{})

	rootRemotePath := strings.TrimRight(strings.TrimSpace(cfg.RemotePath), "/")
	if rootRemotePath == "" {
		if p, err := fastDrv.GetDirPath(ctx, cfg.RemoteCID); err == nil && p != "" {
			rootRemotePath = strings.TrimRight(p, "/")
		}
	}
	rootName := path.Base(rootRemotePath)
	if rootName == "" || rootName == "." || rootName == "/" {
		rootName = "根目录"
	}

	cidToRelDir := map[string]string{
		cfg.RemoteCID: "",
	}
	dirIndexBatch := make([]*model.FileIndex, 0, 2048)
	var batchErr error
	flushIndexBatch := func(force bool) {
		if batchErr != nil {
			return
		}
		if len(dirIndexBatch) == 0 || (!force && len(dirIndexBatch) < 2000) {
			return
		}
		if err := e.store.UpsertFileIndexBatch(dirIndexBatch); err != nil {
			batchErr = err
			return
		}
		dirIndexBatch = dirIndexBatch[:0]
	}

	// Step 1: Pre-scan local existing .strm files (SkyStrm/SkyStrm) + SQLite history for 0-API path lookup
	_ = e.store.UpdateFullSyncState("running", "快速全量同步 [1/4] 正在预扫本地现有 STRM 与历史索引...")
	localPickCodeToDir, localSTRMCount := scanLocalSTRMPickCodes(cfg.LocalDir)
	prevDirCache := make(map[string]string)
	existingRows, err := e.store.ListFileIndexByTask(FullSyncTaskID)
	if err != nil {
		return nil, err
	}
	for _, ex := range existingRows {
		if ex.IsDir && ex.FileID != "" && ex.RelPath != "" {
			prevDirCache[ex.FileID] = strings.Trim(ex.RelPath, "/")
		} else if !ex.IsDir && ex.ParentID != "" && ex.RelPath != "" {
			d := path.Dir(ex.RelPath)
			if d == "." {
				d = ""
			}
			if _, ok := prevDirCache[ex.ParentID]; !ok {
				prevDirCache[ex.ParentID] = d
			}
		}
	}
	e.log.Info("sync", "快速全量同步 [1/4] 本地预扫完成: 现有 STRM %d 个 (pickcode 路径映射 %d 条, 历史目录缓存 %d 条)",
		localSTRMCount, len(localPickCodeToDir), len(prevDirCache))

	// Step 2: Depth-0 + Depth-1 exact folder CID map (~20-40 requests -> resolves 100% of movie folders!)
	_ = e.store.UpdateFullSyncState("running", "快速全量同步 [2/4] 正在建立顶层与一级分类目录索引...")
	rootItems, err := fastDrv.ListFiles(ctx, cfg.RemoteCID)
	if err != nil {
		_ = e.store.UpdateFullSyncState("failed", err.Error())
		e.log.Error("sync", "快速全量同步读取根目录 CID=%s 失败: %v", cfg.RemoteCID, err)
		return nil, err
	}
	res.ScannedDirs++
	topDirs := make([]p115.FileItem, 0, len(rootItems))
	for _, it := range rootItems {
		if !it.IsDir {
			continue
		}
		topDirs = append(topDirs, it)
		cidToRelDir[it.FileID] = it.Name
		seenFileIDs[it.FileID] = struct{}{}
		dirIndexBatch = append(dirIndexBatch, &model.FileIndex{
			TaskID:       FullSyncTaskID,
			AccountID:    cfg.AccountID,
			FileID:       it.FileID,
			ParentID:     cfg.RemoteCID,
			ParentName:   rootName,
			PickCode:     it.PickCode,
			Name:         it.Name,
			FileCategory: "dir",
			RelPath:      it.Name,
			SourceType:   "full",
			IsDir:        true,
			ModTime:      it.ModTime,
		})
	}
	for i, td := range topDirs {
		if ctx.Err() != nil {
			_ = e.store.UpdateFullSyncState("failed", ctx.Err().Error())
			return nil, ctx.Err()
		}
		_ = e.store.UpdateFullSyncState("running", fmt.Sprintf("快速全量同步 [2/4] 正在索引分类目录 (%d/%d): %s...", i+1, len(topDirs), td.Name))
		subItems, serr := fastDrv.ListFiles(ctx, td.FileID)
		if serr != nil {
			e.log.Warn("sync", "读取一级分类目录 [%s] 失败 (后续按需补查): %v", td.Name, serr)
			continue
		}
		res.ScannedDirs++
		for _, sub := range subItems {
			if !sub.IsDir {
				continue
			}
			rel := path.Join(td.Name, sub.Name)
			cidToRelDir[sub.FileID] = rel
			seenFileIDs[sub.FileID] = struct{}{}
			dirIndexBatch = append(dirIndexBatch, &model.FileIndex{
				TaskID:       FullSyncTaskID,
				AccountID:    cfg.AccountID,
				FileID:       sub.FileID,
				ParentID:     td.FileID,
				ParentName:   td.Name,
				PickCode:     sub.PickCode,
				Name:         sub.Name,
				FileCategory: "dir",
				RelPath:      rel,
				SourceType:   "full",
				IsDir:        true,
				ModTime:      sub.ModTime,
			})
		}
		flushIndexBatch(false)
	}
	flushIndexBatch(true)
	e.log.Info("sync", "快速全量同步 [2/4] 浅层目录索引完成: 已精确映射 %d 个文件夹 CID", len(cidToRelDir))

	// Step 3: Flat paginated media pull (type=4 video only; plus type=3 audio if audio extensions configured)
	pullTypes := []struct {
		code  int
		label string
	}{{4, "视频"}}
	if hasAudioExtInSet(videoSet) {
		pullTypes = append(pullTypes, struct {
			code  int
			label string
		}{3, "音频"})
	}

	filesByParent := make(map[string][]p115.FileItem, len(cidToRelDir))
	totalPulled := 0
	for _, pt := range pullTypes {
		typePulled := 0
		lastLogged := 0
		_ = e.store.UpdateFullSyncState("running", fmt.Sprintf("快速全量同步 [3/4] 正在扁平拉取%s文件列表...", pt.label))
		err = fastDrv.ListFilesFlatByType(ctx, cfg.RemoteCID, pt.code, func(page []p115.FileItem, total int) error {
			for _, it := range page {
				if it.IsDir || it.FileID == "" {
					continue
				}
				filesByParent[it.ParentID] = append(filesByParent[it.ParentID], it)
			}
			typePulled += len(page)
			totalPulled += len(page)
			if typePulled-lastLogged >= 5000 || (total > 0 && typePulled >= total) {
				lastLogged = typePulled
				msg := fmt.Sprintf("快速全量同步 [3/4] 已拉取%s %d / %d 个...", pt.label, typePulled, total)
				_ = e.store.UpdateFullSyncState("running", msg)
				e.log.Info("sync", "%s", msg)
			}
			return nil
		})
		if err != nil {
			_ = e.store.UpdateFullSyncState("failed", err.Error())
			e.log.Error("sync", "快速全量同步扁平拉取%s失败: %v", pt.label, err)
			return nil, err
		}
	}

	// Step 4: Resolve each parent folder CID -> relDir and write STRM + batch SQLite index
	_ = e.store.UpdateFullSyncState("running", fmt.Sprintf("快速全量同步 [4/4] 正在写入 STRM 与索引 (%d 个媒体文件)...", totalPulled))
	resolvedByMap, resolvedByLocal, resolvedByPrev, resolvedByAPI, unresolved := 0, 0, 0, 0, 0

	for parentID, group := range filesByParent {
		if ctx.Err() != nil {
			_ = e.store.UpdateFullSyncState("failed", ctx.Err().Error())
			return nil, ctx.Err()
		}
		relDir, ok := cidToRelDir[parentID]
		if ok {
			resolvedByMap++
		} else {
			for _, it := range group {
				if it.PickCode != "" {
					if localDir, lok := localPickCodeToDir[it.PickCode]; lok {
						relDir, ok = localDir, true
						cidToRelDir[parentID] = relDir
						resolvedByLocal++
						break
					}
				}
			}
		}
		if !ok {
			if prev, pok := prevDirCache[parentID]; pok {
				relDir, ok = prev, true
				cidToRelDir[parentID] = relDir
				resolvedByPrev++
			}
		}
		if !ok && parentID != "" {
			if fullP, perr := fastDrv.GetDirPath(ctx, parentID); perr == nil && fullP != "" {
				if stripped, sok := stripRemoteRootPrefix(fullP, rootRemotePath); sok {
					relDir, ok = stripped, true
					cidToRelDir[parentID] = relDir
					resolvedByAPI++
				}
			}
		}
		if !ok {
			unresolved++
			continue
		}

		parentName := rootName
		if relDir != "" {
			parentName = path.Base(relDir)
		}
		res.ScannedDirs++

		for _, it := range group {
			rel := it.Name
			if relDir != "" {
				rel = path.Join(relDir, it.Name)
			}
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(it.Name)), ".")
			seenFileIDs[it.FileID] = struct{}{}
			res.ScannedFiles++

			cat := classifyFile(ext, videoSet, imageSet, metaSet)
			localSTRM := ""

			if cat == "video" || cat == "audio" {
				if minBytes > 0 && it.Size > 0 && it.Size < minBytes {
					res.SkippedTooSmall++
				} else {
					strmPath, created, updated, werr := e.writeSTRMConfigWithCore(coreCfg, cfg.LocalDir, cfg.STRMMode, cfg.STRMBaseURL, cfg.RemotePath, cfg.AccountID, rel, it.PickCode, it.Name)
					if werr != nil {
						return nil, fmt.Errorf("写入 STRM 失败 (%s): %w", rel, werr)
					} else {
						localSTRM = strmPath
						seenSTRMPaths[filepath.Clean(strmPath)] = struct{}{}
						res.recordSTRMWrite(strmPath, created, updated)
					}
				}
			}

			dirIndexBatch = append(dirIndexBatch, &model.FileIndex{
				TaskID:       FullSyncTaskID,
				AccountID:    cfg.AccountID,
				FileID:       it.FileID,
				ParentID:     parentID,
				ParentName:   parentName,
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
			})
			flushIndexBatch(false)
		}
	}
	flushIndexBatch(true)

	e.log.Info("sync", "快速全量同步路径解析统计: 浅层精确=%d, 本地STRM复用=%d, 历史缓存=%d, API补查=%d, 未匹配=%d",
		resolvedByMap, resolvedByLocal, resolvedByPrev, resolvedByAPI, unresolved)

	if batchErr != nil {
		return nil, batchErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if unresolved > 0 {
		return nil, fmt.Errorf("%d 个目录无法确认路径，本次不清理，请重试全量同步", unresolved)
	}
	if cfg.DeleteOrphans {
		if err := e.cleanOrphans(ctx, cfg, existingRows, seenFileIDs, seenSTRMPaths, res); err != nil {
			return nil, err
		}
	}
	// Automatically populate SkyFind SHA1 pool from newly synced file_index
	if syncedSHA1, serr := e.store.SyncSHA1PoolFromFileIndex(); serr == nil && syncedSHA1 > 0 {
		e.log.Info("sync", "快速全量同步已自动刷新 SkyFind SHA1 资源池: %d 条", syncedSHA1)
	}

	res.DurationMs = time.Since(start).Milliseconds()
	summary := fmt.Sprintf("全量完成(fast-media): 目录 %d, 文件 %d, 新增STRM %d, 更新 %d, 过滤小视频 %d, 清理 %d (%dms)",
		res.ScannedDirs, res.ScannedFiles, res.STRMCreated, res.STRMUpdated, res.SkippedTooSmall, res.OrphansClean, res.DurationMs)
	if err := e.finishFullSync(start, summary); err != nil {
		return nil, err
	}
	e.log.Info("sync", "%s", summary)

	if cfg.EmbyRefreshEnabled {
		e.notifyMediaServerRefresh(ctx, res.mediaUpdates)
	}
	return res, nil
}
