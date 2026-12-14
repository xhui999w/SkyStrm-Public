package store

import (
	"context"

	"skystrm/internal/model"
)

type OrganizeSTRMJob struct {
	ID       int64
	ParentID string
	FileID   string
}

func (s *Store) AddOrganizedMediaRecord(ctx context.Context, record *model.OrganizeRecord, accountID int64, libraryCID, parentID string) error {
	if accountID <= 0 || libraryCID == "" || parentID == "" || record.FileID == "" {
		return s.AddOrganizeRecord(record)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := addOrganizeRecord(tx.Exec, record); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO organize_strm_jobs (account_id,library_cid,parent_cid,file_id) VALUES (?,?,?,?)`,
		accountID, libraryCID, parentID, record.FileID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) OrganizeSTRMJobs(ctx context.Context, accountID int64, libraryCID string) ([]OrganizeSTRMJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,parent_cid,file_id FROM organize_strm_jobs
		WHERE account_id=? AND library_cid=? AND next_try <= unixepoch() ORDER BY id LIMIT 500`, accountID, libraryCID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []OrganizeSTRMJob
	for rows.Next() {
		var job OrganizeSTRMJob
		if err := rows.Scan(&job.ID, &job.ParentID, &job.FileID); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *Store) SettleOrganizeSTRMJob(ctx context.Context, id int64, retry bool) error {
	if retry {
		_, err := s.db.ExecContext(ctx, `UPDATE organize_strm_jobs SET next_try=unixepoch()+300 WHERE id=?`, id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM organize_strm_jobs WHERE id=?`, id)
	return err
}
