package store

import (
	"context"
	"database/sql"
	"time"
)

type SYIngestTransfer struct {
	ID, SubscriptionID, AccountID, Size, UpdatedAt                           int64
	ShareCode, FileID, TargetCID, Name, SHA1, ReceiveCode, ReceivedID, State string
	Season, Episode                                                          int
}

func (s *Store) SetSYSearchError(ctx context.Context, id int64, message string) error {
	if message == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM sy_ingest_search_errors WHERE subscription_id=?`, id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sy_ingest_search_errors(subscription_id,message) VALUES(?,?)
ON CONFLICT(subscription_id) DO UPDATE SET message=excluded.message`, id, message)
	return err
}

func (s *Store) SYSearchError(ctx context.Context, id int64) (string, error) {
	var message string
	err := s.db.QueryRowContext(ctx, `SELECT message FROM sy_ingest_search_errors WHERE subscription_id=?`, id).Scan(&message)
	if err == sql.ErrNoRows {
		err = nil
	}
	return message, err
}

const syTransferSelect = `SELECT t.id,t.subscription_id,t.share_code,t.file_id,t.account_id,t.target_cid,
t.name,t.size,t.sha1,t.receive_code,t.season,t.episode,t.received_id,t.updated_at,COALESCE(x.state,'new')
FROM sy_ingest_transfers t LEFT JOIN sy_transfers x
ON (x.share_code,x.file_id,x.account_id,x.target_cid)=(t.share_code,t.file_id,t.account_id,t.target_cid) `

func (s *Store) scanSYIngestTransfer(row scanner) (SYIngestTransfer, error) {
	var t SYIngestTransfer
	err := row.Scan(&t.ID, &t.SubscriptionID, &t.ShareCode, &t.FileID, &t.AccountID, &t.TargetCID, &t.Name, &t.Size,
		&t.SHA1, &t.ReceiveCode, &t.Season, &t.Episode, &t.ReceivedID, &t.UpdatedAt, &t.State)
	if err == nil {
		t.ReceiveCode = s.decryptSecret(t.ReceiveCode)
	}
	return t, err
}

func (s *Store) EnsureSYIngestTransfer(ctx context.Context, t SYIngestTransfer) (SYIngestTransfer, error) {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO sy_ingest_transfers(
subscription_id,share_code,file_id,account_id,target_cid,name,size,sha1,receive_code,season,episode,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, t.SubscriptionID, t.ShareCode, t.FileID, t.AccountID, t.TargetCID, t.Name,
		t.Size, t.SHA1, s.encryptSecret(t.ReceiveCode), t.Season, t.Episode, time.Now().Unix())
	if err != nil {
		return t, err
	}
	return s.scanSYIngestTransfer(s.db.QueryRowContext(ctx, syTransferSelect+
		`WHERE t.subscription_id=? AND t.share_code=? AND t.file_id=? AND t.account_id=? AND t.target_cid=?`,
		t.SubscriptionID, t.ShareCode, t.FileID, t.AccountID, t.TargetCID))
}

func (s *Store) GetSYIngestTransfer(ctx context.Context, id, subscription int64) (SYIngestTransfer, error) {
	return s.scanSYIngestTransfer(s.db.QueryRowContext(ctx, syTransferSelect+`WHERE t.id=? AND t.subscription_id=?`, id, subscription))
}

func (s *Store) ListSYIngestTransfers(ctx context.Context, subscription int64) ([]SYIngestTransfer, error) {
	rows, err := s.db.QueryContext(ctx, syTransferSelect+`WHERE t.subscription_id=? ORDER BY t.id DESC LIMIT 250`, subscription)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []SYIngestTransfer
	for rows.Next() {
		job, err := s.scanSYIngestTransfer(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (s *Store) BeginSYIngestTransfer(ctx context.Context, t SYIngestTransfer, retry bool) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	const duplicateEpisode = `SELECT 1 FROM sy_ingest_transfers t JOIN sy_transfers x
ON (x.share_code,x.file_id,x.account_id,x.target_cid)=(t.share_code,t.file_id,t.account_id,t.target_cid)
WHERE t.subscription_id=? AND t.season=? AND t.episode=? AND t.account_id=? AND t.target_cid=?
AND t.id<>? AND x.state IN ('saved','pending','unconfirmed') AND ? > 0`
	args := []any{t.ShareCode, t.FileID, t.AccountID, t.TargetCID, t.SubscriptionID, t.Season, t.Episode, t.AccountID, t.TargetCID, t.ID, t.Episode}
	query := `INSERT OR IGNORE INTO sy_transfers(share_code,file_id,account_id,target_cid,state)
SELECT ?,?,?,?,'pending' WHERE NOT EXISTS (` + duplicateEpisode + `)`
	if retry {
		query = `UPDATE sy_transfers SET state='pending' WHERE (share_code,file_id,account_id,target_cid)=(?,?,?,?)
AND state='rejected' AND NOT EXISTS (` + duplicateEpisode + `)`
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sy_ingest_transfers SET updated_at=? WHERE id=?`, time.Now().Unix(), t.ID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) FinishSYIngestTransfer(ctx context.Context, t SYIngestTransfer, from, state, receivedID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE sy_transfers SET state=? WHERE (share_code,file_id,account_id,target_cid)=(?,?,?,?)
AND state=?`, state, t.ShareCode, t.FileID, t.AccountID, t.TargetCID, from)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE sy_ingest_transfers SET updated_at=?,received_id=CASE WHEN ? <> '' THEN ? ELSE received_id END
WHERE (share_code,file_id,account_id,target_cid)=(?,?,?,?)`, time.Now().Unix(), receivedID, receivedID,
		t.ShareCode, t.FileID, t.AccountID, t.TargetCID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SYIngestEvidence(ctx context.Context, t SYIngestTransfer, taskID int64) (string, string, string, error) {
	var status, reason, path string
	if t.ReceivedID != "" {
		err := s.db.QueryRowContext(ctx, `SELECT status,error_msg FROM organize_records WHERE file_id=? ORDER BY id DESC LIMIT 1`,
			t.ReceivedID).Scan(&status, &reason)
		if err != nil && err != sql.ErrNoRows {
			return "", "", "", err
		}
		err = s.db.QueryRowContext(ctx, `SELECT local_strm FROM file_index WHERE task_id=? AND account_id=? AND file_id=? AND file_category='video'`,
			taskID, t.AccountID, t.ReceivedID).Scan(&path)
		if err != nil && err != sql.ErrNoRows {
			return "", "", "", err
		}
	} else if t.SHA1 != "" {
		err := s.db.QueryRowContext(ctx, `SELECT f.local_strm FROM file_index f JOIN organize_records o ON o.file_id=f.file_id
WHERE f.task_id=? AND f.account_id=? AND f.sha1=? COLLATE NOCASE AND f.size=? AND f.file_category='video' AND o.status='done'
AND f.local_strm<>'' ORDER BY f.id DESC LIMIT 1`, taskID, t.AccountID, t.SHA1, t.Size).Scan(&path)
		if err != nil && err != sql.ErrNoRows {
			return "", "", "", err
		}
	}
	return status, reason, path, nil
}
