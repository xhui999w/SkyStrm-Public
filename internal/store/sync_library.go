package store

import (
	"database/sql"
	"path/filepath"

	"skystrm/internal/model"
)

// ActivateSyncLibrary keeps task 1 as the active library for existing readers.
// Negative task IDs are private slots for inactive libraries. Switching the
// index and cursor in one transaction also makes switching back reversible.
func (s *Store) ActivateSyncLibrary(task int64, cfg *model.FullSyncConfig) error {
	root, err := filepath.Abs(cfg.LocalDir)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	err = tx.QueryRow("SELECT id FROM sync_libraries WHERE active=1").Scan(&current)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	args := []any{cfg.AccountID, cfg.RemoteCID, root}
	if _, err = tx.Exec("INSERT OR IGNORE INTO sync_libraries(account_id,cid,root) VALUES(?,?,?)", args...); err != nil {
		return err
	}
	var target, cursor int64
	if err = tx.QueryRow("SELECT id,cursor FROM sync_libraries WHERE account_id=? AND cid=? AND root=?", args...).Scan(&target, &cursor); err != nil {
		return err
	}
	if current == target {
		return nil
	}
	if current != 0 {
		if _, err = tx.Exec("UPDATE sync_libraries SET active=0,cursor=(SELECT last_event_cursor FROM incremental_sync_config WHERE id=1) WHERE id=?", current); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE file_index SET task_id=? WHERE task_id=?", -current, task); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE file_index SET task_id=? WHERE task_id=?", task, -target); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE incremental_sync_config SET last_event_cursor=? WHERE id=1", cursor); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("UPDATE sync_libraries SET active=1 WHERE id=?", target); err != nil {
		return err
	}
	return tx.Commit()
}
