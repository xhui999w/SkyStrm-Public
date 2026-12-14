package model

import "time"

// DriverMode controls how 115 APIs are invoked.
type DriverMode string

const (
	DriverModeOpenAPI DriverMode = "openapi"
	DriverModeCookie  DriverMode = "cookie"
	DriverModeHybrid  DriverMode = "hybrid"
)

// CoreConfig holds the 6-tab Core Configuration ("核心配置").
type CoreConfig struct {
	ID int64 `json:"id"`
	// Tab 1: 115账号
	CookieFilePath   string  `json:"cookie_file_path"`
	CookieDeviceType string  `json:"cookie_device_type"` // ios|android|web|linux|mac|windows|tv|wechatmini|alipaymini
	EnableOpenAPI    bool    `json:"enable_openapi"`
	OpenAPIAppID     string  `json:"openapi_app_id"`
	APIIntervalSec   float64 `json:"api_interval_sec"`
	AccountInfoText  string  `json:"account_info_text"`
	// Tab 2: STRM配置
	STRMBaseURL   string `json:"strm_base_url"`
	STRMFormat    string `json:"strm_format"`     // "pick_code" | "pick_code_name"
	STRMKeepExt   bool   `json:"strm_keep_ext"`   // 是否保留文件后缀
	STRMExistMode string `json:"strm_exist_mode"` // "overwrite" | "skip"
	// Tab 3: TMDB配置
	TMDBAPIDomain   string `json:"tmdb_api_domain"`
	TMDBImageDomain string `json:"tmdb_image_domain"`
	TMDBAPIKey      string `json:"tmdb_api_key"`
	TMDBLanguage    string `json:"tmdb_language"` // "zh-CN" | "en-US"
	// Tab 4: 代理配置
	HTTPProxy string `json:"http_proxy"`
	// Tab 5: EMBY入库刷新
	EmbyPathRules string `json:"emby_path_rules"` // 格式: 源路径#目标路径
	EmbyPathStyle string `json:"emby_path_style"` // "unix" | "windows"
	EmbyRefreshOn bool   `json:"emby_refresh_on"`
	// Tab 6: EMBY入库通知
	EmbyWebhookToken string    `json:"emby_webhook_token"`
	EmbyNotifyOn     bool      `json:"emby_notify_on"`
	EmbySyncDelete   bool      `json:"emby_sync_delete"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type Account struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Mode          DriverMode `json:"mode"`
	AppID         string     `json:"app_id"`
	AppSecret     string     `json:"app_secret"`
	AccessToken   string     `json:"access_token"`
	RefreshToken  string     `json:"refresh_token"`
	TokenExpireAt int64      `json:"token_expire_at"`
	Cookie        string     `json:"cookie"`
	UserAgent     string     `json:"user_agent"`
	RateLimitQPS  float64    `json:"rate_limit_qps"`
	Enabled       bool       `json:"enabled"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// FullSyncConfig stores the dedicated Full Sync ("全量同步") configuration.
type FullSyncConfig struct {
	ID                 int64      `json:"id"`
	AccountID          int64      `json:"account_id"`
	SyncMode           string     `json:"sync_mode"`      // "normal" | "fast"
	RemoteCID          string     `json:"remote_cid"`     // 115 media library CID
	RemotePath         string     `json:"remote_path"`    // resolved path e.g. /影视库
	LocalDir           string     `json:"local_dir"`      // local STRM dir e.g. /media
	VideoExts          []string   `json:"video_exts"`     // e.g. ["mp4","mkv","iso",...]
	ImageExts          []string   `json:"image_exts"`     // e.g. ["jpg","png","webp"]
	MetaExts           []string   `json:"meta_exts"`      // e.g. ["ass","srt","ssa","nfo"]
	MinVideoMB         int        `json:"min_video_mb"`   // min video size in MB (0 = unlimited)
	ImageStrategy      string     `json:"image_strategy"` // "cdn" | "download_api"
	ImageThreads       int        `json:"image_threads"`  // default 10, effective for CDN mode
	STRMMode           string     `json:"strm_mode"`      // "proxy_url" | "relative" | "raw_path"
	STRMBaseURL        string     `json:"strm_base_url"`
	DeleteOrphans      bool       `json:"delete_orphans"`
	EmbyRefreshEnabled bool       `json:"emby_refresh_enabled"`
	LastSyncAt         *time.Time `json:"last_sync_at,omitempty"`
	LastSyncStatus     string     `json:"last_sync_status"`
	LastSyncSummary    string     `json:"last_sync_summary"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// IncrementalSyncConfig stores the Cron-driven Incremental Sync ("增量同步") configuration.
type IncrementalSyncConfig struct {
	ID              int64      `json:"id"`
	AccountID       int64      `json:"account_id"`
	CronExpr        string     `json:"cron_expr"` // 5-field cron e.g. "*/10 10-23 * * *"
	Enabled         bool       `json:"enabled"`
	LastEventCursor int64      `json:"last_event_cursor"`
	LastSyncAt      *time.Time `json:"last_sync_at,omitempty"`
	LastSyncStatus  string     `json:"last_sync_status"`
	LastSyncSummary string     `json:"last_sync_summary"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ShareSyncConfig stores 115 Share Sync ("115分享同步") configuration.
type ShareSyncConfig struct {
	ID              int64      `json:"id"`
	AccountID       int64      `json:"account_id"`
	ShareCode       string     `json:"share_code"`
	ReceiveCode     string     `json:"receive_code"`
	ShareCID        string     `json:"share_cid"`
	LocalDir        string     `json:"local_dir"`
	VideoExts       []string   `json:"video_exts"`
	ImageExts       []string   `json:"image_exts"`
	MetaExts        []string   `json:"meta_exts"`
	MinVideoMB      int        `json:"min_video_mb"`
	APIIntervalSec  float64    `json:"api_interval_sec"`
	ImageThreads    int        `json:"image_threads"`
	STRMBaseURL     string     `json:"strm_base_url"`
	ReceiveSaveCID  string     `json:"receive_save_cid"` // target CID when saving on share playback
	LastSyncAt      *time.Time `json:"last_sync_at,omitempty"`
	LastSyncStatus  string     `json:"last_sync_status"`
	LastSyncSummary string     `json:"last_sync_summary"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type SyncTask struct {
	ID                 int64      `json:"id"`
	AccountID          int64      `json:"account_id"`
	Name               string     `json:"name"`
	RemoteCID          string     `json:"remote_cid"`
	RemotePath         string     `json:"remote_path"`
	LocalDir           string     `json:"local_dir"`
	STRMMode           string     `json:"strm_mode"`
	STRMBaseURL        string     `json:"strm_base_url"`
	VideoExts          string     `json:"video_exts"`
	MetaExts           string     `json:"meta_exts"`
	DownloadMeta       bool       `json:"download_meta"`
	DeleteOrphans      bool       `json:"delete_orphans"`
	EnableIncremental  bool       `json:"enable_incremental"`
	CronIntervalSec    int        `json:"cron_interval_sec"`
	LastEventCursor    int64      `json:"last_event_cursor"`
	LastSyncAt         *time.Time `json:"last_sync_at,omitempty"`
	LastSyncStatus     string     `json:"last_sync_status"`
	LastSyncSummary    string     `json:"last_sync_summary"`
	EmbyRefreshEnabled bool       `json:"emby_refresh_enabled"`
	Enabled            bool       `json:"enabled"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type FileIndex struct {
	ID           int64     `json:"id"`
	TaskID       int64     `json:"task_id"`
	AccountID    int64     `json:"account_id"`
	FileID       string    `json:"file_id"`
	ParentID     string    `json:"parent_id"`
	ParentName   string    `json:"parent_name"`
	PickCode     string    `json:"pickcode"`
	Name         string    `json:"name"`
	Ext          string    `json:"ext"`
	FileCategory string    `json:"file_category"` // "dir" | "video" | "image" | "meta" | "audio" | "other"
	RelPath      string    `json:"rel_path"`
	LocalSTRM    string    `json:"local_strm"`
	ThumbURL     string    `json:"thumb_url"`
	SourceType   string    `json:"source_type"` // "full" | "incremental" | "share"
	ShareCode    string    `json:"share_code"`
	ReceiveCode  string    `json:"receive_code"`
	Size         int64     `json:"size"`
	SHA1         string    `json:"sha1"`
	IsDir        bool      `json:"is_dir"`
	ModTime      int64     `json:"mod_time"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type SyncRecordQuery struct {
	Type     string `json:"type"` // "all" | "dir" | "file"
	Ext      string `json:"ext"`
	FileID   string `json:"fid"`
	ParentID string `json:"pid"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	Days     int    `json:"days"`
	Sort     string `json:"sort"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type SyncRecordPage struct {
	Items    []FileIndex `json:"items"`
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
}

type SubAccount struct {
	ID              int64     `json:"id"`
	Type            string    `json:"type"`          // "cookie" | "openapi" | "hybrid"
	Nickname        string    `json:"nickname"`      // 账号昵称
	AccountUID      string    `json:"account_uid"`   // 115账号 (UID/用户名)
	CookieType      string    `json:"cookie_type"`   // "web" | "android" | "ios" | "tv" | "alipaymini" | "wechatmini"
	Cookie          string    `json:"cookie"`        // 解密后的 Cookie（落盘时 AES-256-GCM 加密）
	AccessToken     string    `json:"access_token"`  // OpenAPI AccessToken（落盘加密）
	RefreshToken    string    `json:"refresh_token"` // OpenAPI RefreshToken（落盘加密）
	UserAgent       string    `json:"user_agent"`
	RateLimitQPS    float64   `json:"rate_limit_qps"`
	Enabled         bool      `json:"enabled"`
	PoolRole        string    `json:"pool_role"`          // "worker"(公共负载均衡小号池) | "user"(观众自绑个人小号) | "source"(额外源盘秒传池)
	OwnerEmbyUserID string    `json:"owner_emby_user_id"` // 观众自绑时关联的 EmbyUserID
	ShareP2P        bool      `json:"share_p2p"`          // 是否允许参与公共池负载均衡/互助秒传
	IsVIP           bool      `json:"is_vip"`             // 自动检测是否为 115 VIP 会员
	VIPExpire       int64     `json:"vip_expire"`         // VIP 到期时间戳（秒，0 未知）
	CacheCID        string    `json:"cache_cid"`          // 115 网盘 /SkyStrm_Cache 文件夹 CID
	MaxConcurrency  int       `json:"max_concurrency"`    // 单号最大并发直链/秒传数
	MaxCacheGB      int       `json:"max_cache_gb"`       // 缓存容量上限（GB，0 表示不限）
	MaxCacheFiles   int       `json:"max_cache_files"`    // 缓存文件数上限（0 表示不限）
	RecyclePassword string    `json:"recycle_password"`   // 回收站密码（可选）
	HealthStatus    string    `json:"health_status"`      // "healthy" | "cooldown" | "expired" | "disabled"
	CooldownUntil   int64     `json:"cooldown_until"`     // 429 熔断冷却截止时间戳（秒）
	LastError       string    `json:"last_error"`         // 最近一次错误信息
	HitCount        int64     `json:"hit_count"`          // 累计调度命中次数
	ActiveLeases    int       `json:"active_leases,omitempty"`
	CacheFileCount  int64     `json:"cache_file_count,omitempty"`
	CacheTotalBytes int64     `json:"cache_total_bytes,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type SubAccountPage struct {
	Items    []SubAccount `json:"items"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

type EmbyUser struct {
	ID                int64     `json:"id"`
	EmbyUserID        string    `json:"emby_user_id"`
	Username          string    `json:"username"`
	SubAccountID      int64     `json:"sub_account_id"` // 0 = 未绑定个人小号
	SubAccountName    string    `json:"sub_account_name,omitempty"`
	SubPoolRole       string    `json:"sub_pool_role,omitempty"`
	AllowPoolFallback bool      `json:"allow_pool_fallback"` // 未绑或个人号异常时，是否允许降级到公共小号池负载均衡
	AllowMainDirect   bool      `json:"allow_main_direct"`   // 开启护主号时，是否单独放行该用户直连 115 主号
	LastWorkerID      int64     `json:"last_worker_id"`      // 会话粘滞：最近使用的公共小号 ID
	IsAdmin           bool      `json:"is_admin"`
	LastActivityAt    string    `json:"last_activity_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type EmbyUserPage struct {
	Items    []EmbyUser `json:"items"`
	Total    int64      `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}

type ProxyConfig struct {
	ID             int64  `json:"id"`
	Enabled        bool   `json:"enabled"`
	ListenPort     int    `json:"listen_port"` // 302 反代动态监听端口（默认 8095，可网页热切换如 18096 / 9096）
	UpstreamURL    string `json:"upstream_url"`
	UpstreamType   string `json:"upstream_type"`
	APIKey         string `json:"api_key"`
	DefaultAcctID  int64  `json:"default_account_id"`
	MountPrefix    string `json:"mount_prefix"`
	LocalSTRMRoot  string `json:"local_strm_root"`
	CacheTTLSec    int    `json:"cache_ttl_sec"`
	FallbackDirect bool   `json:"fallback_direct"`
	PassClientUA   bool   `json:"pass_client_ua"`
	// SkyProxy 智能加速 & 双轨小号池配置
	SkyProxyEnabled     bool   `json:"skyproxy_enabled"`       // 启用四级加速 & 秒传调度引擎
	ForbidMainDirect    bool   `json:"forbid_main_direct"`     // 护主号开关：源盘主号仅做索引/兜底秒传，禁止直接出 302
	EnableP2PRapid      bool   `json:"enable_p2p_rapid"`       // 启用 L2 P2P 用户/公共池互助秒传
	EnableWorkerPool    bool   `json:"enable_worker_pool"`     // 启用公共小号池负载均衡
	AutoPoolUserVIP     bool   `json:"auto_pool_user_vip"`     // 自动将观众自绑的 115 VIP 账号纳入公共小号池负载均衡（非会员不入池）
	StickySessionSec    int    `json:"sticky_session_sec"`     // 公共小号池用户粘滞时长（秒）
	CooldownSec         int    `json:"cooldown_sec"`           // 429/风控自动熔断冷却时长（秒）
	EnableAntiPreload   bool   `json:"enable_anti_preload"`    // 启用防 Infuse 预下载与并发合并保护
	EnableSelfPortal    bool   `json:"enable_self_portal"`     // 启用观众自助扫码绑定页面 (/portal)
	CacheDirName        string `json:"cache_dir_name"`         // 115 小号内创建的缓存目录名
	LRUCleanIntervalMin int    `json:"lru_clean_interval_min"` // LRU 定时清缓存间隔（分钟）
	AutoCleanRecycle    bool   `json:"auto_clean_recycle"`     // LRU 清理后自动清空小号回收站
	RewritePlaybackInfo bool   `json:"rewrite_playback_info"`  // 拦截改写 PlaybackInfo 确保远程/Infuse 走网关携带 UserId
	PathMappingRules    string `json:"path_mapping_rules"`     // 路径映射规则（每行: 媒体路径前缀#网盘/本地前缀）
	ExternalBaseURL     string `json:"external_base_url"`      // 可选：公网反代地址（用于 PlaybackInfo URL 改写）
	// Runtime listener state (populated on GET /api/proxy/config)
	RuntimeRunning bool   `json:"runtime_running"`
	RuntimePort    int    `json:"runtime_port"`
	RuntimeError   string `json:"runtime_error,omitempty"`
	LanIP          string `json:"lan_ip,omitempty"`
}

type ProxyPlayLog struct {
	ID           int64     `json:"id"`
	ItemID       string    `json:"item_id"`
	FileName     string    `json:"file_name"`
	PickCode     string    `json:"pickcode"`
	ClientIP     string    `json:"client_ip"`
	UserAgent    string    `json:"user_agent"`
	EmbyUser     string    `json:"emby_user"`
	AccountLabel string    `json:"account_label"`
	Tier         string    `json:"tier"`
	LatencyMS    int64     `json:"latency_ms"`
	Status       string    `json:"status"`
	Detail       string    `json:"detail"`
	CreatedAt    time.Time `json:"created_at"`
}

// SHA1PoolItem represents a SkyFind-style local SHA1 fingerprint entry.
type SHA1PoolItem struct {
	ID                int64     `json:"id"`
	PickCode          string    `json:"pickcode"`
	FileID            string    `json:"file_id"`
	SourceAccountID   int64     `json:"source_account_id"`
	SourceAccountKind string    `json:"source_account_kind"` // "main" | "sub"
	FileName          string    `json:"file_name"`
	FileSize          int64     `json:"file_size"`
	SHA1              string    `json:"sha1"`
	PreID             string    `json:"preid"` // 前 128KB SHA1（可加速秒传）
	MediaPath         string    `json:"media_path"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// AccountCacheFile tracks files rapid-uploaded into each 115 sub/user account's cache folder.
type AccountCacheFile struct {
	ID           int64     `json:"id"`
	AccountKind  string    `json:"account_kind"` // "sub" | "main"
	AccountID    int64     `json:"account_id"`
	SHA1         string    `json:"sha1"`
	FileSize     int64     `json:"file_size"`
	FileName     string    `json:"file_name"`
	PickCode     string    `json:"pickcode"`
	FileID       string    `json:"file_id"`
	CacheCID     string    `json:"cache_cid"`
	LastPlayedAt time.Time `json:"last_played_at"`
	PlayCount    int64     `json:"play_count"`
	CreatedAt    time.Time `json:"created_at"`
}

// SkyProxyStats summarizes the live pool & acceleration state for the admin dashboard.
type SkyProxyStats struct {
	SHA1PoolCount    int64 `json:"sha1_pool_count"`
	WorkerTotal      int64 `json:"worker_total"`
	WorkerHealthy    int64 `json:"worker_healthy"`
	WorkerCooldown   int64 `json:"worker_cooldown"`
	UserBoundCount   int64 `json:"user_bound_count"`
	SourceExtraCount int64 `json:"source_extra_count"`
	CachedFilesTotal int64 `json:"cached_files_total"`
	CachedBytesTotal int64 `json:"cached_bytes_total"`
	L1Hits           int64 `json:"l1_hits"`
	L2P2PHits        int64 `json:"l2_p2p_hits"`
	L3SourceHits     int64 `json:"l3_source_hits"`
	BlockedPreloads  int64 `json:"blocked_preloads"`
	DirectCacheHits  int64 `json:"direct_cache_hits"`
}

// InviteActivity records a timestamped lifecycle event on an Emby invite code.
type InviteActivity struct {
	Action string `json:"action"`
	Time   string `json:"time"`
}

// EmbyInvite represents a one-time Emby registration invite code (hashed at rest; plaintext never saved).
type EmbyInvite struct {
	ID                int64            `json:"id"`
	CodeHash          string           `json:"-"`
	CodeTail          string           `json:"code_tail"`           // 尾码，如 MWNS-LUAR
	Status            string           `json:"status"`              // "unused" | "active" | "revoked" | "expired"
	Note              string           `json:"note"`                // 管理员备注
	LibraryScope      string           `json:"library_scope"`       // "all" | "selected"
	LibraryIDs        []string         `json:"library_ids"`         // 指定媒体库 ID 列表
	LibraryNames      []string         `json:"library_names"`       // 指定媒体库名称列表（展示用）
	AllowPoolFallback bool             `json:"allow_pool_fallback"` // 未绑个人 115 时是否允许走公共小号池
	AllowMainDirect   bool             `json:"allow_main_direct"`   // 开启护主号时是否允许直连 115 主号（适合亲友）
	ValidDays         int              `json:"valid_days"`          // 0 表示永久
	ExpiresAt         *time.Time       `json:"expires_at,omitempty"`
	EmbyUserID        string           `json:"emby_user_id"`
	Username          string           `json:"username"`
	RegisteredAt      *time.Time       `json:"registered_at,omitempty"`
	Activities        []InviteActivity `json:"activities"`
	// Enriched runtime fields
	BoundDriveText string    `json:"bound_drive_text,omitempty"`
	BoundSubID     int64     `json:"bound_sub_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// EmbyMediaFolder represents a library returned by Emby /Library/MediaFolders.
type EmbyMediaFolder struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	CollectionType string `json:"collection_type"`
}

type OrganizeConfig struct {
	ID        int64 `json:"id"`
	AccountID int64 `json:"account_id"`
	// Tab 1: 基础配置
	SourceCID         string `json:"source_cid"`
	SourcePath        string `json:"source_path"`
	ExistCID          string `json:"exist_cid"`
	ExistPath         string `json:"exist_path"`
	RedundantCID      string `json:"redundant_cid"`
	RedundantPath     string `json:"redundant_path"`
	SkipMetadataFiles   bool   `json:"skip_metadata_files"`
	AutoScanIntervalMin int    `json:"auto_scan_interval_min"` // 定时自动扫描待整理目录间隔（分钟，0=关闭，默认5）
	CleanEmptyDirs      bool   `json:"clean_empty_dirs"`       // 整理完成后自动清理待整理目录中的空文件夹
	TMDBAPIKey          string `json:"tmdb_api_key"`
	Language          string `json:"language"`
	// Tab 2: 识别规则
	MinVideoMB         int        `json:"min_video_mb"`
	Blacklist          string     `json:"blacklist"`
	CustomWords        string     `json:"custom_words"`
	PublicWords        string     `json:"public_words"`
	PublicWordsURL     string     `json:"public_words_url"`
	PublicWordsCount   int        `json:"public_words_count"`
	PublicWordsUpdated *time.Time `json:"public_words_updated,omitempty"`
	CustomRegex        string     `json:"custom_regex"`
	ExtraTeams         string     `json:"extra_teams"`
	// Tab 3: GPT识别
	GPTMode       string `json:"gpt_mode"` // "disabled" | "assist" | "force"
	OpenAIBaseURL string `json:"openai_base_url"`
	OpenAIModel   string `json:"openai_model"`
	OpenAIAPIKey  string `json:"openai_api_key"`
	// Tab 4: 重命名规则
	MovieDirRule    string `json:"movie_dir_rule"`
	MovieFileRule   string `json:"movie_file_rule"`
	TVDirRule       string `json:"tv_dir_rule"`
	SeasonDirRule   string `json:"season_dir_rule"`
	EpisodeFileRule string `json:"episode_file_rule"`
	// Tab 5 & 6: YAML 策略
	CategoryYAML string `json:"category_yaml"`
	WashYAML     string `json:"wash_yaml"`
	// Status
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	LastRunStatus  string     `json:"last_run_status"`
	LastRunSummary string     `json:"last_run_summary"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type OrganizeCache struct {
	ID               int64     `json:"id"`
	CacheKey         string    `json:"cache_key"`
	MediaType        string    `json:"media_type"` // "movie" | "tv"
	TMDBID           int       `json:"tmdb_id"`
	Title            string    `json:"title"`
	EnTitle          string    `json:"en_title"`
	Year             string    `json:"year"`
	GenreIDs         string    `json:"genre_ids"`
	OriginCountry    string    `json:"origin_country"`
	OriginalLanguage string    `json:"original_language"`
	Source           string    `json:"source"` // "tmdb" | "gpt" | "custom" | "local"
	Enabled          bool      `json:"enabled"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type OrganizeCacheQuery struct {
	MediaType string `json:"media_type"` // "" | "movie" | "tv"
	Status    string `json:"status"`     // "" | "enabled" | "disabled"
	Keyword   string `json:"keyword"`
	TMDBID    string `json:"tmdb_id"`
	Page      int    `json:"page"`
	PageSize  int    `json:"page_size"`
}

type OrganizeCachePage struct {
	Items    []OrganizeCache `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}

type OrganizeRule struct {
	ID             int64     `json:"id"`
	AccountID      int64     `json:"account_id"`
	Name           string    `json:"name"`
	SourceCID      string    `json:"source_cid"`
	TargetMovieCID string    `json:"target_movie_cid"`
	TargetTVCID    string    `json:"target_tv_cid"`
	MovieTemplate  string    `json:"movie_template"`
	TVTemplate     string    `json:"tv_template"`
	TMDBAPIKey     string    `json:"tmdb_api_key"`
	Language       string    `json:"language"`
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"created_at"`
}

type OrganizeRecord struct {
	ID         int64     `json:"id"`
	RuleID     int64     `json:"rule_id"`
	FileID     string    `json:"file_id"`
	SourceName string    `json:"source_name"`
	TargetPath string    `json:"target_path"`
	MediaType  string    `json:"media_type"`
	TMDBID     int       `json:"tmdb_id"`
	Title      string    `json:"title"`
	Year       string    `json:"year"`
	Status     string    `json:"status"`
	ErrorMsg   string    `json:"error_msg"`
	CreatedAt  time.Time `json:"created_at"`
}

type WatcherConfig struct {
	ID          int64  `json:"id"`
	Enabled     bool   `json:"enabled"`
	WatchDir    string `json:"watch_dir"`
	AccountID   int64  `json:"account_id"`
	TaskID      int64  `json:"task_id"`
	IncludeExts string `json:"include_exts"`
	DebounceSec int    `json:"debounce_sec"`
}

type BotConfig struct {
	ID               int64  `json:"id"`
	TGEnabled        bool   `json:"tg_enabled"`
	TGBotToken       string `json:"tg_bot_token"`
	TGAllowedUsers   string `json:"tg_allowed_users"`
	TGProxyURL       string `json:"tg_proxy_url"`
	WeComEnabled     bool   `json:"wecom_enabled"`
	WeComCorpID      string `json:"wecom_corp_id"`
	WeComAgentID     string `json:"wecom_agent_id"`
	WeComSecret      string `json:"wecom_secret"`
	WeComAPIProxy    string `json:"wecom_api_proxy"`
	WeComToken       string `json:"wecom_token"`
	WeComEncodingAES string `json:"wecom_encoding_aes"`
	SearchAPIURL     string `json:"search_api_url"`
	DefaultSaveCID   string `json:"default_save_cid"`
	DefaultAccountID int64  `json:"default_account_id"`
}

type PluginConfig struct {
	Key            string         `json:"key"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	Enabled        bool           `json:"enabled"`
	CronExpr       string         `json:"cron_expr"`
	Settings       map[string]any `json:"settings"`
	LastRunAt      *time.Time     `json:"last_run_at,omitempty"`
	LastRunStatus  string         `json:"last_run_status"`
	LastRunSummary string         `json:"last_run_summary"`
	SortOrder      int            `json:"sort_order"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

type DashboardStats struct {
	AccountCount  int64 `json:"account_count"`
	TaskCount     int64 `json:"task_count"`
	IndexedFiles  int64 `json:"indexed_files"`
	STRMFiles     int64 `json:"strm_files"`
	Play302Count  int64 `json:"play_302_count"`
	OrganizedCnt  int64 `json:"organized_count"`
	ProxyEnabled  bool  `json:"proxy_enabled"`
	WatcherActive bool  `json:"watcher_active"`
}
