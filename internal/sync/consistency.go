package syncengine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"skystrm/internal/model"
)

// Only the current account's managed STRMs inside this library may be removed.
func managedPath(cfg *model.FullSyncConfig, row model.FileIndex) (string, bool) {
	if row.AccountID != cfg.AccountID || row.LocalSTRM == "" || !strings.EqualFold(filepath.Ext(row.LocalSTRM), ".strm") {
		return "", false
	}
	root, err := filepath.Abs(cfg.LocalDir)
	if err != nil {
		return "", false
	}
	p, err := filepath.Abs(row.LocalSTRM)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", false
	}
	return rel, true
}

func removeManagedSTRM(cfg *model.FullSyncConfig, row model.FileIndex) (bool, error) {
	rel, ok := managedPath(cfg, row)
	if !ok {
		return false, nil
	}
	root, err := os.OpenRoot(cfg.LocalDir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	info, err := root.Lstat(rel)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("拒绝删除非普通文件 %s", rel)
	}
	if err = root.Remove(rel); err != nil {
		return false, err
	}
	return true, nil
}

func (e *Engine) cleanOrphans(ctx context.Context, cfg *model.FullSyncConfig, rows []model.FileIndex, ids, paths map[string]struct{}, res *SyncResult) error {
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if row.AccountID != cfg.AccountID {
			continue
		}
		if _, found := ids[row.FileID]; found {
			continue
		}
		if row.LocalSTRM != "" {
			if _, ok := managedPath(cfg, row); !ok {
				continue
			}
			if _, keep := paths[filepath.Clean(row.LocalSTRM)]; !keep {
				removed, err := removeManagedSTRM(cfg, row)
				if err != nil {
					return err
				}
				if removed {
					res.OrphansClean++
					res.recordMediaUpdate(row.LocalSTRM, "Deleted")
				}
			}
		}
		if err := e.store.DeleteFileIndex(FullSyncTaskID, row.FileID); err != nil {
			return err
		}
	}
	return nil
}

// 115 timestamps have second resolution and the API excludes ts <= since.
// Replay the first second, including changes to directories already scanned.
func (e *Engine) finishFullSync(start time.Time, summary string) error {
	if err := e.store.UpdateIncrementalSyncState("ready", "全量同步已完成，等待增量调度", start.Unix()-1); err != nil {
		return err
	}
	return e.store.UpdateFullSyncState("success", summary)
}

func replaceSTRM(name, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(name), ".skystrm-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(content); err == nil {
		err = tmp.Chmod(0644)
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), name)
}
