package syncengine

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"skystrm/internal/model"
)

// RetryConfiguredFile writes only the identified file's STRM and index entry.
func (e *Engine) RetryConfiguredFile(ctx context.Context, accountID int64, libraryCID, localRoot, fileID string) error {
	if !e.lockKey("full") {
		return errors.New("已有同步任务正在运行，请稍后重试")
	}
	defer e.unlockKey("full")

	cfg, err := e.store.GetFullSyncConfig()
	if err != nil {
		return err
	}
	if cfg.AccountID != accountID || libraryCID == "" || cfg.RemoteCID != libraryCID || !filepath.IsAbs(localRoot) || cfg.LocalDir != localRoot || fileID == "" {
		return errors.New("同步目录已变化，请核对配置")
	}
	if err := e.store.ActivateSyncLibrary(FullSyncTaskID, cfg); err != nil {
		return err
	}
	driver, err := e.drivers.Get(accountID)
	if err != nil {
		return err
	}
	type folder struct{ id, rel string }
	queue := []folder{{id: libraryCID}}
	seen := map[string]bool{libraryCID: true}
	video := sliceToExtSet(cfg.VideoExts)
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		items, err := driver.ListFiles(ctx, current.id)
		if err != nil {
			return err
		}
		for _, file := range items {
			if file.Name == "." || !filepath.IsLocal(file.Name) || path.Base(file.Name) != file.Name || strings.Contains(file.Name, `\`) {
				continue
			}
			rel := path.Join(current.rel, file.Name)
			if file.IsDir && !seen[file.FileID] {
				seen[file.FileID] = true
				queue = append(queue, folder{file.FileID, rel})
			}
			if file.IsDir || file.FileID != fileID {
				continue
			}
			ext := strings.TrimPrefix(strings.ToLower(path.Ext(file.Name)), ".")
			if classifyFile(ext, video, nil, nil) != "video" {
				return errors.New("文件类型未包含在 STRM 同步配置中")
			}
			if file.Size > 0 && file.Size < int64(cfg.MinVideoMB)*1024*1024 {
				return errors.New("文件小于 STRM 同步最小体积")
			}
			if err := validateSTRMPath(localRoot, rel); err != nil {
				return err
			}
			strm, _, _, err := e.writeSTRMConfig(localRoot, cfg.STRMMode, cfg.STRMBaseURL, cfg.RemotePath, accountID, rel, file.PickCode, file.Name)
			if err != nil {
				return err
			}
			return e.store.UpsertFileIndex(&model.FileIndex{
				TaskID: FullSyncTaskID, AccountID: accountID, FileID: fileID, ParentID: current.id, ParentName: path.Base(current.rel),
				Name: file.Name, PickCode: file.PickCode, Ext: ext, FileCategory: "video", RelPath: rel, LocalSTRM: strm,
				SourceType: "full", Size: file.Size, SHA1: file.SHA1, ModTime: file.ModTime,
			})
		}
	}
	return errors.New("当前 115 媒体库里找不到这个已整理文件")
}

func validateSTRMPath(localRoot, rel string) error {
	if !filepath.IsAbs(localRoot) || !filepath.IsLocal(filepath.FromSlash(rel)) || rel == "." || strings.Contains(rel, `\`) {
		return errors.New("STRM 目标路径不在配置的媒体库内")
	}
	strmRel := strings.TrimSuffix(rel, path.Ext(rel)) + ".strm"
	for part := strmRel; ; part = path.Dir(part) {
		local := filepath.Join(localRoot, filepath.FromSlash(part))
		info, err := os.Lstat(local)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("STRM 目标含符号链接，已停止写入")
		}
		if part == "." {
			return nil
		}
	}
}
