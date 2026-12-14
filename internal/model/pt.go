package model

import "time"

// PTSite represents a configured Private Tracker site for auto check-in, search, and seeding rules.
type PTSite struct {
	ID                int64      `json:"id"`
	Name              string     `json:"name"`
	Domain            string     `json:"domain"`
	BaseURL           string     `json:"base_url"`
	SiteType          string     `json:"site_type"` // "nexusphp" | "mteam" | "custom"
	Cookie            string     `json:"cookie,omitempty"`
	HasCookie         bool       `json:"has_cookie"`
	APIKey            string     `json:"api_key,omitempty"`
	HasAPIKey         bool       `json:"has_api_key"`
	UserAgent         string     `json:"user_agent"`
	Passkey           string     `json:"passkey,omitempty"`
	HasPasskey        bool       `json:"has_passkey"`
	CheckinEnabled    bool       `json:"checkin_enabled"`
	CheckinPath       string     `json:"checkin_path"`
	LoginEnabled      bool       `json:"login_enabled"`
	SearchEnabled     bool       `json:"search_enabled"`
	SearchPath        string     `json:"search_path"`
	OnlyFree          bool       `json:"only_free"`
	UseProxy          bool       `json:"use_proxy"`
	MinSeedHours      int        `json:"min_seed_hours"`
	Priority          int        `json:"priority"`
	Enabled           bool       `json:"enabled"`
	LastCheckinAt     *time.Time `json:"last_checkin_at,omitempty"`
	LastCheckinStatus string     `json:"last_checkin_status"`
	LastCheckinMsg    string     `json:"last_checkin_msg"`
	CheckinFailCount  int        `json:"checkin_fail_count"`
	LastLoginAt       *time.Time `json:"last_login_at,omitempty"`
	LastLoginStatus   string     `json:"last_login_status"`
	LastLoginMsg      string     `json:"last_login_msg"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// PTConfig holds singleton PT subsystem settings (CookieCloud, Auto Check-in, qBittorrent, 115 Upload & Seeding).
type PTConfig struct {
	ID                      int64      `json:"id"`
	CookieCloudURL          string     `json:"cookiecloud_url"`
	CookieCloudUUID         string     `json:"cookiecloud_uuid"`
	CookieCloudPassword     string     `json:"cookiecloud_password,omitempty"`
	HasCookieCloudPassword  bool       `json:"has_cookiecloud_password"`
	CookieCloudAutoSync     bool       `json:"cookiecloud_auto_sync"`
	CookieCloudIntervalMin  int        `json:"cookiecloud_interval_min"`
	LastCookieSyncAt        *time.Time `json:"last_cookie_sync_at,omitempty"`
	LastCookieSyncMsg       string     `json:"last_cookie_sync_msg"`
	CheckinCronEnabled       bool       `json:"checkin_cron_enabled"`
	CheckinTime              string     `json:"checkin_time"`               // "HH:MM"
	CheckinRandomMinutes     int        `json:"checkin_random_minutes"`     // 0..360 random delay window
	CheckinAutoPauseFailures int        `json:"checkin_auto_pause_failures"` // auto-pause site check-in after N consecutive failures (0=disabled)
	CheckinTodayTarget       string     `json:"checkin_today_target,omitempty"`
	QBURL                   string     `json:"qb_url"`
	QBUsername              string     `json:"qb_username"`
	QBPassword              string     `json:"qb_password,omitempty"`
	HasQBPassword           bool       `json:"has_qb_password"`
	QBCategory              string     `json:"qb_category"`
	QBSavePath              string     `json:"qb_save_path"`
	QBLocalPathPrefix       string     `json:"qb_local_path_prefix"`
	SkyLocalPathPrefix      string     `json:"sky_local_path_prefix"`
	TREnabled               bool       `json:"tr_enabled"`
	TRURL                   string     `json:"tr_url"`
	TRUsername              string     `json:"tr_username"`
	TRPassword              string     `json:"tr_password,omitempty"`
	HasTRPassword           bool       `json:"has_tr_password"`
	TRSavePath              string     `json:"tr_save_path"`
	TRLabels                string     `json:"tr_labels"`
	AutoTransferToTR        bool       `json:"auto_transfer_to_tr"`
	AutoUploadEnabled       bool       `json:"auto_upload_enabled"`
	RapidOnlyUpload         bool       `json:"rapid_only_upload"`
	RapidRetryIntervalHours int        `json:"rapid_retry_interval_hours"`
	RapidMaxWaitHours       int        `json:"rapid_max_wait_hours"`
	PollIntervalSec         int        `json:"poll_interval_sec"`
	UploadAccountID         int64      `json:"upload_account_id"`
	UploadTargetCID         string     `json:"upload_target_cid"`
	UploadTargetPath        string     `json:"upload_target_path"`
	AutoOrganizeAfterUpload bool       `json:"auto_organize_after_upload"`
	DefaultMinSeedHours     int        `json:"default_min_seed_hours"`
	AutoDeleteAfterSeed     bool       `json:"auto_delete_after_seed"`
	DeleteTorrentFiles      bool       `json:"delete_torrent_files"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

// PTDownloadJob tracks a torrent pushed from PT search to qBittorrent through 115 upload, STRM organize, and seeding cleanup.
type PTDownloadJob struct {
	ID             int64      `json:"id"`
	SiteID         int64      `json:"site_id"`
	SiteName       string     `json:"site_name"`
	Title          string     `json:"title"`
	TorrentHash    string     `json:"torrent_hash"`
	DownloadURL    string     `json:"download_url"`
	SizeBytes      int64      `json:"size_bytes"`
	SavePath       string     `json:"save_path"`
	LocalPath      string     `json:"local_path"`
	TargetCID      string     `json:"target_cid"`
	Status         string     `json:"status"` // "queued" | "downloading" | "uploading" | "seeding" | "cleaned" | "failed"
	Progress       float64    `json:"progress"`
	UploadProgress float64    `json:"upload_progress"`
	UploadedFiles  int        `json:"uploaded_files"`
	RapidUploaded    bool       `json:"rapid_uploaded"`
	RapidRetryCount  int        `json:"rapid_retry_count"`
	NextRapidRetryAt *time.Time `json:"next_rapid_retry_at,omitempty"`
	ForceRealUpload  bool       `json:"force_real_upload"`
	MinSeedHours     int        `json:"min_seed_hours"`
	SeedingSeconds int64      `json:"seeding_seconds"`
	DownloadedAt   *time.Time `json:"downloaded_at,omitempty"`
	UploadedAt     *time.Time `json:"uploaded_at,omitempty"`
	CleanedAt        *time.Time `json:"cleaned_at,omitempty"`
	Organized        bool       `json:"organized"`
	SeedingClient    string     `json:"seeding_client"`               // "qb" | "tr"
	TRTransferStatus string     `json:"tr_transfer_status"`           // "" | "transferring" | "done" | "failed"
	TRTransferMsg    string     `json:"tr_transfer_msg"`
	TRTransferredAt  *time.Time `json:"tr_transferred_at,omitempty"`
	ErrorMsg         string     `json:"error_msg"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// PTCheckinLog stores historical site check-in executions.
type PTCheckinLog struct {
	ID        int64     `json:"id"`
	SiteID    int64     `json:"site_id"`
	SiteName  string    `json:"site_name"`
	Status    string    `json:"status"` // "ok" | "already" | "skipped" | "failed"
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}
