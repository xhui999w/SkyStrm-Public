package store

import (
	"context"
	"encoding/json"
	"time"
)

const SkyMediaSchema = `
CREATE TABLE IF NOT EXISTS sy_settings (
	id INTEGER PRIMARY KEY CHECK(id=1),
	config TEXT NOT NULL DEFAULT '{}'
);
INSERT OR IGNORE INTO sy_settings(id) VALUES(1);
CREATE TABLE IF NOT EXISTS sy_subscription_details (
	subscription_id INTEGER PRIMARY KEY REFERENCES sy_subscriptions(id) ON DELETE CASCADE,
	config TEXT NOT NULL DEFAULT '{}',
	updated_at INTEGER NOT NULL DEFAULT 0,
	checked_at INTEGER NOT NULL DEFAULT 0,
	match_count INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_sy_organize_media ON organize_records(media_type,tmdb_id,status);
CREATE INDEX IF NOT EXISTS idx_sy_organize_title ON organize_records(media_type,title,status);
CREATE TABLE IF NOT EXISTS sy_transfers (
	share_code TEXT NOT NULL,
	file_id TEXT NOT NULL,
	account_id INTEGER NOT NULL,
	target_cid TEXT NOT NULL,
	state TEXT NOT NULL,
	PRIMARY KEY(share_code,file_id,account_id,target_cid)
);
CREATE TABLE IF NOT EXISTS sy_season_schedules (
	subscription_id INTEGER PRIMARY KEY REFERENCES sy_subscriptions(id) ON DELETE CASCADE,
	tmdb_id INTEGER NOT NULL,
	season INTEGER NOT NULL,
	refreshed_at INTEGER NOT NULL,
	episodes TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sy_ingest_transfers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	subscription_id INTEGER NOT NULL,
	share_code TEXT NOT NULL,
	file_id TEXT NOT NULL,
	account_id INTEGER NOT NULL,
	target_cid TEXT NOT NULL,
	name TEXT NOT NULL,
	size INTEGER NOT NULL,
	sha1 TEXT NOT NULL,
	receive_code TEXT NOT NULL,
	season INTEGER NOT NULL,
	episode INTEGER NOT NULL,
	received_id TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL,
	UNIQUE(subscription_id,share_code,file_id,account_id,target_cid)
);
CREATE INDEX IF NOT EXISTS idx_sy_ingest_subscription ON sy_ingest_transfers(subscription_id,id);
CREATE TABLE IF NOT EXISTS sy_ingest_search_errors (
	subscription_id INTEGER PRIMARY KEY,
	message TEXT NOT NULL
);
`

type SYChannel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Active   bool   `json:"active"`
}

type SYPriorityTier struct {
	Name    string   `json:"name,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
	Tokens  []string `json:"tokens,omitempty"`
}

type SYDimensionRank struct {
	Key      string   `json:"key"`
	Name     string   `json:"name,omitempty"`
	Enabled  *bool    `json:"enabled,omitempty"`
	Order    []string `json:"order,omitempty"`    // ordered groups; "|" joins equal-rank ("=") tokens
	Excluded []string `json:"excluded,omitempty"` // tokens excluded in this dimension
}

type SYRule struct {
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Enabled         *bool             `json:"enabled,omitempty"`
	RuleMode        string            `json:"rule_mode,omitempty"` // "" / "matrix" | "tiers"
	Include         string            `json:"include"`
	Exclude         string            `json:"exclude"`
	MinResolution   string            `json:"min_resolution,omitempty"`
	StrictTierMatch bool              `json:"strict_tier_match,omitempty"`
	Resolutions     []string          `json:"resolutions,omitempty"`
	Qualities       []string          `json:"qualities,omitempty"`
	RequireQuality  bool              `json:"require_quality,omitempty"`
	OnlyFree        bool              `json:"only_free,omitempty"`
	MinSeeders      int               `json:"min_seeders,omitempty"`
	MinSizeGB       float64           `json:"min_size_gb,omitempty"`
	MaxSizeGB       float64           `json:"max_size_gb,omitempty"`
	PTSiteIDs       []int64           `json:"pt_site_ids,omitempty"`
	CloudSources    []string          `json:"cloud_sources,omitempty"`
	SourcePriority  string            `json:"source_priority,omitempty"`
	SortOrder       []string          `json:"sort_order,omitempty"`
	PriorityTiers   []string          `json:"priority_tiers,omitempty"`
	TierItems       []SYPriorityTier  `json:"tier_items,omitempty"`
	DimensionRanks  []SYDimensionRank `json:"dimension_ranks,omitempty"`
}

type SYSettings struct {
	SearchURL           string         `json:"search_url"`
	SearchToken         string         `json:"search_token,omitempty"`
	OfflineTargetCID    string         `json:"offline_target_cid,omitempty"`
	OfflineTargetPath   string         `json:"offline_target_path,omitempty"`
	Cron                string         `json:"cron"`
	SearchOnAdd         bool           `json:"search_on_add"`
	DefaultRule         string         `json:"default_rule,omitempty"`
	MovieDefaultRule    string         `json:"movie_default_rule,omitempty"`
	TVDefaultRule       string         `json:"tv_default_rule,omitempty"`
	SkipInLibrary       *bool          `json:"skip_in_library,omitempty"`
	SubCloudSources     []string       `json:"sub_cloud_sources,omitempty"`
	SubCloudPriority    []string       `json:"sub_cloud_priority,omitempty"`
	SubPTSiteIDs        []int64        `json:"sub_pt_site_ids,omitempty"`
	SubPTOnlyFree       bool           `json:"sub_pt_only_free,omitempty"`
	SubPTMinFreeHours   int            `json:"sub_pt_min_free_hours,omitempty"`
	SubPTNonFreeSiteIDs []int64        `json:"sub_pt_non_free_site_ids,omitempty"`
	SubAutoPushQB       bool           `json:"sub_auto_push_qb,omitempty"`
	SubSourcePriority   string         `json:"sub_source_priority,omitempty"`
	SubSortOrder        []string       `json:"sub_sort_order,omitempty"`
	Limits              map[string]int `json:"limits"`
	Channels            []SYChannel    `json:"channels"`
	Rules               []SYRule       `json:"rules"`
}

type SYSubscriptionDetails struct {
	AutoSave   bool     `json:"auto_save"`
	TMDBID     int      `json:"tmdb_id"`
	Season     int      `json:"season,omitempty"`
	Poster     string   `json:"poster"`
	Provider   string   `json:"provider"`
	ChannelIDs []string `json:"channel_ids"`
	PTSiteIDs  []int64  `json:"pt_site_ids,omitempty"`
	SourceURL  string   `json:"source_url"`
	TargetCID  string   `json:"target_cid"`
	Rule       string   `json:"rule"`
	Include    string   `json:"include"`
	Exclude    string   `json:"exclude"`
	PublishURL string   `json:"publish_url,omitempty"`
}

type SYManagedSubscription struct {
	SYSubscription
	Details           SYSubscriptionDetails `json:"details"`
	UpdatedAt         int64                 `json:"updated_at"`
	CheckedAt         int64                 `json:"checked_at"`
	Matches           int                   `json:"matches"`
	ScheduleUpdatedAt int64                 `json:"schedule_updated_at,omitempty"`
	Airings           []SYEpisodeAiring     `json:"-"`
}

type SYEpisodeAiring struct {
	Episode int    `json:"episode"`
	Day     string `json:"day"`
}

func (s *Store) GetSYSettings(ctx context.Context) (SYSettings, error) {
	settings := SYSettings{
		Limits:   map[string]int{},
		Channels: []SYChannel{},
		Rules:    []SYRule{},
	}
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT config FROM sy_settings WHERE id=1`).Scan(&raw)
	if err != nil {
		return settings, err
	}
	err = json.Unmarshal([]byte(raw), &settings)
	settings.SearchToken = s.decryptSecret(settings.SearchToken)
	return settings, err
}

func (s *Store) SaveSYSettings(ctx context.Context, settings SYSettings) error {
	settings.SearchToken = s.encryptSecret(settings.SearchToken)
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE sy_settings SET config=? WHERE id=1`, string(raw))
	return err
}

func (s *Store) ListSYManagedSubscriptions(ctx context.Context) ([]SYManagedSubscription, error) {
	return s.ListSYManagedSubscriptionsInRange(ctx, "", "")
}

func (s *Store) ListSYManagedSubscriptionsInRange(ctx context.Context, from, until string) ([]SYManagedSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT b.id,b.title,b.kind,b.scheduled_day,b.episode,COALESCE(d.config,'{}'),
       COALESCE(d.updated_at,0),COALESCE(d.checked_at,0),COALESCE(d.match_count,0),
       COALESCE(c.refreshed_at,0),COALESCE(c.episodes,'[]')
FROM sy_subscriptions b LEFT JOIN sy_subscription_details d ON d.subscription_id=b.id
LEFT JOIN sy_season_schedules c ON c.subscription_id=b.id
  AND c.tmdb_id=json_extract(d.config,'$.tmdb_id') AND c.season=json_extract(d.config,'$.season')
WHERE (? = '' OR (b.scheduled_day >= ? AND b.scheduled_day < ?) OR COALESCE(c.episodes,'[]') <> '[]')
ORDER BY COALESCE(d.updated_at,0) DESC,b.id DESC`, from, from, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SYManagedSubscription, 0)
	for rows.Next() {
		var item SYManagedSubscription
		var raw, episodes string
		if err := rows.Scan(&item.ID, &item.Title, &item.Kind, &item.Day, &item.Episode, &raw, &item.UpdatedAt, &item.CheckedAt, &item.Matches, &item.ScheduleUpdatedAt, &episodes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Details); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(episodes), &item.Airings); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) SetSYSeasonSchedule(ctx context.Context, item SYManagedSubscription, refreshedAt int64, airings []SYEpisodeAiring) (bool, error) {
	raw, err := json.Marshal(airings)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO sy_season_schedules(subscription_id,tmdb_id,season,refreshed_at,episodes)
SELECT b.id,?,?,?,? FROM sy_subscriptions b JOIN sy_subscription_details d ON d.subscription_id=b.id
WHERE b.id=? AND b.kind='tv' AND json_extract(d.config,'$.tmdb_id')=? AND json_extract(d.config,'$.season')=?
ON CONFLICT(subscription_id) DO UPDATE SET tmdb_id=excluded.tmdb_id,season=excluded.season,
  refreshed_at=excluded.refreshed_at,episodes=excluded.episodes
WHERE excluded.refreshed_at >= sy_season_schedules.refreshed_at`, item.Details.TMDBID, item.Details.Season, refreshedAt, string(raw), item.ID, item.Details.TMDBID, item.Details.Season)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count > 0, err
}

func (s *Store) UpdateSYSubscriptionCheck(ctx context.Context, id int64, matches int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sy_subscription_details SET checked_at=?,match_count=? WHERE subscription_id=?`, time.Now().Unix(), matches, id)
	return err
}

func (s *Store) SetSYPublishURL(ctx context.Context, item SYManagedSubscription, publishURL string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
INSERT INTO sy_subscription_details(subscription_id,config)
SELECT b.id,json_object('publish_url',?) FROM sy_subscriptions b
LEFT JOIN sy_subscription_details d ON d.subscription_id=b.id
WHERE b.id=? AND b.title=? AND b.kind=? AND b.episode=? AND COALESCE(json_extract(d.config,'$.tmdb_id'),0)=?
AND COALESCE(json_extract(d.config,'$.season'),0)=?
ON CONFLICT(subscription_id) DO UPDATE SET config=json_set(config,'$.publish_url',?)`,
		publishURL, item.ID, item.Title, item.Kind, item.Episode, item.Details.TMDBID, item.Details.Season, publishURL)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count > 0, err
}

func (s *Store) SkyMediaFiles(ctx context.Context, taskID int64, kind string, tmdbID int, title string) ([]SYIndexedMedia, error) {
	query := `SELECT DISTINCT f.name,f.local_strm FROM organize_records o
JOIN file_index f ON f.file_id=o.file_id AND f.task_id=?
WHERE o.status='done' AND o.media_type=? AND f.file_category='video' AND f.local_strm<>'' AND `
	var rowMatcher any
	if tmdbID > 0 {
		query += `o.tmdb_id=?`
		rowMatcher = tmdbID
	} else {
		query += `o.title=? COLLATE NOCASE`
		rowMatcher = title
	}
	rows, err := s.db.QueryContext(ctx, query, taskID, kind, rowMatcher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var matches []SYIndexedMedia
	for rows.Next() {
		var item SYIndexedMedia
		if err := rows.Scan(&item.Name, &item.LocalSTRM); err != nil {
			return nil, err
		}
		matches = append(matches, item)
	}
	return matches, rows.Err()
}
