package store

import (
	"database/sql"
	"net/url"
	"strings"
	"time"

	"skystrm/internal/model"
)

const ptSchema = `
CREATE TABLE IF NOT EXISTS pt_sites (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	domain TEXT NOT NULL UNIQUE,
	base_url TEXT NOT NULL,
	site_type TEXT NOT NULL DEFAULT 'nexusphp',
	cookie TEXT NOT NULL DEFAULT '',
	api_key TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	passkey TEXT NOT NULL DEFAULT '',
	checkin_enabled INTEGER NOT NULL DEFAULT 1,
	checkin_path TEXT NOT NULL DEFAULT '/attendance.php',
	login_enabled INTEGER NOT NULL DEFAULT 1,
	search_enabled INTEGER NOT NULL DEFAULT 1,
	search_path TEXT NOT NULL DEFAULT '/torrents.php',
	only_free INTEGER NOT NULL DEFAULT 0,
	use_proxy INTEGER NOT NULL DEFAULT 0,
	min_seed_hours INTEGER NOT NULL DEFAULT 24,
	priority INTEGER NOT NULL DEFAULT 10,
	enabled INTEGER NOT NULL DEFAULT 1,
	last_checkin_at DATETIME,
	last_checkin_status TEXT NOT NULL DEFAULT '',
	last_checkin_msg TEXT NOT NULL DEFAULT '',
	checkin_fail_count INTEGER NOT NULL DEFAULT 0,
	last_login_at DATETIME,
	last_login_status TEXT NOT NULL DEFAULT '',
	last_login_msg TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pt_config (
	id INTEGER PRIMARY KEY CHECK(id=1),
	cookiecloud_url TEXT NOT NULL DEFAULT 'http://192.168.1.100:8088',
	cookiecloud_uuid TEXT NOT NULL DEFAULT '',
	cookiecloud_password TEXT NOT NULL DEFAULT '',
	cookiecloud_auto_sync INTEGER NOT NULL DEFAULT 0,
	cookiecloud_interval_min INTEGER NOT NULL DEFAULT 360,
	last_cookie_sync_at DATETIME,
	last_cookie_sync_msg TEXT NOT NULL DEFAULT '',
	checkin_cron_enabled INTEGER NOT NULL DEFAULT 1,
	checkin_time TEXT NOT NULL DEFAULT '08:15',
	checkin_random_minutes INTEGER NOT NULL DEFAULT 60,
	checkin_auto_pause_failures INTEGER NOT NULL DEFAULT 2,
	qb_url TEXT NOT NULL DEFAULT 'http://192.168.1.100:8091',
	qb_username TEXT NOT NULL DEFAULT 'admin',
	qb_password TEXT NOT NULL DEFAULT '',
	qb_category TEXT NOT NULL DEFAULT 'skystrm',
	qb_save_path TEXT NOT NULL DEFAULT '/downloads',
	qb_local_path_prefix TEXT NOT NULL DEFAULT '/downloads',
	sky_local_path_prefix TEXT NOT NULL DEFAULT '/downloads',
	tr_enabled INTEGER NOT NULL DEFAULT 0,
	tr_url TEXT NOT NULL DEFAULT 'http://192.168.1.100:9091',
	tr_username TEXT NOT NULL DEFAULT '',
	tr_password TEXT NOT NULL DEFAULT '',
	tr_save_path TEXT NOT NULL DEFAULT '/downloads',
	tr_labels TEXT NOT NULL DEFAULT 'skystrm',
	auto_transfer_to_tr INTEGER NOT NULL DEFAULT 0,
	auto_upload_enabled INTEGER NOT NULL DEFAULT 1,
	poll_interval_sec INTEGER NOT NULL DEFAULT 60,
	upload_account_id INTEGER NOT NULL DEFAULT 1,
	upload_target_cid TEXT NOT NULL DEFAULT '',
	upload_target_path TEXT NOT NULL DEFAULT '',
	auto_organize_after_upload INTEGER NOT NULL DEFAULT 1,
	default_min_seed_hours INTEGER NOT NULL DEFAULT 24,
	auto_delete_after_seed INTEGER NOT NULL DEFAULT 0,
	delete_torrent_files INTEGER NOT NULL DEFAULT 1,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO pt_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS pt_download_jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	site_id INTEGER NOT NULL DEFAULT 0,
	site_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	torrent_hash TEXT NOT NULL DEFAULT '',
	download_url TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	save_path TEXT NOT NULL DEFAULT '',
	local_path TEXT NOT NULL DEFAULT '',
	target_cid TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'queued',
	progress REAL NOT NULL DEFAULT 0,
	upload_progress REAL NOT NULL DEFAULT 0,
	uploaded_files INTEGER NOT NULL DEFAULT 0,
	rapid_uploaded INTEGER NOT NULL DEFAULT 0,
	min_seed_hours INTEGER NOT NULL DEFAULT 24,
	seeding_seconds INTEGER NOT NULL DEFAULT 0,
	downloaded_at DATETIME,
	uploaded_at DATETIME,
	cleaned_at DATETIME,
	organized INTEGER NOT NULL DEFAULT 0,
	seeding_client TEXT NOT NULL DEFAULT 'qb',
	tr_transfer_status TEXT NOT NULL DEFAULT '',
	tr_transfer_msg TEXT NOT NULL DEFAULT '',
	tr_transferred_at DATETIME,
	error_msg TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_pt_jobs_status ON pt_download_jobs(status, updated_at);
CREATE INDEX IF NOT EXISTS idx_pt_jobs_hash ON pt_download_jobs(torrent_hash);

CREATE TABLE IF NOT EXISTS pt_checkin_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	site_id INTEGER NOT NULL DEFAULT 0,
	site_name TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_pt_checkin_logs_time ON pt_checkin_logs(created_at DESC);
`

func NormalizePTDomain(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
		return strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	}
	return strings.ToLower(strings.TrimPrefix(strings.Trim(raw, "/ "), "www."))
}

func (s *Store) GetPTConfig() (*model.PTConfig, error) {
	var c model.PTConfig
	var ccAuto, chkCron, trEnabled, autoTransferTR, autoUp, rapidOnly, autoOrg, autoDel, delFiles int
	var lastCCSync sql.NullTime
	err := s.db.QueryRow(`
SELECT id, cookiecloud_url, cookiecloud_uuid, cookiecloud_password, cookiecloud_auto_sync, cookiecloud_interval_min,
       last_cookie_sync_at, last_cookie_sync_msg, checkin_cron_enabled, checkin_time, checkin_random_minutes, checkin_auto_pause_failures,
       qb_url, qb_username, qb_password, qb_category, qb_save_path, qb_local_path_prefix, sky_local_path_prefix,
       tr_enabled, tr_url, tr_username, tr_password, tr_save_path, tr_labels, auto_transfer_to_tr,
       auto_upload_enabled, rapid_only_upload, rapid_retry_interval_hours, rapid_max_wait_hours,
       poll_interval_sec, upload_account_id, upload_target_cid, upload_target_path, auto_organize_after_upload,
       default_min_seed_hours, auto_delete_after_seed, delete_torrent_files, updated_at
FROM pt_config WHERE id=1`).Scan(
		&c.ID, &c.CookieCloudURL, &c.CookieCloudUUID, &c.CookieCloudPassword, &ccAuto, &c.CookieCloudIntervalMin,
		&lastCCSync, &c.LastCookieSyncMsg, &chkCron, &c.CheckinTime, &c.CheckinRandomMinutes, &c.CheckinAutoPauseFailures,
		&c.QBURL, &c.QBUsername, &c.QBPassword, &c.QBCategory, &c.QBSavePath, &c.QBLocalPathPrefix, &c.SkyLocalPathPrefix,
		&trEnabled, &c.TRURL, &c.TRUsername, &c.TRPassword, &c.TRSavePath, &c.TRLabels, &autoTransferTR,
		&autoUp, &rapidOnly, &c.RapidRetryIntervalHours, &c.RapidMaxWaitHours,
		&c.PollIntervalSec, &c.UploadAccountID, &c.UploadTargetCID, &c.UploadTargetPath, &autoOrg,
		&c.DefaultMinSeedHours, &autoDel, &delFiles, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	c.CookieCloudPassword = s.decryptSecret(c.CookieCloudPassword)
	c.QBPassword = s.decryptSecret(c.QBPassword)
	c.TRPassword = s.decryptSecret(c.TRPassword)
	c.HasCookieCloudPassword = strings.TrimSpace(c.CookieCloudPassword) != ""
	c.HasQBPassword = strings.TrimSpace(c.QBPassword) != ""
	c.HasTRPassword = strings.TrimSpace(c.TRPassword) != ""
	c.CookieCloudAutoSync = ccAuto == 1
	c.CheckinCronEnabled = chkCron == 1
	c.TREnabled = trEnabled == 1
	c.AutoTransferToTR = autoTransferTR == 1
	c.AutoUploadEnabled = autoUp == 1
	c.RapidOnlyUpload = rapidOnly == 1
	if c.RapidRetryIntervalHours <= 0 {
		c.RapidRetryIntervalHours = 2
	}
	if c.RapidMaxWaitHours < 0 {
		c.RapidMaxWaitHours = 0
	}
	c.AutoOrganizeAfterUpload = autoOrg == 1
	c.AutoDeleteAfterSeed = autoDel == 1
	c.DeleteTorrentFiles = delFiles == 1
	if lastCCSync.Valid {
		t := lastCCSync.Time
		c.LastCookieSyncAt = &t
	}
	if c.CookieCloudIntervalMin <= 0 {
		c.CookieCloudIntervalMin = 360
	}
	if c.PollIntervalSec < 15 {
		c.PollIntervalSec = 60
	}
	if c.UploadAccountID <= 0 {
		c.UploadAccountID = 1
	}
	if strings.TrimSpace(c.CheckinTime) == "" {
		c.CheckinTime = "08:15"
	}
	return &c, nil
}

func (s *Store) SavePTConfig(c *model.PTConfig) error {
	existing, _ := s.GetPTConfig()
	ccPwd := strings.TrimSpace(c.CookieCloudPassword)
	if ccPwd == "" && existing != nil {
		ccPwd = existing.CookieCloudPassword
	}
	qbPwd := strings.TrimSpace(c.QBPassword)
	if qbPwd == "" && existing != nil {
		qbPwd = existing.QBPassword
	}
	trPwd := strings.TrimSpace(c.TRPassword)
	if trPwd == "" && existing != nil {
		trPwd = existing.TRPassword
	}
	if c.CookieCloudIntervalMin <= 0 {
		c.CookieCloudIntervalMin = 360
	}
	if c.PollIntervalSec < 15 {
		c.PollIntervalSec = 60
	}
	if c.UploadAccountID <= 0 {
		c.UploadAccountID = 1
	}
	if strings.TrimSpace(c.CheckinTime) == "" {
		c.CheckinTime = "08:15"
	}
	if strings.TrimSpace(c.QBCategory) == "" {
		c.QBCategory = "skystrm"
	}
	if c.CheckinRandomMinutes < 0 {
		c.CheckinRandomMinutes = 0
	}
	if c.CheckinRandomMinutes > 360 {
		c.CheckinRandomMinutes = 360
	}
	if c.CheckinAutoPauseFailures < 0 {
		c.CheckinAutoPauseFailures = 0
	}
	if c.RapidRetryIntervalHours <= 0 {
		c.RapidRetryIntervalHours = 2
	}
	if c.RapidMaxWaitHours < 0 {
		c.RapidMaxWaitHours = 0
	}
	now := time.Now()
	_, err := s.db.Exec(`
UPDATE pt_config SET
	cookiecloud_url=?, cookiecloud_uuid=?, cookiecloud_password=?, cookiecloud_auto_sync=?, cookiecloud_interval_min=?,
	checkin_cron_enabled=?, checkin_time=?, checkin_random_minutes=?, checkin_auto_pause_failures=?,
	qb_url=?, qb_username=?, qb_password=?, qb_category=?, qb_save_path=?, qb_local_path_prefix=?, sky_local_path_prefix=?,
	tr_enabled=?, tr_url=?, tr_username=?, tr_password=?, tr_save_path=?, tr_labels=?, auto_transfer_to_tr=?,
	auto_upload_enabled=?, rapid_only_upload=?, rapid_retry_interval_hours=?, rapid_max_wait_hours=?,
	poll_interval_sec=?, upload_account_id=?, upload_target_cid=?, upload_target_path=?, auto_organize_after_upload=?,
	default_min_seed_hours=?, auto_delete_after_seed=?, delete_torrent_files=?, updated_at=?
WHERE id=1`,
		strings.TrimRight(strings.TrimSpace(c.CookieCloudURL), "/"),
		strings.TrimSpace(c.CookieCloudUUID),
		s.encryptSecret(ccPwd),
		boolToInt(c.CookieCloudAutoSync),
		c.CookieCloudIntervalMin,
		boolToInt(c.CheckinCronEnabled),
		strings.TrimSpace(c.CheckinTime),
		c.CheckinRandomMinutes,
		c.CheckinAutoPauseFailures,
		strings.TrimRight(strings.TrimSpace(c.QBURL), "/"),
		strings.TrimSpace(c.QBUsername),
		s.encryptSecret(qbPwd),
		strings.TrimSpace(c.QBCategory),
		strings.TrimSpace(c.QBSavePath),
		strings.TrimSpace(c.QBLocalPathPrefix),
		strings.TrimSpace(c.SkyLocalPathPrefix),
		boolToInt(c.TREnabled),
		strings.TrimRight(strings.TrimSpace(c.TRURL), "/"),
		strings.TrimSpace(c.TRUsername),
		s.encryptSecret(trPwd),
		strings.TrimSpace(c.TRSavePath),
		strings.TrimSpace(c.TRLabels),
		boolToInt(c.AutoTransferToTR),
		boolToInt(c.AutoUploadEnabled),
		boolToInt(c.RapidOnlyUpload),
		c.RapidRetryIntervalHours,
		c.RapidMaxWaitHours,
		c.PollIntervalSec,
		c.UploadAccountID,
		strings.TrimSpace(c.UploadTargetCID),
		strings.TrimSpace(c.UploadTargetPath),
		boolToInt(c.AutoOrganizeAfterUpload),
		c.DefaultMinSeedHours,
		boolToInt(c.AutoDeleteAfterSeed),
		boolToInt(c.DeleteTorrentFiles),
		now,
	)
	return err
}

func (s *Store) UpdatePTCookieSyncStatus(msg string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE pt_config SET last_cookie_sync_at=?, last_cookie_sync_msg=?, updated_at=? WHERE id=1`, now, msg, now)
	return err
}

const ptSiteCols = `id, name, domain, base_url, site_type, cookie, api_key, user_agent, passkey,
	checkin_enabled, checkin_path, login_enabled, search_enabled, search_path, only_free, use_proxy,
	min_seed_hours, priority, enabled, last_checkin_at, last_checkin_status, last_checkin_msg, checkin_fail_count,
	last_login_at, last_login_status, last_login_msg, created_at, updated_at`

func (s *Store) scanPTSite(sc scanner) (*model.PTSite, error) {
	var site model.PTSite
	var chkEn, loginEn, srchEn, onlyFree, useProxy, en int
	var lastChk, lastLogin sql.NullTime
	err := sc.Scan(
		&site.ID, &site.Name, &site.Domain, &site.BaseURL, &site.SiteType,
		&site.Cookie, &site.APIKey, &site.UserAgent, &site.Passkey,
		&chkEn, &site.CheckinPath, &loginEn, &srchEn, &site.SearchPath, &onlyFree, &useProxy,
		&site.MinSeedHours, &site.Priority, &en, &lastChk, &site.LastCheckinStatus, &site.LastCheckinMsg,
		&site.CheckinFailCount, &lastLogin, &site.LastLoginStatus, &site.LastLoginMsg, &site.CreatedAt, &site.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	site.Cookie = s.decryptSecret(site.Cookie)
	site.APIKey = s.decryptSecret(site.APIKey)
	site.Passkey = s.decryptSecret(site.Passkey)
	site.HasCookie = strings.TrimSpace(site.Cookie) != ""
	site.HasAPIKey = strings.TrimSpace(site.APIKey) != ""
	site.HasPasskey = strings.TrimSpace(site.Passkey) != ""
	site.CheckinEnabled = chkEn == 1
	site.LoginEnabled = loginEn == 1
	site.SearchEnabled = srchEn == 1
	site.OnlyFree = onlyFree == 1
	site.UseProxy = useProxy == 1
	site.Enabled = en == 1
	if lastChk.Valid {
		t := lastChk.Time
		site.LastCheckinAt = &t
	}
	if lastLogin.Valid {
		t := lastLogin.Time
		site.LastLoginAt = &t
	}
	return &site, nil
}

func (s *Store) ListPTSites() ([]model.PTSite, error) {
	rows, err := s.db.Query(`SELECT ` + ptSiteCols + ` FROM pt_sites ORDER BY priority ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.PTSite, 0)
	for rows.Next() {
		site, err := s.scanPTSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *site)
	}
	return out, rows.Err()
}

func (s *Store) GetPTSite(id int64) (*model.PTSite, error) {
	row := s.db.QueryRow(`SELECT `+ptSiteCols+` FROM pt_sites WHERE id=?`, id)
	return s.scanPTSite(row)
}

func (s *Store) FindPTSiteByDomain(domain string) (*model.PTSite, error) {
	dom := NormalizePTDomain(domain)
	row := s.db.QueryRow(`SELECT `+ptSiteCols+` FROM pt_sites WHERE domain=? LIMIT 1`, dom)
	return s.scanPTSite(row)
}

func (s *Store) SavePTSite(site *model.PTSite) error {
	site.BaseURL = strings.TrimRight(strings.TrimSpace(site.BaseURL), "/")
	if site.BaseURL != "" && !strings.Contains(site.BaseURL, "://") {
		site.BaseURL = "https://" + site.BaseURL
	}
	if strings.TrimSpace(site.Domain) == "" {
		site.Domain = NormalizePTDomain(site.BaseURL)
	} else {
		site.Domain = NormalizePTDomain(site.Domain)
	}
	if strings.TrimSpace(site.Name) == "" {
		site.Name = site.Domain
	}
	if strings.TrimSpace(site.SiteType) == "" {
		site.SiteType = "nexusphp"
	}
	if strings.TrimSpace(site.CheckinPath) == "" {
		site.CheckinPath = "/attendance.php"
	}
	if strings.TrimSpace(site.SearchPath) == "" {
		if site.SiteType == "mteam" {
			site.SearchPath = "/api/torrent/search"
		} else {
			site.SearchPath = "/torrents.php"
		}
	}
	if site.MinSeedHours < -1 {
		site.MinSeedHours = -1
	}
	if site.Priority <= 0 {
		site.Priority = 10
	}
	now := time.Now()
	if site.ID > 0 {
		prev, err := s.GetPTSite(site.ID)
		if err == nil && prev != nil {
			if strings.TrimSpace(site.Cookie) == "" {
				site.Cookie = prev.Cookie
			}
			if strings.TrimSpace(site.APIKey) == "" {
				site.APIKey = prev.APIKey
			}
			if strings.TrimSpace(site.Passkey) == "" {
				site.Passkey = prev.Passkey
			}
		}
		_, err = s.db.Exec(`
UPDATE pt_sites SET
	name=?, domain=?, base_url=?, site_type=?, cookie=?, api_key=?, user_agent=?, passkey=?,
	checkin_enabled=?, checkin_path=?, login_enabled=?, search_enabled=?, search_path=?, only_free=?, use_proxy=?,
	min_seed_hours=?, priority=?, enabled=?, updated_at=?
WHERE id=?`,
			strings.TrimSpace(site.Name), site.Domain, site.BaseURL, site.SiteType,
			s.encryptSecret(strings.TrimSpace(site.Cookie)),
			s.encryptSecret(strings.TrimSpace(site.APIKey)),
			strings.TrimSpace(site.UserAgent),
			s.encryptSecret(strings.TrimSpace(site.Passkey)),
			boolToInt(site.CheckinEnabled), strings.TrimSpace(site.CheckinPath), boolToInt(site.LoginEnabled),
			boolToInt(site.SearchEnabled), strings.TrimSpace(site.SearchPath),
			boolToInt(site.OnlyFree), boolToInt(site.UseProxy),
			site.MinSeedHours, site.Priority, boolToInt(site.Enabled), now, site.ID,
		)
		return err
	}
	// Upsert by domain if already exists
	if prev, err := s.FindPTSiteByDomain(site.Domain); err == nil && prev != nil {
		site.ID = prev.ID
		return s.SavePTSite(site)
	}
	res, err := s.db.Exec(`
INSERT INTO pt_sites (
	name, domain, base_url, site_type, cookie, api_key, user_agent, passkey,
	checkin_enabled, checkin_path, login_enabled, search_enabled, search_path, only_free, use_proxy,
	min_seed_hours, priority, enabled, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		strings.TrimSpace(site.Name), site.Domain, site.BaseURL, site.SiteType,
		s.encryptSecret(strings.TrimSpace(site.Cookie)),
		s.encryptSecret(strings.TrimSpace(site.APIKey)),
		strings.TrimSpace(site.UserAgent),
		s.encryptSecret(strings.TrimSpace(site.Passkey)),
		boolToInt(site.CheckinEnabled), strings.TrimSpace(site.CheckinPath), boolToInt(site.LoginEnabled),
		boolToInt(site.SearchEnabled), strings.TrimSpace(site.SearchPath),
		boolToInt(site.OnlyFree), boolToInt(site.UseProxy),
		site.MinSeedHours, site.Priority, boolToInt(site.Enabled), now, now,
	)
	if err != nil {
		return err
	}
	site.ID, _ = res.LastInsertId()
	site.CreatedAt = now
	site.UpdatedAt = now
	return nil
}

func (s *Store) UpdatePTSiteCookie(id int64, cookie, userAgent string) error {
	now := time.Now()
	if strings.TrimSpace(userAgent) != "" {
		_, err := s.db.Exec(`UPDATE pt_sites SET cookie=?, user_agent=?, updated_at=? WHERE id=?`,
			s.encryptSecret(strings.TrimSpace(cookie)), strings.TrimSpace(userAgent), now, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE pt_sites SET cookie=?, updated_at=? WHERE id=?`,
		s.encryptSecret(strings.TrimSpace(cookie)), now, id)
	return err
}

func (s *Store) PatchPTSiteFlags(id int64, checkinEnabled, loginEnabled, searchEnabled, useProxy, onlyFree, enabled *bool) (*model.PTSite, error) {
	site, err := s.GetPTSite(id)
	if err != nil {
		return nil, err
	}
	resetFail := false
	if checkinEnabled != nil {
		site.CheckinEnabled = *checkinEnabled
		if *checkinEnabled {
			resetFail = true
		}
	}
	if loginEnabled != nil {
		site.LoginEnabled = *loginEnabled
	}
	if searchEnabled != nil {
		site.SearchEnabled = *searchEnabled
	}
	if useProxy != nil {
		site.UseProxy = *useProxy
	}
	if onlyFree != nil {
		site.OnlyFree = *onlyFree
	}
	if enabled != nil {
		site.Enabled = *enabled
	}
	now := time.Now()
	if resetFail {
		_, err = s.db.Exec(`UPDATE pt_sites SET checkin_enabled=?, login_enabled=?, search_enabled=?, use_proxy=?, only_free=?, enabled=?, checkin_fail_count=0, updated_at=? WHERE id=?`,
			boolToInt(site.CheckinEnabled), boolToInt(site.LoginEnabled), boolToInt(site.SearchEnabled), boolToInt(site.UseProxy), boolToInt(site.OnlyFree), boolToInt(site.Enabled), now, id)
	} else {
		_, err = s.db.Exec(`UPDATE pt_sites SET checkin_enabled=?, login_enabled=?, search_enabled=?, use_proxy=?, only_free=?, enabled=?, updated_at=? WHERE id=?`,
			boolToInt(site.CheckinEnabled), boolToInt(site.LoginEnabled), boolToInt(site.SearchEnabled), boolToInt(site.UseProxy), boolToInt(site.OnlyFree), boolToInt(site.Enabled), now, id)
	}
	if err != nil {
		return nil, err
	}
	return s.GetPTSite(id)
}

func (s *Store) RecordPTSiteLogin(siteID int64, status, msg string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE pt_sites SET last_login_at=?, last_login_status=?, last_login_msg=?, updated_at=? WHERE id=?`,
		now, status, msg, now, siteID)
	return err
}

func (s *Store) RecordPTSiteCheckin(siteID int64, siteName, status, msg string, failCount int, pauseCheckin bool) error {
	now := time.Now()
	var err error
	if status == "ok" || status == "already" {
		// Check-in succeeded -> automatically mark today's login status as healthy
		_, err = s.db.Exec(`UPDATE pt_sites SET last_checkin_at=?, last_checkin_status=?, last_checkin_msg=?, checkin_fail_count=?, last_login_at=?, last_login_status='ok', last_login_msg=?, updated_at=? WHERE id=?`,
			now, status, msg, failCount, now, "签到成功，已自动保活", now, siteID)
	} else if pauseCheckin {
		_, err = s.db.Exec(`UPDATE pt_sites SET last_checkin_at=?, last_checkin_status=?, last_checkin_msg=?, checkin_fail_count=?, checkin_enabled=0, updated_at=? WHERE id=?`,
			now, status, msg, failCount, now, siteID)
	} else {
		_, err = s.db.Exec(`UPDATE pt_sites SET last_checkin_at=?, last_checkin_status=?, last_checkin_msg=?, checkin_fail_count=?, updated_at=? WHERE id=?`,
			now, status, msg, failCount, now, siteID)
	}
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`INSERT INTO pt_checkin_logs (site_id, site_name, status, message, created_at) VALUES (?,?,?,?,?)`,
		siteID, siteName, status, msg, now)
	// Keep latest 300 logs
	_, _ = s.db.Exec(`DELETE FROM pt_checkin_logs WHERE id NOT IN (SELECT id FROM pt_checkin_logs ORDER BY id DESC LIMIT 300)`)
	return nil
}

func (s *Store) ListPTCheckinLogs(limit int) ([]model.PTCheckinLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT id, site_id, site_name, status, message, created_at FROM pt_checkin_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.PTCheckinLog, 0)
	for rows.Next() {
		var l model.PTCheckinLog
		if err := rows.Scan(&l.ID, &l.SiteID, &l.SiteName, &l.Status, &l.Message, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) DeletePTSite(id int64) error {
	_, err := s.db.Exec(`DELETE FROM pt_sites WHERE id=?`, id)
	return err
}

// --- PT Download Jobs ---

const ptJobCols = `id, site_id, site_name, title, torrent_hash, download_url, size_bytes, save_path, local_path,
	target_cid, status, progress, upload_progress, uploaded_files, rapid_uploaded, rapid_retry_count, next_rapid_retry_at, force_real_upload, min_seed_hours, seeding_seconds,
	downloaded_at, uploaded_at, cleaned_at, organized, seeding_client, tr_transfer_status, tr_transfer_msg, tr_transferred_at,
	error_msg, created_at, updated_at`

func (s *Store) scanPTJob(sc scanner) (*model.PTDownloadJob, error) {
	var j model.PTDownloadJob
	var rapid, forceReal, org int
	var nextRapidAt, dlAt, upAt, clAt, trAt sql.NullTime
	err := sc.Scan(
		&j.ID, &j.SiteID, &j.SiteName, &j.Title, &j.TorrentHash, &j.DownloadURL, &j.SizeBytes,
		&j.SavePath, &j.LocalPath, &j.TargetCID, &j.Status, &j.Progress, &j.UploadProgress,
		&j.UploadedFiles, &rapid, &j.RapidRetryCount, &nextRapidAt, &forceReal, &j.MinSeedHours, &j.SeedingSeconds,
		&dlAt, &upAt, &clAt, &org, &j.SeedingClient, &j.TRTransferStatus, &j.TRTransferMsg, &trAt,
		&j.ErrorMsg, &j.CreatedAt, &j.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(j.SeedingClient) == "" {
		j.SeedingClient = "qb"
	}
	j.RapidUploaded = rapid == 1
	j.ForceRealUpload = forceReal == 1
	j.Organized = org == 1
	if nextRapidAt.Valid {
		t := nextRapidAt.Time
		j.NextRapidRetryAt = &t
	}
	if dlAt.Valid {
		t := dlAt.Time
		j.DownloadedAt = &t
	}
	if upAt.Valid {
		t := upAt.Time
		j.UploadedAt = &t
	}
	if clAt.Valid {
		t := clAt.Time
		j.CleanedAt = &t
	}
	if trAt.Valid {
		t := trAt.Time
		j.TRTransferredAt = &t
	}
	return &j, nil
}

func (s *Store) CreatePTDownloadJob(j *model.PTDownloadJob) error {
	now := time.Now()
	if j.Status == "" {
		j.Status = "queued"
	}
	if strings.TrimSpace(j.SeedingClient) == "" {
		j.SeedingClient = "qb"
	}
	j.TorrentHash = strings.ToLower(strings.TrimSpace(j.TorrentHash))
	res, err := s.db.Exec(`
INSERT INTO pt_download_jobs (
	site_id, site_name, title, torrent_hash, download_url, size_bytes, save_path, local_path,
	target_cid, status, progress, upload_progress, uploaded_files, rapid_uploaded, min_seed_hours,
	seeding_seconds, organized, seeding_client, tr_transfer_status, tr_transfer_msg, error_msg, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.SiteID, j.SiteName, j.Title, j.TorrentHash, j.DownloadURL, j.SizeBytes, j.SavePath, j.LocalPath,
		j.TargetCID, j.Status, j.Progress, j.UploadProgress, j.UploadedFiles, boolToInt(j.RapidUploaded), j.MinSeedHours,
		j.SeedingSeconds, boolToInt(j.Organized), j.SeedingClient, j.TRTransferStatus, j.TRTransferMsg, j.ErrorMsg, now, now,
	)
	if err != nil {
		return err
	}
	j.ID, _ = res.LastInsertId()
	j.CreatedAt = now
	j.UpdatedAt = now
	return nil
}

func (s *Store) UpdatePTDownloadJob(j *model.PTDownloadJob) error {
	now := time.Now()
	j.UpdatedAt = now
	j.TorrentHash = strings.ToLower(strings.TrimSpace(j.TorrentHash))
	if strings.TrimSpace(j.SeedingClient) == "" {
		j.SeedingClient = "qb"
	}
	var nextRapidVal, dlVal, upVal, clVal, trVal any
	if j.NextRapidRetryAt != nil {
		nextRapidVal = *j.NextRapidRetryAt
	}
	if j.DownloadedAt != nil {
		dlVal = *j.DownloadedAt
	}
	if j.UploadedAt != nil {
		upVal = *j.UploadedAt
	}
	if j.CleanedAt != nil {
		clVal = *j.CleanedAt
	}
	if j.TRTransferredAt != nil {
		trVal = *j.TRTransferredAt
	}
	_, err := s.db.Exec(`
UPDATE pt_download_jobs SET
	torrent_hash=?, size_bytes=?, save_path=?, local_path=?, target_cid=?, status=?,
	progress=?, upload_progress=?, uploaded_files=?, rapid_uploaded=?, rapid_retry_count=?, next_rapid_retry_at=?, force_real_upload=?, min_seed_hours=?,
	seeding_seconds=?, downloaded_at=?, uploaded_at=?, cleaned_at=?, organized=?,
	seeding_client=?, tr_transfer_status=?, tr_transfer_msg=?, tr_transferred_at=?,
	error_msg=?, updated_at=?
WHERE id=?`,
		j.TorrentHash, j.SizeBytes, j.SavePath, j.LocalPath, j.TargetCID, j.Status,
		j.Progress, j.UploadProgress, j.UploadedFiles, boolToInt(j.RapidUploaded), j.RapidRetryCount, nextRapidVal, boolToInt(j.ForceRealUpload), j.MinSeedHours,
		j.SeedingSeconds, dlVal, upVal, clVal, boolToInt(j.Organized),
		j.SeedingClient, j.TRTransferStatus, j.TRTransferMsg, trVal,
		j.ErrorMsg, now, j.ID,
	)
	return err
}

func (s *Store) GetPTDownloadJob(id int64) (*model.PTDownloadJob, error) {
	row := s.db.QueryRow(`SELECT `+ptJobCols+` FROM pt_download_jobs WHERE id=?`, id)
	return s.scanPTJob(row)
}

func (s *Store) FindPTDownloadJobByHash(hash string) (*model.PTDownloadJob, error) {
	h := strings.ToLower(strings.TrimSpace(hash))
	if h == "" {
		return nil, sql.ErrNoRows
	}
	row := s.db.QueryRow(`SELECT `+ptJobCols+` FROM pt_download_jobs WHERE torrent_hash=? ORDER BY id DESC LIMIT 1`, h)
	return s.scanPTJob(row)
}

func (s *Store) ListPTDownloadJobs(status string, limit int) ([]model.PTDownloadJob, error) {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	where := ""
	var args []any
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		where = " WHERE status=?"
		args = append(args, st)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT `+ptJobCols+` FROM pt_download_jobs`+where+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.PTDownloadJob, 0)
	for rows.Next() {
		j, err := s.scanPTJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (s *Store) ListActivePTDownloadJobs() ([]model.PTDownloadJob, error) {
	rows, err := s.db.Query(`SELECT ` + ptJobCols + ` FROM pt_download_jobs WHERE status IN ('queued','downloading','uploading','seeding') ORDER BY id ASC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.PTDownloadJob, 0)
	for rows.Next() {
		j, err := s.scanPTJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (s *Store) ListAllPTDownloadJobHashes() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT LOWER(TRIM(torrent_hash)) FROM pt_download_jobs WHERE TRIM(torrent_hash) <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err == nil && h != "" {
			out[h] = true
		}
	}
	return out, rows.Err()
}

func (s *Store) DeletePTDownloadJob(id int64) error {
	_, err := s.db.Exec(`DELETE FROM pt_download_jobs WHERE id=?`, id)
	return err
}
