package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"skystrm/internal/crypto"
	"skystrm/internal/model"

	_ "modernc.org/sqlite"
)

type Store struct {
	db     *sql.DB
	cipher *crypto.Cipher
}

func Open(dbPath string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Bind pre-upgrade index entries before the first configuration change.
	if cfg, err := s.GetFullSyncConfig(); err == nil && cfg.LocalDir != "" {
		if err := s.ActivateSyncLibrary(1, cfg); err != nil {
			db.Close()
			return nil, err
		}
	}
	return s, nil
}

// SetSecretKey enables AES-256-GCM encryption at rest for 115 cookies and tokens.
func (s *Store) SetSecretKey(passphrase string) {
	if strings.TrimSpace(passphrase) != "" {
		s.cipher = crypto.NewCipher(passphrase)
	}
}

func (s *Store) encryptSecret(v string) string {
	if s.cipher == nil {
		return strings.TrimSpace(v)
	}
	return s.cipher.Encrypt(v)
}

func (s *Store) decryptSecret(v string) string {
	if s.cipher == nil {
		return v
	}
	return s.cipher.DecryptOrRaw(v)
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS core_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	cookie_file_path TEXT NOT NULL DEFAULT './data/115-cookies.txt',
	cookie_device_type TEXT NOT NULL DEFAULT 'ios',
	enable_openapi INTEGER NOT NULL DEFAULT 1,
	openapi_app_id TEXT NOT NULL DEFAULT '',
	api_interval_sec REAL NOT NULL DEFAULT 1.0,
	account_info_text TEXT NOT NULL DEFAULT '',
	strm_base_url TEXT NOT NULL DEFAULT 'http://127.0.0.1:9527',
	strm_format TEXT NOT NULL DEFAULT 'pick_code_name',
	strm_keep_ext INTEGER NOT NULL DEFAULT 1,
	strm_exist_mode TEXT NOT NULL DEFAULT 'skip',
	tmdb_api_domain TEXT NOT NULL DEFAULT 'https://api.themoviedb.org',
	tmdb_image_domain TEXT NOT NULL DEFAULT 'https://image.tmdb.org',
	tmdb_api_key TEXT NOT NULL DEFAULT '',
	tmdb_language TEXT NOT NULL DEFAULT 'zh-CN',
	http_proxy TEXT NOT NULL DEFAULT '',
	emby_path_rules TEXT NOT NULL DEFAULT '',
	emby_path_style TEXT NOT NULL DEFAULT 'unix',
	emby_refresh_on INTEGER NOT NULL DEFAULT 1,
	emby_webhook_token TEXT NOT NULL DEFAULT 'skystrm',
	emby_notify_on INTEGER NOT NULL DEFAULT 1,
	emby_sync_delete INTEGER NOT NULL DEFAULT 0,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO core_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	mode TEXT NOT NULL DEFAULT 'hybrid',
	app_id TEXT NOT NULL DEFAULT '',
	app_secret TEXT NOT NULL DEFAULT '',
	access_token TEXT NOT NULL DEFAULT '',
	refresh_token TEXT NOT NULL DEFAULT '',
	token_expire_at INTEGER NOT NULL DEFAULT 0,
	cookie TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
	rate_limit_qps REAL NOT NULL DEFAULT 2.0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS full_sync_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	account_id INTEGER NOT NULL DEFAULT 1,
	sync_mode TEXT NOT NULL DEFAULT 'normal',
	remote_cid TEXT NOT NULL DEFAULT '0',
	remote_path TEXT NOT NULL DEFAULT '/',
	local_dir TEXT NOT NULL DEFAULT '',
	video_exts TEXT NOT NULL DEFAULT '["mp4","mkv","iso","avi","rmvb","ts","mp3","flac","wmv"]',
	image_exts TEXT NOT NULL DEFAULT '["jpg","png","webp"]',
	meta_exts TEXT NOT NULL DEFAULT '["ass","srt","ssa","nfo"]',
	min_video_mb INTEGER NOT NULL DEFAULT 0,
	image_strategy TEXT NOT NULL DEFAULT 'cdn',
	image_threads INTEGER NOT NULL DEFAULT 10,
	strm_mode TEXT NOT NULL DEFAULT 'proxy_url',
	strm_base_url TEXT NOT NULL DEFAULT '',
	delete_orphans INTEGER NOT NULL DEFAULT 1,
	emby_refresh_enabled INTEGER NOT NULL DEFAULT 1,
	last_sync_at DATETIME,
	last_sync_status TEXT NOT NULL DEFAULT 'idle',
	last_sync_summary TEXT NOT NULL DEFAULT '',
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO full_sync_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS incremental_sync_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	account_id INTEGER NOT NULL DEFAULT 1,
	cron_expr TEXT NOT NULL DEFAULT '*/10 10-23 * * *',
	enabled INTEGER NOT NULL DEFAULT 0,
	last_event_cursor INTEGER NOT NULL DEFAULT 0,
	last_sync_at DATETIME,
	last_sync_status TEXT NOT NULL DEFAULT 'idle',
	last_sync_summary TEXT NOT NULL DEFAULT '',
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO incremental_sync_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS share_sync_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	account_id INTEGER NOT NULL DEFAULT 1,
	share_code TEXT NOT NULL DEFAULT '',
	receive_code TEXT NOT NULL DEFAULT '',
	share_cid TEXT NOT NULL DEFAULT '0',
	local_dir TEXT NOT NULL DEFAULT './strm',
	video_exts TEXT NOT NULL DEFAULT '["mp4","mkv","iso","ts","avi","wmv","rmvb","mp3","flac"]',
	image_exts TEXT NOT NULL DEFAULT '["jpg","png"]',
	meta_exts TEXT NOT NULL DEFAULT '[]',
	min_video_mb INTEGER NOT NULL DEFAULT 0,
	api_interval_sec REAL NOT NULL DEFAULT 0.0,
	image_threads INTEGER NOT NULL DEFAULT 10,
	strm_base_url TEXT NOT NULL DEFAULT '',
	receive_save_cid TEXT NOT NULL DEFAULT '0',
	last_sync_at DATETIME,
	last_sync_status TEXT NOT NULL DEFAULT 'idle',
	last_sync_summary TEXT NOT NULL DEFAULT '',
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO share_sync_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS sync_tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	remote_cid TEXT NOT NULL DEFAULT '0',
	remote_path TEXT NOT NULL DEFAULT '/',
	local_dir TEXT NOT NULL,
	strm_mode TEXT NOT NULL DEFAULT 'proxy_url',
	strm_base_url TEXT NOT NULL DEFAULT '',
	video_exts TEXT NOT NULL DEFAULT '.mkv,.mp4,.iso,.ts,.avi,.mov,.rmvb,.wmv,.flv,.m2ts,.webm',
	meta_exts TEXT NOT NULL DEFAULT '.nfo,.srt,.ass,.ssa,.sub,.jpg,.jpeg,.png',
	download_meta INTEGER NOT NULL DEFAULT 0,
	delete_orphans INTEGER NOT NULL DEFAULT 1,
	enable_incremental INTEGER NOT NULL DEFAULT 1,
	cron_interval_sec INTEGER NOT NULL DEFAULT 300,
	last_event_cursor INTEGER NOT NULL DEFAULT 0,
	last_sync_at DATETIME,
	last_sync_status TEXT NOT NULL DEFAULT 'idle',
	last_sync_summary TEXT NOT NULL DEFAULT '',
	emby_refresh_enabled INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sync_libraries (
 id INTEGER PRIMARY KEY,
 account_id INTEGER NOT NULL,
 cid TEXT NOT NULL,
 root TEXT NOT NULL,
 cursor INTEGER NOT NULL DEFAULT 0,
 active INTEGER NOT NULL DEFAULT 0,
 UNIQUE(account_id,cid,root)
);
CREATE TABLE IF NOT EXISTS file_index (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id INTEGER NOT NULL,
	account_id INTEGER NOT NULL,
	file_id TEXT NOT NULL,
	parent_id TEXT NOT NULL DEFAULT '',
	parent_name TEXT NOT NULL DEFAULT '',
	pickcode TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	ext TEXT NOT NULL DEFAULT '',
	file_category TEXT NOT NULL DEFAULT 'other',
	rel_path TEXT NOT NULL,
	local_strm TEXT NOT NULL DEFAULT '',
	thumb_url TEXT NOT NULL DEFAULT '',
	source_type TEXT NOT NULL DEFAULT 'full',
	share_code TEXT NOT NULL DEFAULT '',
	receive_code TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	sha1 TEXT NOT NULL DEFAULT '',
	is_dir INTEGER NOT NULL DEFAULT 0,
	mod_time INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(task_id, file_id)
);
CREATE INDEX IF NOT EXISTS idx_file_index_pickcode ON file_index(pickcode);
CREATE INDEX IF NOT EXISTS idx_file_index_relpath ON file_index(task_id, rel_path);
CREATE INDEX IF NOT EXISTS idx_file_index_localstrm ON file_index(local_strm);

CREATE TABLE IF NOT EXISTS sub_accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	type TEXT NOT NULL DEFAULT 'cookie',
	nickname TEXT NOT NULL,
	account_uid TEXT NOT NULL DEFAULT '',
	cookie_type TEXT NOT NULL DEFAULT 'web',
	cookie TEXT NOT NULL DEFAULT '',
	access_token TEXT NOT NULL DEFAULT '',
	refresh_token TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
	rate_limit_qps REAL NOT NULL DEFAULT 2.0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS emby_users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	emby_user_id TEXT NOT NULL UNIQUE,
	username TEXT NOT NULL,
	sub_account_id INTEGER NOT NULL DEFAULT 0,
	is_admin INTEGER NOT NULL DEFAULT 0,
	last_activity_at TEXT NOT NULL DEFAULT '',
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS proxy_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	enabled INTEGER NOT NULL DEFAULT 0,
	upstream_url TEXT NOT NULL DEFAULT 'http://127.0.0.1:8096',
	upstream_type TEXT NOT NULL DEFAULT 'emby',
	api_key TEXT NOT NULL DEFAULT '',
	default_account_id INTEGER NOT NULL DEFAULT 0,
	mount_prefix TEXT NOT NULL DEFAULT '',
	local_strm_root TEXT NOT NULL DEFAULT './strm',
	cache_ttl_sec INTEGER NOT NULL DEFAULT 900,
	fallback_direct INTEGER NOT NULL DEFAULT 1,
	pass_client_ua INTEGER NOT NULL DEFAULT 1
);
INSERT OR IGNORE INTO proxy_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS proxy_play_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id TEXT NOT NULL DEFAULT '',
	file_name TEXT NOT NULL DEFAULT '',
	pickcode TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS organize_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	account_id INTEGER NOT NULL DEFAULT 1,
	source_cid TEXT NOT NULL DEFAULT '',
	source_path TEXT NOT NULL DEFAULT '',
	exist_cid TEXT NOT NULL DEFAULT '',
	exist_path TEXT NOT NULL DEFAULT '',
	redundant_cid TEXT NOT NULL DEFAULT '',
	redundant_path TEXT NOT NULL DEFAULT '',
	skip_metadata_files INTEGER NOT NULL DEFAULT 0,
	auto_scan_interval_min INTEGER NOT NULL DEFAULT 5,
	clean_empty_dirs INTEGER NOT NULL DEFAULT 1,
	tmdb_api_key TEXT NOT NULL DEFAULT '',
	language TEXT NOT NULL DEFAULT 'zh-CN',
	min_video_mb INTEGER NOT NULL DEFAULT 0,
	blacklist TEXT NOT NULL DEFAULT '',
	custom_words TEXT NOT NULL DEFAULT '',
	public_words_updated DATETIME,
	custom_regex TEXT NOT NULL DEFAULT '',
	extra_teams TEXT NOT NULL DEFAULT '',
	gpt_mode TEXT NOT NULL DEFAULT 'disabled',
	openai_base_url TEXT NOT NULL DEFAULT '',
	openai_model TEXT NOT NULL DEFAULT '',
	openai_api_key TEXT NOT NULL DEFAULT '',
	movie_dir_rule TEXT NOT NULL DEFAULT '{first_letter}-{title}-{year}-[tmdb={tmdb_id}]',
	movie_file_rule TEXT NOT NULL DEFAULT '{title}.{year}<.{resource_pix}><.{fps}><.{resource_version}><.{resource_source}><.{resource_type}><.{resource_effect}><.{video_encode}><.{audio_encode}><-{resource_team}>',
	tv_dir_rule TEXT NOT NULL DEFAULT '{first_letter}-{title}-{year}-[tmdb={tmdb_id}]',
	season_dir_rule TEXT NOT NULL DEFAULT 'Season {season_num:02d}',
	episode_file_rule TEXT NOT NULL DEFAULT '{title}.{year}.{season_episode}<.{resource_pix}><.{fps}><.{resource_version}><.{resource_source}><.{resource_type}><.{resource_effect}><.{video_encode}><.{audio_encode}><-{resource_team}>',
	category_yaml TEXT NOT NULL DEFAULT '',
	wash_yaml TEXT NOT NULL DEFAULT '',
	last_run_at DATETIME,
	last_run_status TEXT NOT NULL DEFAULT 'idle',
	last_run_summary TEXT NOT NULL DEFAULT '',
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO organize_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS organize_cache (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	cache_key TEXT NOT NULL UNIQUE,
	media_type TEXT NOT NULL DEFAULT 'movie',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	en_title TEXT NOT NULL DEFAULT '',
	year TEXT NOT NULL DEFAULT '',
	genre_ids TEXT NOT NULL DEFAULT '',
	origin_country TEXT NOT NULL DEFAULT '',
	original_language TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'local',
	enabled INTEGER NOT NULL DEFAULT 1,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS organize_rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	source_cid TEXT NOT NULL DEFAULT '0',
	target_movie_cid TEXT NOT NULL DEFAULT '0',
	target_tv_cid TEXT NOT NULL DEFAULT '0',
	movie_template TEXT NOT NULL DEFAULT '{title} ({year})/{title} ({year}){ext}',
	tv_template TEXT NOT NULL DEFAULT '{title} ({year})/Season {season2}/{title} - S{season2}E{episode2}{ext}',
	tmdb_api_key TEXT NOT NULL DEFAULT '',
	language TEXT NOT NULL DEFAULT 'zh-CN',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS organize_records (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule_id INTEGER NOT NULL,
	file_id TEXT NOT NULL,
	source_name TEXT NOT NULL,
	target_path TEXT NOT NULL,
	media_type TEXT NOT NULL,
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	year TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'preview',
	error_msg TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS organize_strm_jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	library_cid TEXT NOT NULL,
	parent_cid TEXT NOT NULL,
	file_id TEXT NOT NULL,
	next_try INTEGER NOT NULL DEFAULT 0,
	UNIQUE(account_id, library_cid, file_id)
);

CREATE TABLE IF NOT EXISTS watcher_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	enabled INTEGER NOT NULL DEFAULT 0,
	watch_dir TEXT NOT NULL DEFAULT '',
	account_id INTEGER NOT NULL DEFAULT 1,
	task_id INTEGER NOT NULL DEFAULT 1,
	include_exts TEXT NOT NULL DEFAULT '.jpg,.jpeg,.png,.webp',
	debounce_sec INTEGER NOT NULL DEFAULT 3
);
INSERT OR IGNORE INTO watcher_config (id) VALUES (1);

CREATE TABLE IF NOT EXISTS plugins (
	plugin_key TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 0,
	cron_expr TEXT NOT NULL DEFAULT '',
	settings_json TEXT NOT NULL DEFAULT '{}',
	last_run_at DATETIME,
	last_run_status TEXT NOT NULL DEFAULT 'idle',
	last_run_summary TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS bot_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	tg_enabled INTEGER NOT NULL DEFAULT 0,
	tg_bot_token TEXT NOT NULL DEFAULT '',
	tg_allowed_users TEXT NOT NULL DEFAULT '',
	tg_proxy_url TEXT NOT NULL DEFAULT '',
	wecom_enabled INTEGER NOT NULL DEFAULT 0,
	wecom_corp_id TEXT NOT NULL DEFAULT '',
	wecom_agent_id TEXT NOT NULL DEFAULT '',
	wecom_secret TEXT NOT NULL DEFAULT '',
	wecom_api_proxy TEXT NOT NULL DEFAULT 'https://qyapi.weixin.qq.com',
	wecom_token TEXT NOT NULL DEFAULT '',
	wecom_encoding_aes TEXT NOT NULL DEFAULT '',
	search_api_url TEXT NOT NULL DEFAULT '',
	default_save_cid TEXT NOT NULL DEFAULT '0',
	default_account_id INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO bot_config (id) VALUES (1);
CREATE TABLE IF NOT EXISTS sha1_pool (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	pickcode TEXT NOT NULL UNIQUE,
	file_id TEXT NOT NULL DEFAULT '',
	source_account_id INTEGER NOT NULL DEFAULT 1,
	source_account_kind TEXT NOT NULL DEFAULT 'main',
	file_name TEXT NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	sha1 TEXT NOT NULL DEFAULT '',
	preid TEXT NOT NULL DEFAULT '',
	media_path TEXT NOT NULL DEFAULT '',
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS account_cache_files (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_kind TEXT NOT NULL DEFAULT 'sub',
	account_id INTEGER NOT NULL,
	sha1 TEXT NOT NULL,
	file_size INTEGER NOT NULL DEFAULT 0,
	file_name TEXT NOT NULL DEFAULT '',
	pickcode TEXT NOT NULL DEFAULT '',
	file_id TEXT NOT NULL DEFAULT '',
	cache_cid TEXT NOT NULL DEFAULT '',
	last_played_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	play_count INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(account_kind, account_id, sha1)
);

CREATE TABLE IF NOT EXISTS emby_invites (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	code_hash TEXT NOT NULL UNIQUE,
	code_tail TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'unused',
	note TEXT NOT NULL DEFAULT '',
	library_scope TEXT NOT NULL DEFAULT 'all',
	library_ids_json TEXT NOT NULL DEFAULT '[]',
	library_names_json TEXT NOT NULL DEFAULT '[]',
	allow_pool_fallback INTEGER NOT NULL DEFAULT 1,
	allow_main_direct INTEGER NOT NULL DEFAULT 0,
	valid_days INTEGER NOT NULL DEFAULT 7,
	expires_at DATETIME,
	emby_user_id TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	registered_at DATETIME,
	activities_json TEXT NOT NULL DEFAULT '[]',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`
	if _, err := s.db.Exec(schema + sySchema + SkyMediaSchema + ptSchema + doubanCenterSchema + `
CREATE TABLE IF NOT EXISTS plugin_layout (
	id INTEGER PRIMARY KEY CHECK(id=1),
	categories_json TEXT NOT NULL DEFAULT '[]',
	updated_at INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO plugin_layout(id, categories_json, updated_at) VALUES(1, '[]', 0);
`); err != nil {
		return err
	}
	// Backfill new columns on existing tables safely
	alters := []string{
		"ALTER TABLE file_index ADD COLUMN parent_name TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE file_index ADD COLUMN ext TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE file_index ADD COLUMN file_category TEXT NOT NULL DEFAULT 'other'",
		"ALTER TABLE file_index ADD COLUMN thumb_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE file_index ADD COLUMN source_type TEXT NOT NULL DEFAULT 'full'",
		"ALTER TABLE file_index ADD COLUMN share_code TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE file_index ADD COLUMN receive_code TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE file_index ADD COLUMN created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP",
		"ALTER TABLE bot_config ADD COLUMN wecom_api_proxy TEXT NOT NULL DEFAULT 'https://qyapi.weixin.qq.com'",
		"ALTER TABLE organize_cache ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE organize_config ADD COLUMN public_words TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE organize_config ADD COLUMN public_words_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE organize_config ADD COLUMN skip_metadata_files INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE organize_config ADD COLUMN auto_scan_interval_min INTEGER NOT NULL DEFAULT 5",
		"ALTER TABLE organize_config ADD COLUMN clean_empty_dirs INTEGER NOT NULL DEFAULT 1",
		// SkyProxy hybrid pool columns on sub_accounts
		"ALTER TABLE sub_accounts ADD COLUMN pool_role TEXT NOT NULL DEFAULT 'worker'",
		"ALTER TABLE sub_accounts ADD COLUMN owner_emby_user_id TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE sub_accounts ADD COLUMN share_p2p INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE sub_accounts ADD COLUMN cache_cid TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE sub_accounts ADD COLUMN max_concurrency INTEGER NOT NULL DEFAULT 3",
		"ALTER TABLE sub_accounts ADD COLUMN max_cache_gb INTEGER NOT NULL DEFAULT 50",
		"ALTER TABLE sub_accounts ADD COLUMN max_cache_files INTEGER NOT NULL DEFAULT 50",
		"ALTER TABLE sub_accounts ADD COLUMN recycle_password TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE sub_accounts ADD COLUMN health_status TEXT NOT NULL DEFAULT 'healthy'",
		"ALTER TABLE sub_accounts ADD COLUMN cooldown_until INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE sub_accounts ADD COLUMN last_error TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE sub_accounts ADD COLUMN hit_count INTEGER NOT NULL DEFAULT 0",
		// SkyProxy columns on emby_users & emby_invites
		"ALTER TABLE emby_users ADD COLUMN allow_pool_fallback INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE emby_users ADD COLUMN allow_main_direct INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE emby_users ADD COLUMN last_worker_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE emby_invites ADD COLUMN allow_main_direct INTEGER NOT NULL DEFAULT 0",
		// SkyProxy columns on proxy_config
		"ALTER TABLE proxy_config ADD COLUMN skyproxy_enabled INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN forbid_main_direct INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE proxy_config ADD COLUMN enable_p2p_rapid INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN enable_worker_pool INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN sticky_session_sec INTEGER NOT NULL DEFAULT 3600",
		"ALTER TABLE proxy_config ADD COLUMN cooldown_sec INTEGER NOT NULL DEFAULT 180",
		"ALTER TABLE proxy_config ADD COLUMN enable_anti_preload INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN enable_self_portal INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN cache_dir_name TEXT NOT NULL DEFAULT 'SkyStrm_Cache'",
		"ALTER TABLE proxy_config ADD COLUMN lru_clean_interval_min INTEGER NOT NULL DEFAULT 30",
		"ALTER TABLE proxy_config ADD COLUMN auto_clean_recycle INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN rewrite_playback_info INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE proxy_config ADD COLUMN path_mapping_rules TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE proxy_config ADD COLUMN external_base_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE proxy_config ADD COLUMN listen_port INTEGER NOT NULL DEFAULT 8095",
		"ALTER TABLE proxy_config ADD COLUMN auto_pool_user_vip INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE sub_accounts ADD COLUMN is_vip INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE sub_accounts ADD COLUMN vip_expire INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_config ADD COLUMN rapid_only_upload INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_config ADD COLUMN rapid_retry_interval_hours INTEGER NOT NULL DEFAULT 2",
		"ALTER TABLE pt_config ADD COLUMN rapid_max_wait_hours INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_download_jobs ADD COLUMN rapid_retry_count INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_download_jobs ADD COLUMN next_rapid_retry_at DATETIME",
		"ALTER TABLE pt_download_jobs ADD COLUMN force_real_upload INTEGER NOT NULL DEFAULT 0",
		// SkyProxy observability columns on proxy_play_logs
		"ALTER TABLE proxy_play_logs ADD COLUMN emby_user TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE proxy_play_logs ADD COLUMN account_label TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE proxy_play_logs ADD COLUMN tier TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE proxy_play_logs ADD COLUMN latency_ms INTEGER NOT NULL DEFAULT 0",
		// PT check-in random window & auto-pause circuit breaker
		"ALTER TABLE pt_sites ADD COLUMN checkin_fail_count INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_sites ADD COLUMN login_enabled INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE pt_sites ADD COLUMN last_login_at DATETIME",
		"ALTER TABLE pt_sites ADD COLUMN last_login_status TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE pt_sites ADD COLUMN last_login_msg TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE pt_config ADD COLUMN checkin_random_minutes INTEGER NOT NULL DEFAULT 60",
		"ALTER TABLE pt_config ADD COLUMN checkin_auto_pause_failures INTEGER NOT NULL DEFAULT 2",
		// Transmission downloader / seeding node configuration
		"ALTER TABLE pt_config ADD COLUMN tr_enabled INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_config ADD COLUMN tr_url TEXT NOT NULL DEFAULT 'http://192.168.1.100:9091'",
		"ALTER TABLE pt_config ADD COLUMN tr_username TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE pt_config ADD COLUMN tr_password TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE pt_config ADD COLUMN tr_save_path TEXT NOT NULL DEFAULT '/downloads'",
		"ALTER TABLE pt_config ADD COLUMN tr_labels TEXT NOT NULL DEFAULT 'skystrm'",
		"ALTER TABLE pt_config ADD COLUMN auto_transfer_to_tr INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE pt_config ADD COLUMN upload_target_path TEXT NOT NULL DEFAULT ''",
		// qB -> TR seeding transfer status on pt_download_jobs
		"ALTER TABLE pt_download_jobs ADD COLUMN seeding_client TEXT NOT NULL DEFAULT 'qb'",
		"ALTER TABLE pt_download_jobs ADD COLUMN tr_transfer_status TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE pt_download_jobs ADD COLUMN tr_transfer_msg TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE pt_download_jobs ADD COLUMN tr_transferred_at DATETIME",
	}
	for _, stmt := range alters {
		_, _ = s.db.Exec(stmt)
	}
	postIndexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_file_index_pid ON file_index(parent_id)",
		"CREATE INDEX IF NOT EXISTS idx_file_index_ext ON file_index(ext)",
		"CREATE INDEX IF NOT EXISTS idx_file_index_fid ON file_index(file_id)",
		"CREATE INDEX IF NOT EXISTS idx_file_index_sha1 ON file_index(sha1)",
		"CREATE INDEX IF NOT EXISTS idx_sha1_pool_sha1 ON sha1_pool(sha1)",
		"CREATE INDEX IF NOT EXISTS idx_sha1_pool_path ON sha1_pool(media_path)",
		"CREATE INDEX IF NOT EXISTS idx_acct_cache_sha1 ON account_cache_files(sha1)",
		"CREATE INDEX IF NOT EXISTS idx_acct_cache_lru ON account_cache_files(account_kind, account_id, last_played_at)",
		"CREATE INDEX IF NOT EXISTS idx_sub_accounts_role ON sub_accounts(pool_role, enabled)",
		"CREATE INDEX IF NOT EXISTS idx_sub_accounts_owner ON sub_accounts(owner_emby_user_id)",
		"CREATE INDEX IF NOT EXISTS idx_emby_invites_status ON emby_invites(status, expires_at)",
		"CREATE INDEX IF NOT EXISTS idx_emby_invites_uid ON emby_invites(emby_user_id)",
	}
	for _, stmt := range postIndexes {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// --- Full Sync Config ---

func DefaultFullSyncConfig() *model.FullSyncConfig {
	return &model.FullSyncConfig{
		ID:                 1,
		AccountID:          1,
		SyncMode:           "normal",
		RemoteCID:          "0",
		RemotePath:         "/",
		LocalDir:           "",
		VideoExts:          []string{"mp4", "mkv", "iso", "avi", "rmvb", "ts", "mp3", "flac", "wmv"},
		ImageExts:          []string{"jpg", "png", "webp"},
		MetaExts:           []string{"ass", "srt", "ssa", "nfo"},
		MinVideoMB:         0,
		ImageStrategy:      "cdn",
		ImageThreads:       10,
		STRMMode:           "proxy_url",
		DeleteOrphans:      true,
		EmbyRefreshEnabled: true,
		LastSyncStatus:     "idle",
	}
}

func (s *Store) GetFullSyncConfig() (*model.FullSyncConfig, error) {
	var c model.FullSyncConfig
	var vJSON, iJSON, mJSON string
	var delOrph, embyRef int
	var lastSync sql.NullTime
	err := s.db.QueryRow(`SELECT id,account_id,sync_mode,remote_cid,remote_path,local_dir,video_exts,image_exts,meta_exts,min_video_mb,image_strategy,image_threads,strm_mode,strm_base_url,delete_orphans,emby_refresh_enabled,last_sync_at,last_sync_status,last_sync_summary,updated_at FROM full_sync_config WHERE id=1`).
		Scan(&c.ID, &c.AccountID, &c.SyncMode, &c.RemoteCID, &c.RemotePath, &c.LocalDir, &vJSON, &iJSON, &mJSON, &c.MinVideoMB, &c.ImageStrategy, &c.ImageThreads, &c.STRMMode, &c.STRMBaseURL, &delOrph, &embyRef, &lastSync, &c.LastSyncStatus, &c.LastSyncSummary, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(vJSON), &c.VideoExts)
	_ = json.Unmarshal([]byte(iJSON), &c.ImageExts)
	_ = json.Unmarshal([]byte(mJSON), &c.MetaExts)
	c.DeleteOrphans = delOrph == 1
	c.EmbyRefreshEnabled = embyRef == 1
	if lastSync.Valid {
		t := lastSync.Time
		c.LastSyncAt = &t
	}
	return &c, nil
}

func (s *Store) SaveFullSyncConfig(c *model.FullSyncConfig) error {
	if c.SyncMode == "" {
		c.SyncMode = "normal"
	}
	if c.ImageStrategy == "" {
		c.ImageStrategy = "cdn"
	}
	if c.ImageThreads <= 0 {
		c.ImageThreads = 10
	}
	if c.STRMMode == "" {
		c.STRMMode = "proxy_url"
	}
	vB, _ := json.Marshal(normalizeExts(c.VideoExts))
	iB, _ := json.Marshal(normalizeExts(c.ImageExts))
	mB, _ := json.Marshal(normalizeExts(c.MetaExts))
	now := time.Now()
	_, err := s.db.Exec(`UPDATE full_sync_config SET account_id=?,sync_mode=?,remote_cid=?,remote_path=?,local_dir=?,video_exts=?,image_exts=?,meta_exts=?,min_video_mb=?,image_strategy=?,image_threads=?,strm_mode=?,strm_base_url=?,delete_orphans=?,emby_refresh_enabled=?,updated_at=? WHERE id=1`,
		c.AccountID, c.SyncMode, c.RemoteCID, c.RemotePath, c.LocalDir, string(vB), string(iB), string(mB), c.MinVideoMB, c.ImageStrategy, c.ImageThreads, c.STRMMode, c.STRMBaseURL, boolToInt(c.DeleteOrphans), boolToInt(c.EmbyRefreshEnabled), now)
	return err
}

func (s *Store) UpdateFullSyncState(status, summary string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE full_sync_config SET last_sync_at=?,last_sync_status=?,last_sync_summary=?,updated_at=? WHERE id=1`, now, status, summary, now)
	return err
}

// --- Incremental Sync Config ---

func DefaultIncrementalSyncConfig() *model.IncrementalSyncConfig {
	return &model.IncrementalSyncConfig{
		ID:             1,
		AccountID:      1,
		CronExpr:       "*/10 10-23 * * *",
		Enabled:        false,
		LastSyncStatus: "idle",
	}
}

func (s *Store) GetIncrementalSyncConfig() (*model.IncrementalSyncConfig, error) {
	var c model.IncrementalSyncConfig
	var en int
	var lastSync sql.NullTime
	err := s.db.QueryRow(`SELECT id,account_id,cron_expr,enabled,last_event_cursor,last_sync_at,last_sync_status,last_sync_summary,updated_at FROM incremental_sync_config WHERE id=1`).
		Scan(&c.ID, &c.AccountID, &c.CronExpr, &en, &c.LastEventCursor, &lastSync, &c.LastSyncStatus, &c.LastSyncSummary, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.Enabled = en == 1
	if lastSync.Valid {
		t := lastSync.Time
		c.LastSyncAt = &t
	}
	return &c, nil
}

func (s *Store) SaveIncrementalSyncConfig(c *model.IncrementalSyncConfig) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE incremental_sync_config SET account_id=?,cron_expr=?,enabled=?,updated_at=? WHERE id=1`,
		c.AccountID, strings.TrimSpace(c.CronExpr), boolToInt(c.Enabled), now)
	return err
}

func (s *Store) UpdateIncrementalSyncState(status, summary string, cursor int64) error {
	now := time.Now()
	if cursor > 0 {
		_, err := s.db.Exec(`UPDATE incremental_sync_config SET last_sync_at=?,last_sync_status=?,last_sync_summary=?,last_event_cursor=?,updated_at=? WHERE id=1`, now, status, summary, cursor, now)
		return err
	}
	_, err := s.db.Exec(`UPDATE incremental_sync_config SET last_sync_at=?,last_sync_status=?,last_sync_summary=?,updated_at=? WHERE id=1`, now, status, summary, now)
	return err
}

// --- Share Sync Config ---

func DefaultShareSyncConfig() *model.ShareSyncConfig {
	return &model.ShareSyncConfig{
		ID:             1,
		AccountID:      1,
		ShareCode:      "",
		ReceiveCode:    "",
		ShareCID:       "0",
		LocalDir:       "./strm",
		VideoExts:      []string{"mp4", "mkv", "iso", "ts", "avi", "wmv", "rmvb", "mp3", "flac"},
		ImageExts:      []string{"jpg", "png"},
		MetaExts:       []string{},
		MinVideoMB:     0,
		APIIntervalSec: 0.0,
		ImageThreads:   10,
		ReceiveSaveCID: "0",
		LastSyncStatus: "idle",
	}
}

func (s *Store) GetShareSyncConfig() (*model.ShareSyncConfig, error) {
	var c model.ShareSyncConfig
	var vJSON, iJSON, mJSON string
	var lastSync sql.NullTime
	err := s.db.QueryRow(`SELECT id,account_id,share_code,receive_code,share_cid,local_dir,video_exts,image_exts,meta_exts,min_video_mb,api_interval_sec,image_threads,strm_base_url,receive_save_cid,last_sync_at,last_sync_status,last_sync_summary,updated_at FROM share_sync_config WHERE id=1`).
		Scan(&c.ID, &c.AccountID, &c.ShareCode, &c.ReceiveCode, &c.ShareCID, &c.LocalDir, &vJSON, &iJSON, &mJSON, &c.MinVideoMB, &c.APIIntervalSec, &c.ImageThreads, &c.STRMBaseURL, &c.ReceiveSaveCID, &lastSync, &c.LastSyncStatus, &c.LastSyncSummary, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(vJSON), &c.VideoExts)
	_ = json.Unmarshal([]byte(iJSON), &c.ImageExts)
	_ = json.Unmarshal([]byte(mJSON), &c.MetaExts)
	if c.VideoExts == nil {
		c.VideoExts = []string{}
	}
	if c.ImageExts == nil {
		c.ImageExts = []string{}
	}
	if c.MetaExts == nil {
		c.MetaExts = []string{}
	}
	if lastSync.Valid {
		t := lastSync.Time
		c.LastSyncAt = &t
	}
	return &c, nil
}

func (s *Store) SaveShareSyncConfig(c *model.ShareSyncConfig) error {
	if c.ShareCID == "" {
		c.ShareCID = "0"
	}
	if c.ImageThreads <= 0 {
		c.ImageThreads = 10
	}
	vB, _ := json.Marshal(normalizeExts(c.VideoExts))
	iB, _ := json.Marshal(normalizeExts(c.ImageExts))
	mB, _ := json.Marshal(normalizeExts(c.MetaExts))
	now := time.Now()
	_, err := s.db.Exec(`UPDATE share_sync_config SET account_id=?,share_code=?,receive_code=?,share_cid=?,local_dir=?,video_exts=?,image_exts=?,meta_exts=?,min_video_mb=?,api_interval_sec=?,image_threads=?,strm_base_url=?,receive_save_cid=?,updated_at=? WHERE id=1`,
		c.AccountID, strings.TrimSpace(c.ShareCode), strings.TrimSpace(c.ReceiveCode), strings.TrimSpace(c.ShareCID), c.LocalDir, string(vB), string(iB), string(mB), c.MinVideoMB, c.APIIntervalSec, c.ImageThreads, c.STRMBaseURL, c.ReceiveSaveCID, now)
	return err
}

func (s *Store) UpdateShareSyncState(status, summary string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE share_sync_config SET last_sync_at=?,last_sync_status=?,last_sync_summary=?,updated_at=? WHERE id=1`, now, status, summary, now)
	return err
}

// --- Accounts ---

func (s *Store) ListAccounts() ([]model.Account, error) {
	rows, err := s.db.Query(`SELECT id,name,mode,app_id,app_secret,access_token,refresh_token,token_expire_at,cookie,user_agent,rate_limit_qps,enabled,created_at,updated_at FROM accounts ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.Account
	for rows.Next() {
		var a model.Account
		var enabled int
		if err := rows.Scan(&a.ID, &a.Name, &a.Mode, &a.AppID, &a.AppSecret, &a.AccessToken, &a.RefreshToken, &a.TokenExpireAt, &a.Cookie, &a.UserAgent, &a.RateLimitQPS, &enabled, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.AccessToken = s.decryptSecret(a.AccessToken)
		a.RefreshToken = s.decryptSecret(a.RefreshToken)
		a.Cookie = s.decryptSecret(a.Cookie)
		a.Enabled = enabled == 1
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) GetAccount(id int64) (*model.Account, error) {
	var a model.Account
	var enabled int
	err := s.db.QueryRow(`SELECT id,name,mode,app_id,app_secret,access_token,refresh_token,token_expire_at,cookie,user_agent,rate_limit_qps,enabled,created_at,updated_at FROM accounts WHERE id=?`, id).
		Scan(&a.ID, &a.Name, &a.Mode, &a.AppID, &a.AppSecret, &a.AccessToken, &a.RefreshToken, &a.TokenExpireAt, &a.Cookie, &a.UserAgent, &a.RateLimitQPS, &enabled, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	a.AccessToken = s.decryptSecret(a.AccessToken)
	a.RefreshToken = s.decryptSecret(a.RefreshToken)
	a.Cookie = s.decryptSecret(a.Cookie)
	a.Enabled = enabled == 1
	return &a, nil
}

func (s *Store) SaveAccount(a *model.Account) error {
	if a.Mode == "" {
		a.Mode = model.DriverModeHybrid
	}
	if a.RateLimitQPS <= 0 {
		a.RateLimitQPS = 2.0
	}
	if a.UserAgent == "" {
		a.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	}
	encAT := s.encryptSecret(a.AccessToken)
	encRT := s.encryptSecret(a.RefreshToken)
	encCK := s.encryptSecret(a.Cookie)
	now := time.Now()
	if a.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO accounts (name,mode,app_id,app_secret,access_token,refresh_token,token_expire_at,cookie,user_agent,rate_limit_qps,enabled,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.Name, a.Mode, a.AppID, a.AppSecret, encAT, encRT, a.TokenExpireAt, encCK, a.UserAgent, a.RateLimitQPS, boolToInt(a.Enabled), now, now)
		if err != nil {
			return err
		}
		a.ID, _ = res.LastInsertId()
		a.CreatedAt = now
		a.UpdatedAt = now
		return nil
	}
	_, err := s.db.Exec(`UPDATE accounts SET name=?,mode=?,app_id=?,app_secret=?,access_token=?,refresh_token=?,token_expire_at=?,cookie=?,user_agent=?,rate_limit_qps=?,enabled=?,updated_at=? WHERE id=?`,
		a.Name, a.Mode, a.AppID, a.AppSecret, encAT, encRT, a.TokenExpireAt, encCK, a.UserAgent, a.RateLimitQPS, boolToInt(a.Enabled), now, a.ID)
	a.UpdatedAt = now
	return err
}

func (s *Store) DeleteAccount(id int64) error {
	_, err := s.db.Exec(`DELETE FROM accounts WHERE id=?`, id)
	return err
}

// --- Legacy Multi Sync Tasks (retained for compatibility) ---

func (s *Store) ListSyncTasks() ([]model.SyncTask, error) {
	rows, err := s.db.Query(`SELECT id,account_id,name,remote_cid,remote_path,local_dir,strm_mode,strm_base_url,video_exts,meta_exts,download_meta,delete_orphans,enable_incremental,cron_interval_sec,last_event_cursor,last_sync_at,last_sync_status,last_sync_summary,emby_refresh_enabled,enabled,created_at,updated_at FROM sync_tasks ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.SyncTask
	for rows.Next() {
		t, err := scanSyncTask(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *t)
	}
	return list, rows.Err()
}

func (s *Store) GetSyncTask(id int64) (*model.SyncTask, error) {
	row := s.db.QueryRow(`SELECT id,account_id,name,remote_cid,remote_path,local_dir,strm_mode,strm_base_url,video_exts,meta_exts,download_meta,delete_orphans,enable_incremental,cron_interval_sec,last_event_cursor,last_sync_at,last_sync_status,last_sync_summary,emby_refresh_enabled,enabled,created_at,updated_at FROM sync_tasks WHERE id=?`, id)
	return scanSyncTask(row)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSyncTask(sc scanner) (*model.SyncTask, error) {
	var t model.SyncTask
	var dlMeta, delOrph, inc, embyRef, en int
	var lastSync sql.NullTime
	if err := sc.Scan(&t.ID, &t.AccountID, &t.Name, &t.RemoteCID, &t.RemotePath, &t.LocalDir, &t.STRMMode, &t.STRMBaseURL, &t.VideoExts, &t.MetaExts, &dlMeta, &delOrph, &inc, &t.CronIntervalSec, &t.LastEventCursor, &lastSync, &t.LastSyncStatus, &t.LastSyncSummary, &embyRef, &en, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.DownloadMeta = dlMeta == 1
	t.DeleteOrphans = delOrph == 1
	t.EnableIncremental = inc == 1
	t.EmbyRefreshEnabled = embyRef == 1
	t.Enabled = en == 1
	if lastSync.Valid {
		v := lastSync.Time
		t.LastSyncAt = &v
	}
	return &t, nil
}

func (s *Store) SaveSyncTask(t *model.SyncTask) error {
	if t.STRMMode == "" {
		t.STRMMode = "proxy_url"
	}
	if t.VideoExts == "" {
		t.VideoExts = ".mkv,.mp4,.iso,.ts,.avi,.mov,.rmvb,.wmv,.flv,.m2ts,.webm"
	}
	if t.MetaExts == "" {
		t.MetaExts = ".nfo,.srt,.ass,.ssa,.sub,.jpg,.jpeg,.png"
	}
	if t.CronIntervalSec <= 0 {
		t.CronIntervalSec = 300
	}
	now := time.Now()
	if t.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO sync_tasks (account_id,name,remote_cid,remote_path,local_dir,strm_mode,strm_base_url,video_exts,meta_exts,download_meta,delete_orphans,enable_incremental,cron_interval_sec,last_event_cursor,last_sync_status,last_sync_summary,emby_refresh_enabled,enabled,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			t.AccountID, t.Name, t.RemoteCID, t.RemotePath, t.LocalDir, t.STRMMode, t.STRMBaseURL, t.VideoExts, t.MetaExts, boolToInt(t.DownloadMeta), boolToInt(t.DeleteOrphans), boolToInt(t.EnableIncremental), t.CronIntervalSec, t.LastEventCursor, "idle", "", boolToInt(t.EmbyRefreshEnabled), boolToInt(t.Enabled), now, now)
		if err != nil {
			return err
		}
		t.ID, _ = res.LastInsertId()
		t.CreatedAt = now
		t.UpdatedAt = now
		return nil
	}
	_, err := s.db.Exec(`UPDATE sync_tasks SET account_id=?,name=?,remote_cid=?,remote_path=?,local_dir=?,strm_mode=?,strm_base_url=?,video_exts=?,meta_exts=?,download_meta=?,delete_orphans=?,enable_incremental=?,cron_interval_sec=?,emby_refresh_enabled=?,enabled=?,updated_at=? WHERE id=?`,
		t.AccountID, t.Name, t.RemoteCID, t.RemotePath, t.LocalDir, t.STRMMode, t.STRMBaseURL, t.VideoExts, t.MetaExts, boolToInt(t.DownloadMeta), boolToInt(t.DeleteOrphans), boolToInt(t.EnableIncremental), t.CronIntervalSec, boolToInt(t.EmbyRefreshEnabled), boolToInt(t.Enabled), now, t.ID)
	t.UpdatedAt = now
	return err
}

func (s *Store) UpdateSyncTaskState(id int64, status, summary string, cursor int64) error {
	now := time.Now()
	if cursor > 0 {
		_, err := s.db.Exec(`UPDATE sync_tasks SET last_sync_at=?,last_sync_status=?,last_sync_summary=?,last_event_cursor=?,updated_at=? WHERE id=?`, now, status, summary, cursor, now, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE sync_tasks SET last_sync_at=?,last_sync_status=?,last_sync_summary=?,updated_at=? WHERE id=?`, now, status, summary, now, id)
	return err
}

func (s *Store) DeleteSyncTask(id int64) error {
	_, _ = s.db.Exec(`DELETE FROM file_index WHERE task_id=?`, id)
	_, err := s.db.Exec(`DELETE FROM sync_tasks WHERE id=?`, id)
	return err
}

// --- File Index & Sync Records ---

const fileIndexCols = `id,task_id,account_id,file_id,parent_id,parent_name,pickcode,name,ext,file_category,rel_path,local_strm,thumb_url,source_type,share_code,receive_code,size,sha1,is_dir,mod_time,created_at,updated_at`

func (s *Store) UpsertFileIndex(f *model.FileIndex) error {
	now := time.Now()
	if f.SourceType == "" {
		f.SourceType = "full"
	}
	if f.FileCategory == "" {
		if f.IsDir {
			f.FileCategory = "dir"
		} else {
			f.FileCategory = "other"
		}
	}
	createdAt := f.CreatedAt
	if createdAt.IsZero() {
		if f.ModTime > 0 {
			createdAt = time.Unix(f.ModTime, 0)
		} else {
			createdAt = now
		}
	}
	_, err := s.db.Exec(`
INSERT INTO file_index (task_id,account_id,file_id,parent_id,parent_name,pickcode,name,ext,file_category,rel_path,local_strm,thumb_url,source_type,share_code,receive_code,size,sha1,is_dir,mod_time,created_at,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(task_id, file_id) DO UPDATE SET
	account_id=excluded.account_id,
	parent_id=excluded.parent_id,
	parent_name=excluded.parent_name,
	pickcode=excluded.pickcode,
	name=excluded.name,
	ext=excluded.ext,
	file_category=excluded.file_category,
	rel_path=excluded.rel_path,
	local_strm=excluded.local_strm,
	thumb_url=excluded.thumb_url,
	source_type=excluded.source_type,
	share_code=excluded.share_code,
	receive_code=excluded.receive_code,
	size=excluded.size,
	sha1=excluded.sha1,
	is_dir=excluded.is_dir,
	mod_time=excluded.mod_time,
	updated_at=excluded.updated_at`,
		f.TaskID, f.AccountID, f.FileID, f.ParentID, f.ParentName, f.PickCode, f.Name, strings.TrimPrefix(strings.ToLower(f.Ext), "."), f.FileCategory, f.RelPath, f.LocalSTRM, f.ThumbURL, f.SourceType, f.ShareCode, f.ReceiveCode, f.Size, f.SHA1, boolToInt(f.IsDir), f.ModTime, createdAt, now)
	return err
}

func (s *Store) UpsertFileIndexBatch(items []*model.FileIndex) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO file_index (task_id,account_id,file_id,parent_id,parent_name,pickcode,name,ext,file_category,rel_path,local_strm,thumb_url,source_type,share_code,receive_code,size,sha1,is_dir,mod_time,created_at,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(task_id, file_id) DO UPDATE SET
	account_id=excluded.account_id,
	parent_id=excluded.parent_id,
	parent_name=excluded.parent_name,
	pickcode=excluded.pickcode,
	name=excluded.name,
	ext=excluded.ext,
	file_category=excluded.file_category,
	rel_path=excluded.rel_path,
	local_strm=excluded.local_strm,
	thumb_url=excluded.thumb_url,
	source_type=excluded.source_type,
	share_code=excluded.share_code,
	receive_code=excluded.receive_code,
	size=excluded.size,
	sha1=excluded.sha1,
	is_dir=excluded.is_dir,
	mod_time=excluded.mod_time,
	updated_at=excluded.updated_at`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	now := time.Now()
	for _, f := range items {
		srcType := f.SourceType
		if srcType == "" {
			srcType = "full"
		}
		cat := f.FileCategory
		if cat == "" {
			if f.IsDir {
				cat = "dir"
			} else {
				cat = "other"
			}
		}
		createdAt := f.CreatedAt
		if createdAt.IsZero() {
			if f.ModTime > 0 {
				createdAt = time.Unix(f.ModTime, 0)
			} else {
				createdAt = now
			}
		}
		if _, err := stmt.Exec(
			f.TaskID, f.AccountID, f.FileID, f.ParentID, f.ParentName, f.PickCode, f.Name,
			strings.TrimPrefix(strings.ToLower(f.Ext), "."), cat, f.RelPath, f.LocalSTRM,
			f.ThumbURL, srcType, f.ShareCode, f.ReceiveCode, f.Size, f.SHA1,
			boolToInt(f.IsDir), f.ModTime, createdAt, now,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ListFileIndexByTask(taskID int64) ([]model.FileIndex, error) {
	rows, err := s.db.Query(`SELECT `+fileIndexCols+` FROM file_index WHERE task_id=?`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.FileIndex
	for rows.Next() {
		f, err := scanFileIndex(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *f)
	}
	return list, rows.Err()
}

func (s *Store) QuerySyncRecords(q model.SyncRecordQuery) (*model.SyncRecordPage, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 10
	}
	if q.PageSize > 200 {
		q.PageSize = 200
	}

	conds := []string{"task_id >= 0"}
	var args []any
	// Older records use time.Time.String, with a compact UTC offset and zone
	// name. SQLite's date functions expect a colon in the offset.
	const createdAt = `COALESCE(unixepoch(created_at), unixepoch(
		substr(created_at, 1, 19) ||
		substr(created_at, 20 + instr(substr(created_at, 20), ' '), 3) || ':' ||
		substr(created_at, 23 + instr(substr(created_at, 20), ' '), 2)))`

	switch q.Type {
	case "dir":
		conds = append(conds, "is_dir = 1")
	case "file":
		conds = append(conds, "is_dir = 0")
	}
	if ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(q.Ext)), "."); ext != "" {
		conds = append(conds, "ext = ?")
		args = append(args, ext)
	}
	if fid := strings.TrimSpace(q.FileID); fid != "" {
		conds = append(conds, "file_id = ?")
		args = append(args, fid)
	}
	if pid := strings.TrimSpace(q.ParentID); pid != "" {
		conds = append(conds, "parent_id = ?")
		args = append(args, pid)
	}
	if name := strings.TrimSpace(q.Name); name != "" {
		conds = append(conds, "name LIKE ?")
		args = append(args, "%"+name+"%")
	}
	if src := strings.TrimSpace(q.Source); src != "" {
		conds = append(conds, "source_type = ?")
		args = append(args, src)
	}
	if q.Days > 0 && q.Days <= 365 {
		conds = append(conds, createdAt+" >= ?")
		args = append(args, time.Now().UTC().AddDate(0, 0, -q.Days).Unix())
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM file_index"+where, args...).Scan(&total); err != nil {
		return nil, err
	}

	offset := (q.Page - 1) * q.PageSize
	queryArgs := append(append([]any{}, args...), q.PageSize, offset)
	order := "name ASC, id DESC"
	switch q.Sort {
	case "latest":
		order = createdAt + " DESC, id DESC"
	case "oldest":
		order = createdAt + " ASC, id ASC"
	}
	rows, err := s.db.Query("SELECT "+fileIndexCols+" FROM file_index"+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]model.FileIndex, 0)
	for rows.Next() {
		f, err := scanFileIndex(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *f)
	}
	return &model.SyncRecordPage{
		Items:    items,
		Total:    total,
		Page:     q.Page,
		PageSize: q.PageSize,
	}, rows.Err()
}

func (s *Store) BatchDeleteFileIndex(ids []int64) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	inClause := strings.Join(placeholders, ",")

	rows, err := s.db.Query("SELECT local_strm FROM file_index WHERE task_id >= 0 AND id IN ("+inClause+") AND local_strm != ''", args...)
	var strms []string
	if err == nil {
		for rows.Next() {
			var p string
			if rows.Scan(&p) == nil && p != "" {
				strms = append(strms, p)
			}
		}
		_ = rows.Close()
	}

	_, err = s.db.Exec("DELETE FROM file_index WHERE task_id >= 0 AND id IN ("+inClause+")", args...)
	return strms, err
}

func (s *Store) ClearFileIndex() error {
	_, err := s.db.Exec("DELETE FROM file_index WHERE task_id >= 0")
	return err
}

func (s *Store) FindFileIndexByPickCode(pickcode string) (*model.FileIndex, error) {
	row := s.db.QueryRow(`SELECT `+fileIndexCols+` FROM file_index WHERE task_id >= 0 AND pickcode=? LIMIT 1`, pickcode)
	return scanFileIndex(row)
}

func (s *Store) FindFileIndexByLocalSTRM(localSTRM string) (*model.FileIndex, error) {
	row := s.db.QueryRow(`SELECT `+fileIndexCols+` FROM file_index WHERE task_id >= 0 AND local_strm=? LIMIT 1`, localSTRM)
	return scanFileIndex(row)
}

func (s *Store) FindFileIndexByTaskAndRelPath(taskID int64, relPath string) (*model.FileIndex, error) {
	row := s.db.QueryRow(`SELECT `+fileIndexCols+` FROM file_index WHERE task_id=? AND rel_path=? LIMIT 1`, taskID, relPath)
	return scanFileIndex(row)
}

func (s *Store) SearchFileIndex(keyword string, limit int) ([]model.FileIndex, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT `+fileIndexCols+` FROM file_index WHERE task_id >= 0 AND is_dir=0 AND name LIKE ? ORDER BY updated_at DESC LIMIT ?`, "%"+keyword+"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.FileIndex
	for rows.Next() {
		f, err := scanFileIndex(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *f)
	}
	return list, rows.Err()
}

func (s *Store) DeleteFileIndex(taskID int64, fileID string) error {
	_, err := s.db.Exec(`DELETE FROM file_index WHERE task_id=? AND file_id=?`, taskID, fileID)
	return err
}

func scanFileIndex(sc scanner) (*model.FileIndex, error) {
	var f model.FileIndex
	var isDir int
	if err := sc.Scan(&f.ID, &f.TaskID, &f.AccountID, &f.FileID, &f.ParentID, &f.ParentName, &f.PickCode, &f.Name, &f.Ext, &f.FileCategory, &f.RelPath, &f.LocalSTRM, &f.ThumbURL, &f.SourceType, &f.ShareCode, &f.ReceiveCode, &f.Size, &f.SHA1, &isDir, &f.ModTime, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	f.IsDir = isDir == 1
	return &f, nil
}

// --- Proxy Config & Logs ---

func (s *Store) GetProxyConfig() (*model.ProxyConfig, error) {
	var p model.ProxyConfig
	var en, fb, ua int
	var neEn, forbidMain, p2pEn, wkEn, autoPoolVIP, antiPre, portalEn, autoRec, rwPB int
	err := s.db.QueryRow(`SELECT id,enabled,listen_port,upstream_url,upstream_type,api_key,default_account_id,mount_prefix,local_strm_root,cache_ttl_sec,fallback_direct,pass_client_ua,
		skyproxy_enabled,forbid_main_direct,enable_p2p_rapid,enable_worker_pool,auto_pool_user_vip,sticky_session_sec,cooldown_sec,enable_anti_preload,enable_self_portal,cache_dir_name,lru_clean_interval_min,auto_clean_recycle,rewrite_playback_info,path_mapping_rules,external_base_url
		FROM proxy_config WHERE id=1`).
		Scan(&p.ID, &en, &p.ListenPort, &p.UpstreamURL, &p.UpstreamType, &p.APIKey, &p.DefaultAcctID, &p.MountPrefix, &p.LocalSTRMRoot, &p.CacheTTLSec, &fb, &ua,
			&neEn, &forbidMain, &p2pEn, &wkEn, &autoPoolVIP, &p.StickySessionSec, &p.CooldownSec, &antiPre, &portalEn, &p.CacheDirName, &p.LRUCleanIntervalMin, &autoRec, &rwPB, &p.PathMappingRules, &p.ExternalBaseURL)
	if err != nil {
		return nil, err
	}
	p.Enabled = en == 1
	p.FallbackDirect = fb == 1
	p.PassClientUA = ua == 1
	p.SkyProxyEnabled = neEn == 1
	p.ForbidMainDirect = forbidMain == 1
	p.EnableP2PRapid = p2pEn == 1
	p.EnableWorkerPool = wkEn == 1
	p.AutoPoolUserVIP = autoPoolVIP == 1
	p.EnableAntiPreload = antiPre == 1
	p.EnableSelfPortal = portalEn == 1
	p.AutoCleanRecycle = autoRec == 1
	p.RewritePlaybackInfo = rwPB == 1
	if p.ListenPort <= 0 || p.ListenPort > 65535 {
		p.ListenPort = 8095
	}
	if p.StickySessionSec <= 0 {
		p.StickySessionSec = 3600
	}
	if p.CooldownSec <= 0 {
		p.CooldownSec = 180
	}
	if strings.TrimSpace(p.CacheDirName) == "" {
		p.CacheDirName = "SkyStrm_Cache"
	}
	if p.LRUCleanIntervalMin <= 0 {
		p.LRUCleanIntervalMin = 30
	}
	return &p, nil
}

func (s *Store) SaveProxyConfig(p *model.ProxyConfig) error {
	if p.ListenPort <= 0 || p.ListenPort > 65535 {
		p.ListenPort = 8095
	}
	if p.CacheTTLSec <= 0 {
		p.CacheTTLSec = 900
	}
	if p.UpstreamType == "" {
		p.UpstreamType = "emby"
	}
	if p.StickySessionSec <= 0 {
		p.StickySessionSec = 3600
	}
	if p.CooldownSec <= 0 {
		p.CooldownSec = 180
	}
	if strings.TrimSpace(p.CacheDirName) == "" {
		p.CacheDirName = "SkyStrm_Cache"
	}
	if p.LRUCleanIntervalMin <= 0 {
		p.LRUCleanIntervalMin = 30
	}
	_, err := s.db.Exec(`UPDATE proxy_config SET
		enabled=?,listen_port=?,upstream_url=?,upstream_type=?,api_key=?,default_account_id=?,mount_prefix=?,local_strm_root=?,cache_ttl_sec=?,fallback_direct=?,pass_client_ua=?,
		skyproxy_enabled=?,forbid_main_direct=?,enable_p2p_rapid=?,enable_worker_pool=?,auto_pool_user_vip=?,sticky_session_sec=?,cooldown_sec=?,enable_anti_preload=?,enable_self_portal=?,cache_dir_name=?,lru_clean_interval_min=?,auto_clean_recycle=?,rewrite_playback_info=?,path_mapping_rules=?,external_base_url=?
		WHERE id=1`,
		boolToInt(p.Enabled), p.ListenPort, strings.TrimSpace(p.UpstreamURL), p.UpstreamType, strings.TrimSpace(p.APIKey), p.DefaultAcctID, p.MountPrefix, p.LocalSTRMRoot, p.CacheTTLSec, boolToInt(p.FallbackDirect), boolToInt(p.PassClientUA),
		boolToInt(p.SkyProxyEnabled), boolToInt(p.ForbidMainDirect), boolToInt(p.EnableP2PRapid), boolToInt(p.EnableWorkerPool), boolToInt(p.AutoPoolUserVIP), p.StickySessionSec, p.CooldownSec, boolToInt(p.EnableAntiPreload), boolToInt(p.EnableSelfPortal), strings.TrimSpace(p.CacheDirName), p.LRUCleanIntervalMin, boolToInt(p.AutoCleanRecycle), boolToInt(p.RewritePlaybackInfo), p.PathMappingRules, strings.TrimRight(strings.TrimSpace(p.ExternalBaseURL), "/"))
	return err
}

func (s *Store) AddProxyPlayLog(l *model.ProxyPlayLog) error {
	_, err := s.db.Exec(`INSERT INTO proxy_play_logs (item_id,file_name,pickcode,client_ip,user_agent,emby_user,account_label,tier,latency_ms,status,detail) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		l.ItemID, l.FileName, l.PickCode, l.ClientIP, l.UserAgent, l.EmbyUser, l.AccountLabel, l.Tier, l.LatencyMS, l.Status, l.Detail)
	return err
}

func (s *Store) ListProxyPlayLogs(limit int) ([]model.ProxyPlayLog, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT id,item_id,file_name,pickcode,client_ip,user_agent,emby_user,account_label,tier,latency_ms,status,detail,created_at FROM proxy_play_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.ProxyPlayLog
	for rows.Next() {
		var l model.ProxyPlayLog
		if err := rows.Scan(&l.ID, &l.ItemID, &l.FileName, &l.PickCode, &l.ClientIP, &l.UserAgent, &l.EmbyUser, &l.AccountLabel, &l.Tier, &l.LatencyMS, &l.Status, &l.Detail, &l.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// --- Organize Rules & Records ---

func (s *Store) ListOrganizeRules() ([]model.OrganizeRule, error) {
	rows, err := s.db.Query(`SELECT id,account_id,name,source_cid,target_movie_cid,target_tv_cid,movie_template,tv_template,tmdb_api_key,language,enabled,created_at FROM organize_rules ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.OrganizeRule
	for rows.Next() {
		var r model.OrganizeRule
		var en int
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Name, &r.SourceCID, &r.TargetMovieCID, &r.TargetTVCID, &r.MovieTemplate, &r.TVTemplate, &r.TMDBAPIKey, &r.Language, &en, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Enabled = en == 1
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) GetOrganizeRule(id int64) (*model.OrganizeRule, error) {
	var r model.OrganizeRule
	var en int
	err := s.db.QueryRow(`SELECT id,account_id,name,source_cid,target_movie_cid,target_tv_cid,movie_template,tv_template,tmdb_api_key,language,enabled,created_at FROM organize_rules WHERE id=?`, id).
		Scan(&r.ID, &r.AccountID, &r.Name, &r.SourceCID, &r.TargetMovieCID, &r.TargetTVCID, &r.MovieTemplate, &r.TVTemplate, &r.TMDBAPIKey, &r.Language, &en, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	r.Enabled = en == 1
	return &r, nil
}

func (s *Store) SaveOrganizeRule(r *model.OrganizeRule) error {
	if r.MovieTemplate == "" {
		r.MovieTemplate = "{title} ({year})/{title} ({year}){ext}"
	}
	if r.TVTemplate == "" {
		r.TVTemplate = "{title} ({year})/Season {season2}/{title} - S{season2}E{episode2}{ext}"
	}
	if r.Language == "" {
		r.Language = "zh-CN"
	}
	if r.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO organize_rules (account_id,name,source_cid,target_movie_cid,target_tv_cid,movie_template,tv_template,tmdb_api_key,language,enabled) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			r.AccountID, r.Name, r.SourceCID, r.TargetMovieCID, r.TargetTVCID, r.MovieTemplate, r.TVTemplate, r.TMDBAPIKey, r.Language, boolToInt(r.Enabled))
		if err != nil {
			return err
		}
		r.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := s.db.Exec(`UPDATE organize_rules SET account_id=?,name=?,source_cid=?,target_movie_cid=?,target_tv_cid=?,movie_template=?,tv_template=?,tmdb_api_key=?,language=?,enabled=? WHERE id=?`,
		r.AccountID, r.Name, r.SourceCID, r.TargetMovieCID, r.TargetTVCID, r.MovieTemplate, r.TVTemplate, r.TMDBAPIKey, r.Language, boolToInt(r.Enabled), r.ID)
	return err
}

func (s *Store) DeleteOrganizeRule(id int64) error {
	_, err := s.db.Exec(`DELETE FROM organize_rules WHERE id=?`, id)
	return err
}

func (s *Store) AddOrganizeRecord(r *model.OrganizeRecord) error {
	return addOrganizeRecord(s.db.Exec, r)
}

func addOrganizeRecord(exec func(string, ...any) (sql.Result, error), r *model.OrganizeRecord) error {
	res, err := exec(`INSERT INTO organize_records (rule_id,file_id,source_name,target_path,media_type,tmdb_id,title,year,status,error_msg) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		r.RuleID, r.FileID, r.SourceName, r.TargetPath, r.MediaType, r.TMDBID, r.Title, r.Year, r.Status, r.ErrorMsg)
	if err != nil {
		return err
	}
	r.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) ListOrganizeRecords(limit int) ([]model.OrganizeRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id,rule_id,file_id,source_name,target_path,media_type,tmdb_id,title,year,status,error_msg,created_at FROM organize_records ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.OrganizeRecord
	for rows.Next() {
		var r model.OrganizeRecord
		if err := rows.Scan(&r.ID, &r.RuleID, &r.FileID, &r.SourceName, &r.TargetPath, &r.MediaType, &r.TMDBID, &r.Title, &r.Year, &r.Status, &r.ErrorMsg, &r.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// --- Watcher & Bot Config ---

func (s *Store) GetWatcherConfig() (*model.WatcherConfig, error) {
	var w model.WatcherConfig
	var en int
	err := s.db.QueryRow(`SELECT id,enabled,watch_dir,account_id,task_id,include_exts,debounce_sec FROM watcher_config WHERE id=1`).
		Scan(&w.ID, &en, &w.WatchDir, &w.AccountID, &w.TaskID, &w.IncludeExts, &w.DebounceSec)
	if err != nil {
		return nil, err
	}
	w.Enabled = en == 1
	return &w, nil
}

func (s *Store) SaveWatcherConfig(w *model.WatcherConfig) error {
	if w.DebounceSec <= 0 {
		w.DebounceSec = 5
	}
	_, err := s.db.Exec(`UPDATE watcher_config SET enabled=?,watch_dir=?,account_id=?,task_id=?,include_exts=?,debounce_sec=? WHERE id=1`,
		boolToInt(w.Enabled), w.WatchDir, w.AccountID, w.TaskID, w.IncludeExts, w.DebounceSec)
	return err
}

func (s *Store) GetBotConfig() (*model.BotConfig, error) {
	var b model.BotConfig
	var tgEn, wcEn int
	err := s.db.QueryRow(`SELECT id,tg_enabled,tg_bot_token,tg_allowed_users,tg_proxy_url,wecom_enabled,wecom_corp_id,wecom_agent_id,wecom_secret,wecom_api_proxy,wecom_token,wecom_encoding_aes,search_api_url,default_save_cid,default_account_id FROM bot_config WHERE id=1`).
		Scan(&b.ID, &tgEn, &b.TGBotToken, &b.TGAllowedUsers, &b.TGProxyURL, &wcEn, &b.WeComCorpID, &b.WeComAgentID, &b.WeComSecret, &b.WeComAPIProxy, &b.WeComToken, &b.WeComEncodingAES, &b.SearchAPIURL, &b.DefaultSaveCID, &b.DefaultAccountID)
	if err != nil {
		return nil, err
	}
	b.TGEnabled = tgEn == 1
	b.WeComEnabled = wcEn == 1
	if strings.TrimSpace(b.WeComAPIProxy) == "" {
		b.WeComAPIProxy = "https://qyapi.weixin.qq.com"
	}
	return &b, nil
}

func (s *Store) SaveBotConfig(b *model.BotConfig) error {
	if strings.TrimSpace(b.WeComAPIProxy) == "" {
		b.WeComAPIProxy = "https://qyapi.weixin.qq.com"
	}
	_, err := s.db.Exec(`UPDATE bot_config SET tg_enabled=?,tg_bot_token=?,tg_allowed_users=?,tg_proxy_url=?,wecom_enabled=?,wecom_corp_id=?,wecom_agent_id=?,wecom_secret=?,wecom_api_proxy=?,wecom_token=?,wecom_encoding_aes=?,search_api_url=?,default_save_cid=?,default_account_id=? WHERE id=1`,
		boolToInt(b.TGEnabled), strings.TrimSpace(b.TGBotToken), strings.TrimSpace(b.TGAllowedUsers), strings.TrimSpace(b.TGProxyURL), boolToInt(b.WeComEnabled), strings.TrimSpace(b.WeComCorpID), strings.TrimSpace(b.WeComAgentID), strings.TrimSpace(b.WeComSecret), strings.TrimRight(strings.TrimSpace(b.WeComAPIProxy), "/"), strings.TrimSpace(b.WeComToken), strings.TrimSpace(b.WeComEncodingAES), b.SearchAPIURL, b.DefaultSaveCID, b.DefaultAccountID)
	return err
}

func (s *Store) GetDashboardStats() (*model.DashboardStats, error) {
	var st model.DashboardStats
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&st.AccountCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sync_tasks`).Scan(&st.TaskCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM file_index WHERE task_id >= 0 AND is_dir=0`).Scan(&st.IndexedFiles)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM file_index WHERE task_id >= 0 AND local_strm != ''`).Scan(&st.STRMFiles)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM proxy_play_logs WHERE status='302'`).Scan(&st.Play302Count)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM organize_records WHERE status='done'`).Scan(&st.OrganizedCnt)
	var pEn, wEn int
	_ = s.db.QueryRow(`SELECT enabled FROM proxy_config WHERE id=1`).Scan(&pEn)
	_ = s.db.QueryRow(`SELECT enabled FROM watcher_config WHERE id=1`).Scan(&wEn)
	st.ProxyEnabled = pEn == 1
	st.WatcherActive = wEn == 1
	return &st, nil
}

func normalizeExts(exts []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(exts))
	for _, e := range exts {
		e = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(e)), ".")
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
