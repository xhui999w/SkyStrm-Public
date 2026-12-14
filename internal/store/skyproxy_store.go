package store

import (
	"strings"
	"time"

	"skystrm/internal/model"
)

// --- SkyFind SHA1 Resource Pool ---

func (s *Store) UpsertSHA1Pool(item *model.SHA1PoolItem) error {
	if strings.TrimSpace(item.PickCode) == "" {
		return nil
	}
	if item.SourceAccountKind == "" {
		item.SourceAccountKind = "main"
	}
	if item.SourceAccountID <= 0 {
		item.SourceAccountID = 1
	}
	now := time.Now()
	_, err := s.db.Exec(`
INSERT INTO sha1_pool (pickcode, file_id, source_account_id, source_account_kind, file_name, file_size, sha1, preid, media_path, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(pickcode) DO UPDATE SET
	file_id=CASE WHEN excluded.file_id != '' THEN excluded.file_id ELSE sha1_pool.file_id END,
	source_account_id=CASE WHEN excluded.source_account_id > 0 THEN excluded.source_account_id ELSE sha1_pool.source_account_id END,
	source_account_kind=CASE WHEN excluded.source_account_kind != '' THEN excluded.source_account_kind ELSE sha1_pool.source_account_kind END,
	file_name=CASE WHEN excluded.file_name != '' THEN excluded.file_name ELSE sha1_pool.file_name END,
	file_size=CASE WHEN excluded.file_size > 0 THEN excluded.file_size ELSE sha1_pool.file_size END,
	sha1=CASE WHEN excluded.sha1 != '' THEN excluded.sha1 ELSE sha1_pool.sha1 END,
	preid=CASE WHEN excluded.preid != '' THEN excluded.preid ELSE sha1_pool.preid END,
	media_path=CASE WHEN excluded.media_path != '' THEN excluded.media_path ELSE sha1_pool.media_path END,
	updated_at=excluded.updated_at`,
		strings.TrimSpace(item.PickCode), strings.TrimSpace(item.FileID), item.SourceAccountID, item.SourceAccountKind,
		strings.TrimSpace(item.FileName), item.FileSize, strings.ToUpper(strings.TrimSpace(item.SHA1)),
		strings.ToUpper(strings.TrimSpace(item.PreID)), strings.TrimSpace(item.MediaPath), now)
	return err
}

func (s *Store) FindSHA1PoolByPickCode(pickcode string) (*model.SHA1PoolItem, error) {
	var it model.SHA1PoolItem
	err := s.db.QueryRow(`SELECT id,pickcode,file_id,source_account_id,source_account_kind,file_name,file_size,sha1,preid,media_path,updated_at FROM sha1_pool WHERE pickcode=? LIMIT 1`, strings.TrimSpace(pickcode)).
		Scan(&it.ID, &it.PickCode, &it.FileID, &it.SourceAccountID, &it.SourceAccountKind, &it.FileName, &it.FileSize, &it.SHA1, &it.PreID, &it.MediaPath, &it.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

func (s *Store) FindSHA1PoolByMediaPath(mediaPath string) (*model.SHA1PoolItem, error) {
	var it model.SHA1PoolItem
	err := s.db.QueryRow(`SELECT id,pickcode,file_id,source_account_id,source_account_kind,file_name,file_size,sha1,preid,media_path,updated_at FROM sha1_pool WHERE media_path=? LIMIT 1`, strings.TrimSpace(mediaPath)).
		Scan(&it.ID, &it.PickCode, &it.FileID, &it.SourceAccountID, &it.SourceAccountKind, &it.FileName, &it.FileSize, &it.SHA1, &it.PreID, &it.MediaPath, &it.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// SyncSHA1PoolFromFileIndex imports all indexed videos with SHA1 from file_index into sha1_pool.
func (s *Store) SyncSHA1PoolFromFileIndex() (int64, error) {
	res, err := s.db.Exec(`
INSERT INTO sha1_pool (pickcode, file_id, source_account_id, source_account_kind, file_name, file_size, sha1, media_path, updated_at)
SELECT pickcode, file_id, account_id, 'main', name, size, UPPER(sha1), rel_path, CURRENT_TIMESTAMP
FROM file_index
WHERE task_id >= 0 AND is_dir=0 AND pickcode != '' AND sha1 != ''
ON CONFLICT(pickcode) DO UPDATE SET
	file_id=excluded.file_id,
	file_name=excluded.file_name,
	file_size=excluded.file_size,
	sha1=excluded.sha1,
	media_path=CASE WHEN excluded.media_path != '' THEN excluded.media_path ELSE sha1_pool.media_path END,
	updated_at=CURRENT_TIMESTAMP`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// --- Per-Account Cache Registry & P2P Mutual-Aid Index ---

func (s *Store) UpsertAccountCacheFile(f *model.AccountCacheFile) error {
	if f.AccountKind == "" {
		f.AccountKind = "sub"
	}
	now := time.Now()
	_, err := s.db.Exec(`
INSERT INTO account_cache_files (account_kind, account_id, sha1, file_size, file_name, pickcode, file_id, cache_cid, last_played_at, play_count, created_at)
VALUES (?,?,?,?,?,?,?,?,?,1,?)
ON CONFLICT(account_kind, account_id, sha1) DO UPDATE SET
	pickcode=excluded.pickcode,
	file_id=CASE WHEN excluded.file_id != '' THEN excluded.file_id ELSE account_cache_files.file_id END,
	file_name=CASE WHEN excluded.file_name != '' THEN excluded.file_name ELSE account_cache_files.file_name END,
	file_size=CASE WHEN excluded.file_size > 0 THEN excluded.file_size ELSE account_cache_files.file_size END,
	cache_cid=CASE WHEN excluded.cache_cid != '' THEN excluded.cache_cid ELSE account_cache_files.cache_cid END,
	last_played_at=excluded.last_played_at,
	play_count=account_cache_files.play_count + 1`,
		f.AccountKind, f.AccountID, strings.ToUpper(strings.TrimSpace(f.SHA1)), f.FileSize,
		strings.TrimSpace(f.FileName), strings.TrimSpace(f.PickCode), strings.TrimSpace(f.FileID),
		strings.TrimSpace(f.CacheCID), now, now)
	return err
}

func (s *Store) FindAccountCacheFile(accountKind string, accountID int64, sha1Hex string) (*model.AccountCacheFile, error) {
	var f model.AccountCacheFile
	err := s.db.QueryRow(`SELECT id,account_kind,account_id,sha1,file_size,file_name,pickcode,file_id,cache_cid,last_played_at,play_count,created_at
		FROM account_cache_files WHERE account_kind=? AND account_id=? AND sha1=? LIMIT 1`,
		accountKind, accountID, strings.ToUpper(strings.TrimSpace(sha1Hex))).
		Scan(&f.ID, &f.AccountKind, &f.AccountID, &f.SHA1, &f.FileSize, &f.FileName, &f.PickCode, &f.FileID, &f.CacheCID, &f.LastPlayedAt, &f.PlayCount, &f.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) TouchAccountCacheFile(id int64) {
	_, _ = s.db.Exec(`UPDATE account_cache_files SET last_played_at=?, play_count=play_count+1 WHERE id=?`, time.Now(), id)
}

func (s *Store) DeleteAccountCacheFile(id int64) error {
	_, err := s.db.Exec(`DELETE FROM account_cache_files WHERE id=?`, id)
	return err
}

// ListPeersHoldingSHA1 finds healthy P2P-enabled sub-accounts (excluding excludeSubID) that already have the file cached.
func (s *Store) ListPeersHoldingSHA1(sha1Hex string, excludeSubID int64, nowUnix int64) ([]model.AccountCacheFile, error) {
	rows, err := s.db.Query(`
SELECT c.id, c.account_kind, c.account_id, c.sha1, c.file_size, c.file_name, c.pickcode, c.file_id, c.cache_cid, c.last_played_at, c.play_count, c.created_at
FROM account_cache_files c
INNER JOIN sub_accounts sa ON c.account_kind = 'sub' AND sa.id = c.account_id
WHERE c.sha1 = ?
  AND c.account_id != ?
  AND c.pickcode != ''
  AND sa.enabled = 1
  AND sa.share_p2p = 1
  AND sa.health_status != 'expired'
  AND sa.cooldown_until <= ?
ORDER BY sa.hit_count ASC, c.last_played_at DESC
LIMIT 12`, strings.ToUpper(strings.TrimSpace(sha1Hex)), excludeSubID, nowUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AccountCacheFile, 0)
	for rows.Next() {
		var f model.AccountCacheFile
		if err := rows.Scan(&f.ID, &f.AccountKind, &f.AccountID, &f.SHA1, &f.FileSize, &f.FileName, &f.PickCode, &f.FileID, &f.CacheCID, &f.LastPlayedAt, &f.PlayCount, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListAccountCacheFilesForLRU returns cached files ordered oldest-played first for LRU eviction.
func (s *Store) ListAccountCacheFilesForLRU(accountKind string, accountID int64) ([]model.AccountCacheFile, error) {
	rows, err := s.db.Query(`SELECT id,account_kind,account_id,sha1,file_size,file_name,pickcode,file_id,cache_cid,last_played_at,play_count,created_at
		FROM account_cache_files WHERE account_kind=? AND account_id=? ORDER BY last_played_at ASC, id ASC`, accountKind, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AccountCacheFile, 0)
	for rows.Next() {
		var f model.AccountCacheFile
		if err := rows.Scan(&f.ID, &f.AccountKind, &f.AccountID, &f.SHA1, &f.FileSize, &f.FileName, &f.PickCode, &f.FileID, &f.CacheCID, &f.LastPlayedAt, &f.PlayCount, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) GetAccountCacheSummary(accountKind string, accountID int64) (int64, int64) {
	var cnt, totalBytes int64
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(file_size), 0) FROM account_cache_files WHERE account_kind=? AND account_id=?`, accountKind, accountID).
		Scan(&cnt, &totalBytes)
	return cnt, totalBytes
}

func (s *Store) ClearAccountCacheRecords(accountKind string, accountID int64) error {
	_, err := s.db.Exec(`DELETE FROM account_cache_files WHERE account_kind=? AND account_id=?`, accountKind, accountID)
	return err
}

func (s *Store) GetSkyProxyStats() *model.SkyProxyStats {
	st := &model.SkyProxyStats{}
	now := time.Now().Unix()
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sha1_pool WHERE sha1 != ''`).Scan(&st.SHA1PoolCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sub_accounts WHERE pool_role='worker' AND enabled=1`).Scan(&st.WorkerTotal)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sub_accounts WHERE pool_role='worker' AND enabled=1 AND health_status != 'expired' AND cooldown_until <= ?`, now).Scan(&st.WorkerHealthy)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sub_accounts WHERE pool_role='worker' AND enabled=1 AND cooldown_until > ?`, now).Scan(&st.WorkerCooldown)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sub_accounts WHERE pool_role='user' AND enabled=1`).Scan(&st.UserBoundCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sub_accounts WHERE pool_role='source' AND enabled=1`).Scan(&st.SourceExtraCount)
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(file_size), 0) FROM account_cache_files`).Scan(&st.CachedFilesTotal, &st.CachedBytesTotal)
	return st
}
