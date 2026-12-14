package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"skystrm/internal/model"
)

const inviteCols = `id,code_hash,code_tail,status,note,library_scope,library_ids_json,library_names_json,allow_pool_fallback,allow_main_direct,valid_days,expires_at,emby_user_id,username,registered_at,activities_json,created_at,updated_at`

func (s *Store) scanInvite(sc scanner) (*model.EmbyInvite, error) {
	var inv model.EmbyInvite
	var libIDsJSON, libNamesJSON, actJSON string
	var allowFb, allowMain int
	var expAt, regAt sql.NullTime
	err := sc.Scan(
		&inv.ID, &inv.CodeHash, &inv.CodeTail, &inv.Status, &inv.Note,
		&inv.LibraryScope, &libIDsJSON, &libNamesJSON, &allowFb, &allowMain, &inv.ValidDays,
		&expAt, &inv.EmbyUserID, &inv.Username, &regAt, &actJSON,
		&inv.CreatedAt, &inv.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	inv.AllowPoolFallback = allowFb == 1
	inv.AllowMainDirect = allowMain == 1
	if expAt.Valid {
		t := expAt.Time
		inv.ExpiresAt = &t
	}
	if regAt.Valid {
		t := regAt.Time
		inv.RegisteredAt = &t
	}
	_ = json.Unmarshal([]byte(libIDsJSON), &inv.LibraryIDs)
	_ = json.Unmarshal([]byte(libNamesJSON), &inv.LibraryNames)
	_ = json.Unmarshal([]byte(actJSON), &inv.Activities)
	if inv.LibraryIDs == nil {
		inv.LibraryIDs = []string{}
	}
	if inv.LibraryNames == nil {
		inv.LibraryNames = []string{}
	}
	if inv.Activities == nil {
		inv.Activities = []model.InviteActivity{}
	}
	return &inv, nil
}

func (s *Store) CreateEmbyInvite(inv *model.EmbyInvite) error {
	if inv.Status == "" {
		inv.Status = "unused"
	}
	if inv.LibraryScope == "" {
		inv.LibraryScope = "all"
	}
	libIDsB, _ := json.Marshal(inv.LibraryIDs)
	libNamesB, _ := json.Marshal(inv.LibraryNames)
	actB, _ := json.Marshal(inv.Activities)
	now := time.Now()
	var expVal any
	if inv.ExpiresAt != nil {
		expVal = *inv.ExpiresAt
	}
	res, err := s.db.Exec(`INSERT INTO emby_invites (
		code_hash,code_tail,status,note,library_scope,library_ids_json,library_names_json,
		allow_pool_fallback,allow_main_direct,valid_days,expires_at,emby_user_id,username,activities_json,created_at,updated_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		inv.CodeHash, inv.CodeTail, inv.Status, strings.TrimSpace(inv.Note),
		inv.LibraryScope, string(libIDsB), string(libNamesB),
		boolToInt(inv.AllowPoolFallback), boolToInt(inv.AllowMainDirect), inv.ValidDays, expVal,
		inv.EmbyUserID, inv.Username, string(actB), now, now)
	if err != nil {
		return err
	}
	inv.ID, _ = res.LastInsertId()
	inv.CreatedAt = now
	inv.UpdatedAt = now
	return nil
}

// ListEmbyInvites returns invites enriched with each user's current 115 drive binding status.
func (s *Store) ListEmbyInvites(includeHistory bool) ([]model.EmbyInvite, error) {
	where := " WHERE status IN ('unused','active')"
	if includeHistory {
		where = ""
	}
	rows, err := s.db.Query(`SELECT ` + inviteCols + ` FROM emby_invites` + where + ` ORDER BY CASE status WHEN 'active' THEN 0 WHEN 'unused' THEN 1 ELSE 2 END, id DESC LIMIT 300`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.EmbyInvite, 0)
	for rows.Next() {
		inv, err := s.scanInvite(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *inv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	for i := range list {
		if list[i].EmbyUserID == "" {
			list[i].BoundDriveText = "未绑定"
			continue
		}
		eu, err := s.GetEmbyUserByEmbyID(list[i].EmbyUserID)
		if err == nil && eu != nil {
			list[i].AllowMainDirect = eu.AllowMainDirect
			list[i].AllowPoolFallback = eu.AllowPoolFallback
		}
		if err != nil || eu.SubAccountID == 0 {
			if eu != nil && eu.AllowMainDirect {
				list[i].BoundDriveText = "允许直连 115 主号"
			} else if eu != nil && eu.AllowPoolFallback {
				list[i].BoundDriveText = "未绑定 (走公共小号池)"
			} else {
				list[i].BoundDriveText = "未绑定"
			}
			continue
		}
		list[i].BoundSubID = eu.SubAccountID
		if sub, serr := s.GetSubAccount(eu.SubAccountID); serr == nil {
			stateText := "已就绪"
			if sub.HealthStatus == "expired" {
				stateText = "凭据已失效"
			} else if sub.CooldownUntil > time.Now().Unix() {
				stateText = "冷却中"
			}
			list[i].BoundDriveText = "115 (" + sub.Nickname + ") · " + stateText
		} else {
			list[i].BoundDriveText = "115 · 已就绪"
		}
	}
	return list, nil
}

func (s *Store) GetEmbyInvite(id int64) (*model.EmbyInvite, error) {
	row := s.db.QueryRow(`SELECT `+inviteCols+` FROM emby_invites WHERE id=?`, id)
	return s.scanInvite(row)
}

func (s *Store) FindEmbyInviteByHash(codeHash string) (*model.EmbyInvite, error) {
	row := s.db.QueryRow(`SELECT `+inviteCols+` FROM emby_invites WHERE code_hash=? LIMIT 1`, codeHash)
	return s.scanInvite(row)
}

func (s *Store) FindActiveInviteByEmbyUserID(embyUserID string) (*model.EmbyInvite, error) {
	row := s.db.QueryRow(`SELECT `+inviteCols+` FROM emby_invites WHERE emby_user_id=? AND status='active' ORDER BY id DESC LIMIT 1`, strings.TrimSpace(embyUserID))
	return s.scanInvite(row)
}

// ClaimEmbyInvite atomically transitions an 'unused' invite to 'active' and links the new Emby user.
func (s *Store) ClaimEmbyInvite(id int64, embyUserID, username, actionMsg string) (bool, error) {
	inv, err := s.GetEmbyInvite(id)
	if err != nil {
		return false, err
	}
	now := time.Now()
	acts := prependActivity(inv.Activities, actionMsg, now)
	actB, _ := json.Marshal(acts)
	res, err := s.db.Exec(`UPDATE emby_invites SET status='active', emby_user_id=?, username=?, registered_at=?, activities_json=?, updated_at=? WHERE id=? AND status='unused'`,
		strings.TrimSpace(embyUserID), strings.TrimSpace(username), now, string(actB), now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) AppendInviteActivityByEmbyUID(embyUserID, actionMsg string) {
	inv, err := s.FindActiveInviteByEmbyUserID(embyUserID)
	if err != nil || inv == nil {
		return
	}
	now := time.Now()
	acts := prependActivity(inv.Activities, actionMsg, now)
	actB, _ := json.Marshal(acts)
	_, _ = s.db.Exec(`UPDATE emby_invites SET activities_json=?, updated_at=? WHERE id=?`, string(actB), now, inv.ID)
}

func (s *Store) RenewEmbyInvite(id int64, addDays int, makePermanent bool) (*model.EmbyInvite, error) {
	inv, err := s.GetEmbyInvite(id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var expVal any
	action := ""
	if makePermanent {
		inv.ValidDays = 0
		inv.ExpiresAt = nil
		expVal = nil
		action = "管理员已转为永久有效"
	} else {
		if addDays <= 0 {
			addDays = 7
		}
		base := now
		if inv.ExpiresAt != nil && inv.ExpiresAt.After(now) {
			base = *inv.ExpiresAt
		}
		next := base.Add(time.Duration(addDays) * 24 * time.Hour)
		inv.ExpiresAt = &next
		if inv.ValidDays > 0 {
			inv.ValidDays += addDays
		} else {
			inv.ValidDays = addDays
		}
		expVal = next
		action = "管理员已续期 +" + itoa(addDays) + " 天"
	}
	acts := prependActivity(inv.Activities, action, now)
	inv.Activities = acts
	actB, _ := json.Marshal(acts)
	_, err = s.db.Exec(`UPDATE emby_invites SET valid_days=?, expires_at=?, activities_json=?, updated_at=? WHERE id=?`,
		inv.ValidDays, expVal, string(actB), now, inv.ID)
	if err != nil {
		return nil, err
	}
	inv.UpdatedAt = now
	return inv, nil
}

func (s *Store) MarkEmbyInviteStatus(id int64, status, actionMsg string) error {
	inv, err := s.GetEmbyInvite(id)
	if err != nil {
		return err
	}
	now := time.Now()
	acts := prependActivity(inv.Activities, actionMsg, now)
	actB, _ := json.Marshal(acts)
	_, err = s.db.Exec(`UPDATE emby_invites SET status=?, activities_json=?, updated_at=? WHERE id=?`,
		status, string(actB), now, id)
	return err
}

func (s *Store) DeleteEmbyInvite(id int64) error {
	_, err := s.db.Exec(`DELETE FROM emby_invites WHERE id=?`, id)
	return err
}

func (s *Store) ListExpiredEmbyInvites(now time.Time) ([]model.EmbyInvite, error) {
	rows, err := s.db.Query(`SELECT `+inviteCols+` FROM emby_invites WHERE status IN ('unused','active') AND expires_at IS NOT NULL AND expires_at <= ?`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.EmbyInvite, 0)
	for rows.Next() {
		inv, err := s.scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

func (s *Store) ListNonInviteEmbyUsers(keyword string) ([]model.EmbyUser, error) {
	where := ` WHERE u.emby_user_id NOT IN (SELECT emby_user_id FROM emby_invites WHERE status='active' AND emby_user_id != '')`
	var args []any
	if kw := strings.TrimSpace(keyword); kw != "" {
		where += ` AND (u.username LIKE ? OR u.emby_user_id LIKE ?)`
		like := "%" + kw + "%"
		args = append(args, like, like)
	}
	rows, err := s.db.Query(`
SELECT u.id, u.emby_user_id, u.username, u.sub_account_id, COALESCE(sa.nickname, ''), COALESCE(sa.pool_role, ''), u.allow_pool_fallback, u.allow_main_direct, u.last_worker_id, u.is_admin, u.last_activity_at, u.updated_at
FROM emby_users u
LEFT JOIN sub_accounts sa ON sa.id = u.sub_account_id`+where+`
ORDER BY u.is_admin DESC, u.username ASC LIMIT 300`, args...)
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
	return items, rows.Err()
}

func (s *Store) DeleteEmbyUserByEmbyID(embyUserID string) error {
	_, err := s.db.Exec(`DELETE FROM emby_users WHERE emby_user_id=?`, strings.TrimSpace(embyUserID))
	return err
}

func prependActivity(existing []model.InviteActivity, action string, t time.Time) []model.InviteActivity {
	if strings.TrimSpace(action) == "" {
		return existing
	}
	out := make([]model.InviteActivity, 0, len(existing)+1)
	out = append(out, model.InviteActivity{
		Action: action,
		Time:   t.Format("2006/1/2 15:04:05"),
	})
	for i := 0; i < len(existing) && i < 9; i++ {
		out = append(out, existing[i])
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
