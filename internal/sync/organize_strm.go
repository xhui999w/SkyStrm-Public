package syncengine

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

func (e *Engine) applyOrganizedSTRMJobs(ctx context.Context, drv p115.Driver, cfg *model.FullSyncConfig, accountID int64, video map[string]bool, jobs []store.OrganizeSTRMJob, result *SyncResult) {
	byParent := make(map[string][]store.OrganizeSTRMJob)
	for _, job := range jobs {
		byParent[job.ParentID] = append(byParent[job.ParentID], job)
	}
	for parent, group := range byParent {
		if ctx.Err() != nil {
			return
		}
		parentRel, files, err := organizedSTRMFolder(ctx, drv, cfg, parent)
		if err != nil {
			e.log.Warn("sync", "核对整理目录失败 (CID=%s): %v", parent, err)
		}
		for _, job := range group {
			file, found := files[job.FileID]
			retry := err != nil || !found
			if !retry {
				written, writeErr := e.writeOrganizedSTRM(cfg, accountID, parent, parentRel, file, video, result)
				retry = writeErr != nil
				if retry {
					e.log.Warn("sync", "整理后的 STRM 写入失败 [%s]: %v", file.Name, writeErr)
				} else if written {
					result.OrganizedApplied++
				}
			}
			if ackErr := e.store.SettleOrganizeSTRMJob(ctx, job.ID, retry); ackErr != nil {
				e.log.Warn("sync", "保存整理增量状态失败: %v", ackErr)
				retry = true
			}
			if retry {
				result.OrganizedDeferred++
			}
		}
	}
}

func organizedSTRMFolder(ctx context.Context, drv p115.Driver, cfg *model.FullSyncConfig, parent string) (string, map[string]p115.FileItem, error) {
	rel := ""
	if parent != cfg.RemoteCID {
		actual, err := drv.GetDirPath(ctx, parent)
		if err != nil {
			return "", nil, err
		}
		configuredPath := strings.TrimSpace(cfg.RemotePath)
		base := strings.TrimRight(configuredPath, "/")
		actual = strings.TrimRight(strings.TrimSpace(actual), "/")
		if !strings.HasPrefix(configuredPath, "/") || !strings.HasPrefix(actual, base+"/") || path.Clean(actual) != actual {
			return "", nil, fmt.Errorf("目标目录未确认位于当前 115 媒体库内")
		}
		rel = strings.TrimPrefix(actual, base+"/")
	}
	items, err := drv.ListFiles(ctx, parent)
	if err != nil {
		return "", nil, err
	}
	files := make(map[string]p115.FileItem, len(items))
	for _, item := range items {
		if !item.IsDir {
			files[item.FileID] = item
		}
	}
	return rel, files, nil
}

func (e *Engine) writeOrganizedSTRM(cfg *model.FullSyncConfig, accountID int64, parent, parentRel string, file p115.FileItem, video map[string]bool, result *SyncResult) (bool, error) {
	if !filepath.IsLocal(file.Name) || file.Name == "." || path.Base(file.Name) != file.Name || strings.Contains(file.Name, `\`) {
		return false, fmt.Errorf("媒体文件名无效")
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(file.Name)), ".")
	category := classifyFile(ext, video, nil, nil)
	if category != "video" && category != "audio" {
		return false, nil
	}
	if file.Size > 0 && file.Size < int64(cfg.MinVideoMB)*1024*1024 {
		return false, nil
	}
	rel := path.Join(parentRel, file.Name)
	if err := validateSTRMPath(cfg.LocalDir, rel); err != nil {
		return false, err
	}
	if file.PickCode == "" && cfg.STRMMode != "relative" && cfg.STRMMode != "raw_path" {
		return false, fmt.Errorf("115 暂未返回直链提取码")
	}
	strm, created, updated, err := e.writeSTRMConfig(cfg.LocalDir, cfg.STRMMode, cfg.STRMBaseURL, cfg.RemotePath, accountID, rel, file.PickCode, file.Name)
	if err != nil {
		return false, err
	}
	result.recordSTRMWrite(strm, created, updated)
	parentName := path.Base(parentRel)
	if parentRel == "" {
		parentName = path.Base(cfg.RemotePath)
	}
	err = e.store.UpsertFileIndex(&model.FileIndex{
		TaskID: FullSyncTaskID, AccountID: accountID, FileID: file.FileID, ParentID: parent, ParentName: parentName,
		Name: file.Name, PickCode: file.PickCode, Ext: ext, FileCategory: category, RelPath: rel, LocalSTRM: strm,
		SourceType: "incremental", Size: file.Size, SHA1: file.SHA1, ModTime: file.ModTime,
	})
	return err == nil, err
}
