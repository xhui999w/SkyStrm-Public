package store

import (
	"strings"
	"time"

	"skystrm/internal/model"
)

// --- 115 Sub Accounts (双轨小号池: worker公共负载均衡池 / user观众自绑 / source额外源盘) ---

const subAccountCols = `id,type,nickname,account_uid,cookie_type,cookie,access_token,refresh_token,user_agent,rate_limit_qps,enabled,
pool_role,owner_emby_user_id,share_p2p,is_vip,vip_expire,cache_cid,max_concurrency,max_cache_gb,max_cache_files,recycle_password,health_status,cooldown_until,last_error,hit_count,created_at,updated_at`

func (s *Store) scanSubAccount(sc scanner) (*model.SubAccount, error) {
	var a model.SubAccount
	var en, p2p, vip int
	err := sc.Scan(
		&a.ID, &a.Type, &a.Nickname, &a.AccountUID, &a.CookieType,
		&a.Cookie, &a.AccessToken, &a.RefreshToken, &a.UserAgent, &a.RateLimitQPS, &en,
		&a.PoolRole, &a.OwnerEmbyUserID, &p2p, &vip, &a.VIPExpire, &a.CacheCID, &a.MaxConcurrency,
		&a.MaxCacheGB, &a.MaxCacheFiles, &a.RecyclePassword,
		&a.HealthStatus, &a.CooldownUntil, &a.LastError, &a.HitCount,
		&a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	a.Enabled = en == 1
	a.ShareP2P = p2p == 1
	a.IsVIP = vip == 1
	a.Cookie = s.decryptSecret(a.Cookie)
	a.AccessToken = s.decryptSecret(a.AccessToken)
	a.RefreshToken = s.decryptSecret(a.RefreshToken)
	a.RecyclePassword = s.decryptSecret(a.RecyclePassword)
	if a.PoolRole == "" {
		a.PoolRole = "worker"
	}
	if a.HealthStatus == "" {
		a.HealthStatus = "healthy"
	}
	if a.MaxConcurrency <= 0 {
		a.MaxConcurrency = 3
	}
	return &a, nil
}

func (s *Store) QuerySubAccounts(nickname, role string, page, pageSize int) (*model.SubAccountPage, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var conds []string
	var args []any
	if kw := strings.TrimSpace(nickname); kw != "" {
		conds = append(conds, "(nickname LIKE ? OR account_uid LIKE ? OR owner_emby_user_id LIKE ?)")
		like := "%" + kw + "%"
		args = append(args, like, like, like)
	}
	if r := strings.TrimSpace(role); r != "" && r != "all" {
		conds = append(conds, "pool_role = ?")
		args = append(args, r)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sub_accounts"+where, args...).Scan(&total); err != nil {
		return nil, err
	}

	offset := (page - 1) * pageSize
	qArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(`SELECT `+subAccountCols+` FROM sub_accounts`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]model.SubAccount, 0)
	for rows.Next() {
		a, err := s.scanSubAccount(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Must close rows BEFORE issuing secondary queries because SQLite uses SetMaxOpenConns(1).
	_ = rows.Close()

	for i := range items {
		cnt, bytes := s.GetAccountCacheSummary("sub", items[i].ID)
		items[i].CacheFileCount = cnt
		items[i].CacheTotalBytes = bytes
	}
	return &model.SubAccountPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Store) ListAllSubAccounts() ([]model.SubAccount, error) {
	p, err := s.QuerySubAccounts("", "", 1, 200)
	if err != nil {
		return nil, err
	}
	return p.Items, nil
}

func (s *Store) ListSubAccountsByRole(role string) ([]model.SubAccount, error) {
	rows, err := s.db.Query(`SELECT `+subAccountCols+` FROM sub_accounts WHERE enabled=1 AND pool_role=? ORDER BY hit_count ASC, id ASC`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.SubAccount, 0)
	for rows.Next() {
		a, err := s.scanSubAccount(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *a)
	}
	return items, rows.Err()
}

func (s *Store) GetSubAccount(id int64) (*model.SubAccount, error) {
	row := s.db.QueryRow(`SELECT `+subAccountCols+` FROM sub_accounts WHERE id=?`, id)
	a, err := s.scanSubAccount(row)
	if err != nil {
		return nil, err
	}
	a.CacheFileCount, a.CacheTotalBytes = s.GetAccountCacheSummary("sub", a.ID)
	return a, nil
}

func (s *Store) FindSubAccountByOwner(embyUserID string) (*model.SubAccount, error) {
	row := s.db.QueryRow(`SELECT `+subAccountCols+` FROM sub_accounts WHERE owner_emby_user_id=? AND pool_role='user' ORDER BY id DESC LIMIT 1`, strings.TrimSpace(embyUserID))
	a, err := s.scanSubAccount(row)
	if err != nil {
		return nil, err
	}
	a.CacheFileCount, a.CacheTotalBytes = s.GetAccountCacheSummary("sub", a.ID)
	return a, nil
}

func (s *Store) SaveSubAccount(a *model.SubAccount) error {
	if a.Type == "" {
		a.Type = "cookie"
	}
	if a.CookieType == "" {
		a.CookieType = "wechatmini"
	}
	if a.RateLimitQPS <= 0 {
		a.RateLimitQPS = 2.0
	}
	if a.UserAgent == "" {
		a.UserAgent = DefaultUAForCookieType(a.CookieType)
	}
	if a.PoolRole == "" {
		a.PoolRole = "worker"
	}
	if a.MaxConcurrency <= 0 {
		a.MaxConcurrency = 3
	}
	if a.MaxCacheGB < 0 {
		a.MaxCacheGB = 500
	}
	if a.MaxCacheFiles < 0 {
		a.MaxCacheFiles = 500
	}
	if a.HealthStatus == "" {
		a.HealthStatus = "healthy"
	}

	encCK := s.encryptSecret(a.Cookie)
	encAT := s.encryptSecret(a.AccessToken)
	encRT := s.encryptSecret(a.RefreshToken)
	encRP := s.encryptSecret(a.RecyclePassword)

	now := time.Now()
	if a.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO sub_accounts (
			type,nickname,account_uid,cookie_type,cookie,access_token,refresh_token,user_agent,rate_limit_qps,enabled,
			pool_role,owner_emby_user_id,share_p2p,is_vip,vip_expire,cache_cid,max_concurrency,max_cache_gb,max_cache_files,recycle_password,health_status,cooldown_until,last_error,hit_count,created_at,updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.Type, strings.TrimSpace(a.Nickname), strings.TrimSpace(a.AccountUID), a.CookieType,
			encCK, encAT, encRT, a.UserAgent, a.RateLimitQPS, boolToInt(a.Enabled),
			a.PoolRole, strings.TrimSpace(a.OwnerEmbyUserID), boolToInt(a.ShareP2P), boolToInt(a.IsVIP), a.VIPExpire, strings.TrimSpace(a.CacheCID),
			a.MaxConcurrency, a.MaxCacheGB, a.MaxCacheFiles, encRP, a.HealthStatus, a.CooldownUntil, a.LastError, a.HitCount, now, now)
		if err != nil {
			return err
		}
		a.ID, _ = res.LastInsertId()
		a.CreatedAt = now
		a.UpdatedAt = now
		return nil
	}
	_, err := s.db.Exec(`UPDATE sub_accounts SET
		type=?,nickname=?,account_uid=?,cookie_type=?,cookie=?,access_token=?,refresh_token=?,user_agent=?,rate_limit_qps=?,enabled=?,
		pool_role=?,owner_emby_user_id=?,share_p2p=?,is_vip=?,vip_expire=?,cache_cid=?,max_concurrency=?,max_cache_gb=?,max_cache_files=?,recycle_password=?,health_status=?,cooldown_until=?,last_error=?,updated_at=?
		WHERE id=?`,
		a.Type, strings.TrimSpace(a.Nickname), strings.TrimSpace(a.AccountUID), a.CookieType,
		encCK, encAT, encRT, a.UserAgent, a.RateLimitQPS, boolToInt(a.Enabled),
		a.PoolRole, strings.TrimSpace(a.OwnerEmbyUserID), boolToInt(a.ShareP2P), boolToInt(a.IsVIP), a.VIPExpire, strings.TrimSpace(a.CacheCID),
		a.MaxConcurrency, a.MaxCacheGB, a.MaxCacheFiles, encRP, a.HealthStatus, a.CooldownUntil, a.LastError, now, a.ID)
	a.UpdatedAt = now
	return err
}

func (s *Store) UpdateSubAccountVIP(id int64, isVIP bool, vipExpire int64) error {
	_, err := s.db.Exec(`UPDATE sub_accounts SET is_vip=?, vip_expire=?, updated_at=? WHERE id=?`,
		boolToInt(isVIP), vipExpire, time.Now(), id)
	return err
}

// ListPoolEligibleSubAccounts returns enabled worker accounts plus (when includeUserVIP is true)
// viewer-bound 115 VIP accounts that are allowed to participate in load balancing. Non-VIP user accounts are never included.
func (s *Store) ListPoolEligibleSubAccounts(includeUserVIP bool) ([]model.SubAccount, error) {
	q := `SELECT ` + subAccountCols + ` FROM sub_accounts WHERE enabled=1 AND pool_role='worker' ORDER BY hit_count ASC, id ASC`
	if includeUserVIP {
		q = `SELECT ` + subAccountCols + ` FROM sub_accounts WHERE enabled=1 AND (pool_role='worker' OR (pool_role='user' AND is_vip=1 AND share_p2p=1)) ORDER BY hit_count ASC, id ASC`
	}
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.SubAccount
	for rows.Next() {
		a, err := s.scanSubAccount(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *a)
	}
	return list, rows.Err()
}

func (s *Store) UpdateSubAccountHealth(id int64, status string, cooldownUntil int64, lastErr string) error {
	_, err := s.db.Exec(`UPDATE sub_accounts SET health_status=?, cooldown_until=?, last_error=?, updated_at=? WHERE id=?`,
		status, cooldownUntil, lastErr, time.Now(), id)
	return err
}

func (s *Store) UpdateSubAccountCacheCID(id int64, cacheCID string) error {
	_, err := s.db.Exec(`UPDATE sub_accounts SET cache_cid=?, updated_at=? WHERE id=?`, cacheCID, time.Now(), id)
	return err
}

func (s *Store) IncrementSubAccountHit(id int64) {
	_, _ = s.db.Exec(`UPDATE sub_accounts SET hit_count = hit_count + 1 WHERE id=?`, id)
}

func (s *Store) BatchDeleteSubAccounts(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	inClause := strings.Join(placeholders, ",")
	_, _ = s.db.Exec("UPDATE emby_users SET sub_account_id=0 WHERE sub_account_id IN ("+inClause+")", args...)
	_, _ = s.db.Exec("UPDATE emby_users SET last_worker_id=0 WHERE last_worker_id IN ("+inClause+")", args...)
	_, _ = s.db.Exec("DELETE FROM account_cache_files WHERE account_kind='sub' AND account_id IN ("+inClause+")", args...)
	_, err := s.db.Exec("DELETE FROM sub_accounts WHERE id IN ("+inClause+")", args...)
	return err
}

func DefaultUAForCookieType(ct string) string {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "android", "115android", "harmony":
		return "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 115disk/34.0.0"
	case "ios", "115ios":
		return "Mozilla/5.0 (iPhone; CPU iPhone OS 17_6 like Mac OS X) AppleWebKit/605.1.15 115disk/34.0.0"
	case "115ipad", "ipad":
		return "Mozilla/5.0 (iPad; CPU OS 17_6 like Mac OS X) AppleWebKit/605.1.15 115ipad/34.0.0"
	case "qandroid":
		return "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 115manage/34.0.0"
	case "tv", "appletv":
		return "Mozilla/5.0 (Linux; Android 12; SHIELD Android TV) AppleWebKit/537.36 115tv/3.0.0"
	case "alipaymini":
		return "Mozilla/5.0 (Linux; Android 14) AlipayClient 115mini"
	case "wechatmini":
		return "Mozilla/5.0 (Linux; Android 14) MicroMessenger 115mini"
	case "mac", "macos":
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) 115Browser/27.0.0 Safari/537.36"
	case "linux":
		return "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) 115Browser/27.0.0 Safari/537.36"
	case "windows":
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) 115Browser/27.0.0 Safari/537.36"
	default:
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"
	}
}

// --- Emby Users (小号绑定 + 降级策略 + 会话粘滞) ---

func (s *Store) QueryEmbyUsers(keyword string, page, pageSize int) (*model.EmbyUserPage, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 200 {
		pageSize = 200
	}

	where := ""
	var args []any
	if kw := strings.TrimSpace(keyword); kw != "" {
		where = " WHERE u.username LIKE ? OR u.emby_user_id LIKE ?"
		like := "%" + kw + "%"
		args = append(args, like, like)
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM emby_users u"+where, args...).Scan(&total); err != nil {
		return nil, err
	}

	offset := (page - 1) * pageSize
	qArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(`
SELECT u.id, u.emby_user_id, u.username, u.sub_account_id, COALESCE(sa.nickname, ''), COALESCE(sa.pool_role, ''), u.allow_pool_fallback, u.allow_main_direct, u.last_worker_id, u.is_admin, u.last_activity_at, u.updated_at
FROM emby_users u
LEFT JOIN sub_accounts sa ON sa.id = u.sub_account_id`+where+`
ORDER BY u.username ASC, u.id DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]model.EmbyUser, 0)
	for rows.Next() {
		var u model.EmbyUser
		var isAdm, allowFb, allowMain int
		if err := rows.Scan(&u.ID, &u.EmbyUserID, &u.Username, &u.SubAccountID, &u.SubAccountName, &u.SubPoolRole, &allowFb, &allowMain, &u.LastWorkerID, &isAdm, &u.LastActivityAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.IsAdmin = isAdm == 1
		u.AllowPoolFallback = allowFb == 1
		u.AllowMainDirect = allowMain == 1
		items = append(items, u)
	}
	return &model.EmbyUserPage{Items: items, Total: total, Page: page, PageSize: pageSize}, rows.Err()
}

func (s *Store) UpsertEmbyUser(u *model.EmbyUser) error {
	now := time.Now()
	_, err := s.db.Exec(`
INSERT INTO emby_users (emby_user_id, username, sub_account_id, allow_pool_fallback, allow_main_direct, is_admin, last_activity_at, updated_at)
VALUES (?,?,?,?,?,?,?,?)
ON CONFLICT(emby_user_id) DO UPDATE SET
	username=excluded.username,
	is_admin=excluded.is_admin,
	last_activity_at=CASE WHEN excluded.last_activity_at != '' THEN excluded.last_activity_at ELSE emby_users.last_activity_at END,
	updated_at=excluded.updated_at`,
		strings.TrimSpace(u.EmbyUserID), strings.TrimSpace(u.Username), u.SubAccountID, boolToInt(u.AllowPoolFallback), boolToInt(u.AllowMainDirect), boolToInt(u.IsAdmin), u.LastActivityAt, now)
	return err
}

func (s *Store) BindEmbyUserSubAccount(embyUserID string, subAccountID int64) error {
	_, err := s.db.Exec(`UPDATE emby_users SET sub_account_id=?, updated_at=? WHERE emby_user_id=?`, subAccountID, time.Now(), embyUserID)
	return err
}

func (s *Store) SetEmbyUserPoolFallback(embyUserID string, allow bool) error {
	_, err := s.db.Exec(`UPDATE emby_users SET allow_pool_fallback=?, updated_at=? WHERE emby_user_id=?`, boolToInt(allow), time.Now(), embyUserID)
	return err
}

func (s *Store) SetEmbyUserMainDirect(embyUserID string, allow bool) error {
	_, err := s.db.Exec(`UPDATE emby_users SET allow_main_direct=?, updated_at=? WHERE emby_user_id=?`, boolToInt(allow), time.Now(), embyUserID)
	return err
}

func (s *Store) SetEmbyUserLastWorker(embyUserID string, workerID int64) {
	if strings.TrimSpace(embyUserID) == "" || workerID <= 0 {
		return
	}
	_, _ = s.db.Exec(`UPDATE emby_users SET last_worker_id=? WHERE emby_user_id=?`, workerID, embyUserID)
}

func (s *Store) GetEmbyUserByEmbyID(embyUserID string) (*model.EmbyUser, error) {
	var u model.EmbyUser
	var isAdm, allowFb, allowMain int
	err := s.db.QueryRow(`
SELECT u.id, u.emby_user_id, u.username, u.sub_account_id, COALESCE(sa.nickname, ''), COALESCE(sa.pool_role, ''), u.allow_pool_fallback, u.allow_main_direct, u.last_worker_id, u.is_admin, u.last_activity_at, u.updated_at
FROM emby_users u
LEFT JOIN sub_accounts sa ON sa.id = u.sub_account_id
WHERE u.emby_user_id=?`, embyUserID).
		Scan(&u.ID, &u.EmbyUserID, &u.Username, &u.SubAccountID, &u.SubAccountName, &u.SubPoolRole, &allowFb, &allowMain, &u.LastWorkerID, &isAdm, &u.LastActivityAt, &u.UpdatedAt)
	if err != nil {
		return nil, err
	}
	u.IsAdmin = isAdm == 1
	u.AllowPoolFallback = allowFb == 1
	u.AllowMainDirect = allowMain == 1
	return &u, nil
}

func (s *Store) DeleteEmbyUser(id int64) error {
	_, err := s.db.Exec(`DELETE FROM emby_users WHERE id=?`, id)
	return err
}
