package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const sySchema = `
CREATE TABLE IF NOT EXISTS sy_sync_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,
	status TEXT NOT NULL,
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL,
	finished_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sy_sync_runs_finished ON sy_sync_runs(finished_at);
CREATE TABLE IF NOT EXISTS sy_subscriptions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	kind TEXT NOT NULL,
	scheduled_day TEXT NOT NULL,
	episode TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sy_subscriptions_day ON sy_subscriptions(scheduled_day);
CREATE INDEX IF NOT EXISTS idx_sy_organize_file_status ON organize_records(file_id, status, id);
CREATE INDEX IF NOT EXISTS idx_sy_organize_created ON organize_records(created_at);
`

type SYSyncRun struct {
	Kind       string
	Status     string
	Created    int
	Updated    int
	FinishedAt int64
}

func (s *Store) AddSYSyncRun(run SYSyncRun) error {
	_, err := s.db.Exec(`INSERT INTO sy_sync_runs (kind,status,created,updated,finished_at) VALUES (?,?,?,?,?)`,
		run.Kind, run.Status, run.Created, run.Updated, run.FinishedAt)
	return err
}

func (s *Store) ListSYSyncRuns(ctx context.Context, since time.Time) ([]SYSyncRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind,status,created,updated,finished_at FROM sy_sync_runs WHERE finished_at >= ? ORDER BY finished_at DESC,id DESC`, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var runs []SYSyncRun
	for rows.Next() {
		var run SYSyncRun
		if err := rows.Scan(&run.Kind, &run.Status, &run.Created, &run.Updated, &run.FinishedAt); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

type SYIndexedMedia struct {
	Name      string
	Path      string
	LocalSTRM string
	Title     string
	Kind      string
	Year      string
	TMDBID    int
	IndexedAt time.Time
}

func (s *Store) ListSYIndexedMedia(ctx context.Context, taskID int64) ([]SYIndexedMedia, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT f.name,f.rel_path,f.local_strm,COALESCE(o.title,''),COALESCE(o.media_type,''),COALESCE(o.year,''),
       COALESCE(o.tmdb_id,0),f.created_at,f.updated_at
FROM file_index f
LEFT JOIN organize_records o ON o.id = (
  SELECT id FROM organize_records WHERE file_id = f.file_id AND status = 'done' ORDER BY id DESC LIMIT 1
)
WHERE f.task_id = ? AND f.file_category = 'video' AND f.is_dir = 0 AND f.local_strm <> ''
ORDER BY COALESCE(f.created_at,f.updated_at) DESC, f.id DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var media []SYIndexedMedia
	for rows.Next() {
		var item SYIndexedMedia
		var created, updated sql.NullTime
		if err := rows.Scan(&item.Name, &item.Path, &item.LocalSTRM, &item.Title, &item.Kind, &item.Year, &item.TMDBID, &created, &updated); err != nil {
			return nil, err
		}
		item.IndexedAt = created.Time
		if !created.Valid {
			item.IndexedAt = updated.Time
		}
		media = append(media, item)
	}
	return media, rows.Err()
}

func (s *Store) ListSYArchivedTimes(ctx context.Context, since time.Time) ([]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT created_at FROM organize_records WHERE status = 'done' AND created_at >= ?`, since.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var times []time.Time
	for rows.Next() {
		var archivedAt time.Time
		if err := rows.Scan(&archivedAt); err != nil {
			return nil, err
		}
		times = append(times, archivedAt)
	}
	return times, rows.Err()
}

type SYSubscription struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Day     string `json:"day"`
	Episode string `json:"episode"`
}

func (s *Store) SaveSYSubscription(ctx context.Context, item *SYSubscription, details *SYSubscriptionDetails) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	keepShare := true
	if item.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO sy_subscriptions (title,kind,scheduled_day,episode) VALUES (?,?,?,?)`, item.Title, item.Kind, item.Day, item.Episode)
		if err != nil {
			return false, err
		}
		item.ID, err = res.LastInsertId()
		if err != nil {
			return false, err
		}
	} else {
		var title, kind, episode string
		var tmdbID, season int
		err := tx.QueryRowContext(ctx, `SELECT b.title,b.kind,b.episode,COALESCE(json_extract(d.config,'$.tmdb_id'),0),
COALESCE(json_extract(d.config,'$.season'),0) FROM sy_subscriptions b LEFT JOIN sy_subscription_details d ON d.subscription_id=b.id
WHERE b.id=?`, item.ID).Scan(&title, &kind, &episode, &tmdbID, &season)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		keepShare = title == item.Title && kind == item.Kind && episode == item.Episode
		if !keepShare || (details != nil && (details.TMDBID != tmdbID || details.Season != season)) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sy_ingest_transfers WHERE subscription_id=?`, item.ID); err != nil {
				return false, err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sy_ingest_search_errors WHERE subscription_id=?`, item.ID); err != nil {
			return false, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE sy_subscriptions SET title=?,kind=?,scheduled_day=?,episode=? WHERE id=?`,
			item.Title, item.Kind, item.Day, item.Episode, item.ID)
		if err != nil {
			return false, err
		}
		count, err := res.RowsAffected()
		if count == 0 || err != nil {
			return false, err
		}
	}

	now := time.Now().Unix()
	if details == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO sy_subscription_details(subscription_id,updated_at) VALUES(?,?)
ON CONFLICT(subscription_id) DO UPDATE SET updated_at=excluded.updated_at,
config=CASE WHEN ? THEN config ELSE json_remove(config,'$.publish_url') END`, item.ID, now, keepShare)
	} else {
		var raw []byte
		raw, err = json.Marshal(details)
		if err != nil {
			return false, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sy_subscription_details(subscription_id,config,updated_at) VALUES(?,?,?)
ON CONFLICT(subscription_id) DO UPDATE SET updated_at=excluded.updated_at,checked_at=0,match_count=0,
config=CASE WHEN ? AND COALESCE(json_extract(config,'$.tmdb_id'),0)=COALESCE(json_extract(excluded.config,'$.tmdb_id'),0)
AND COALESCE(json_extract(config,'$.season'),0)=COALESCE(json_extract(excluded.config,'$.season'),0)
THEN json_set(excluded.config,'$.publish_url',COALESCE(json_extract(config,'$.publish_url'),''))
ELSE excluded.config END`, item.ID, string(raw), now, keepShare)
	}
	if err != nil {
		return false, err
	}
	if details != nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM sy_season_schedules WHERE subscription_id=? AND (tmdb_id<>? OR season<>?)`,
			item.ID, details.TMDBID, details.Season)
		if err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func (s *Store) DeleteSYSubscription(ctx context.Context, id int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sy_ingest_transfers WHERE subscription_id=?`, id); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sy_ingest_search_errors WHERE subscription_id=?`, id); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sy_season_schedules WHERE subscription_id=?`, id); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sy_subscription_details WHERE subscription_id=?`, id); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM sy_subscriptions WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	return true, tx.Commit()
}
