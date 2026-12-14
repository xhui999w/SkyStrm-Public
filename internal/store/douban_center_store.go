package store

import (
	"context"
	"encoding/json"
	"time"
)

const doubanCenterSchema = `
CREATE TABLE IF NOT EXISTS douban_center_state (
	id INTEGER PRIMARY KEY CHECK(id=1),
	state TEXT NOT NULL DEFAULT '{}',
	updated_at INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO douban_center_state(id, state, updated_at) VALUES(1, '{}', 0);
`

type DoubanChartConfig struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Subtitle string `json:"subtitle"`
	Source   string `json:"source"` // "coming_html" | "subjects_json" | "chart_html"
	Kind     string `json:"kind"`   // "movie" | "tv"
	Tag      string `json:"tag,omitempty"`
	Limit    int    `json:"limit"`
	Enabled  bool   `json:"enabled"`
}

type DoubanCenterSettings struct {
	AutoRefresh          bool                `json:"auto_refresh"`
	RefreshIntervalHours int                 `json:"refresh_interval_hours"`
	WishSyncEnabled      bool                `json:"wish_sync_enabled"`
	ManualCookie         string              `json:"manual_cookie,omitempty"`
	HasCookie            bool                `json:"has_cookie,omitempty"`
	ObservePeriodHours   int                 `json:"observe_period_hours"`
	AutoSubscribe        bool                `json:"auto_subscribe"`
	MinRating            float64             `json:"min_rating"`
	MinYear              int                 `json:"min_year"`
	Regions              []string            `json:"regions"`
	Blacklist            []string            `json:"blacklist"`
	Lists                []DoubanChartConfig `json:"lists"`
}

type DoubanChartItem struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"` // "movie" | "tv"
	Rank      int     `json:"rank"`
	Rate      float64 `json:"rate"`
	Want      int     `json:"want,omitempty"`
	Year      int     `json:"year,omitempty"`
	Region    string  `json:"region,omitempty"`
	Poster    string  `json:"poster"`
	URL       string  `json:"url"`
	ChartKey  string  `json:"chart_key"`
	ChartName string  `json:"chart_name"`
	Status    string  `json:"status,omitempty"` // computed on read: observing|tombstone|needs_review|subscribed|blacklisted
}

type DoubanChartSnapshot struct {
	Key      string            `json:"key"`
	Name     string            `json:"name"`
	Subtitle string            `json:"subtitle"`
	Source   string            `json:"source"`
	Kind     string            `json:"kind"`
	Items    []DoubanChartItem `json:"items"`
	Error    string            `json:"error,omitempty"`
}

type DoubanSnapshot struct {
	UpdatedAt string                `json:"updated_at"`
	Lists     []DoubanChartSnapshot `json:"lists"`
}

type DoubanObserveItem struct {
	Key       string  `json:"key"`
	DoubanID  string  `json:"douban_id"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"`
	Rate      float64 `json:"rate"`
	Want      int     `json:"want,omitempty"`
	Year      int     `json:"year,omitempty"`
	Poster    string  `json:"poster"`
	URL       string  `json:"url"`
	Source    string  `json:"source"`
	AddedAt   string  `json:"added_at"`
	DueAt     string  `json:"due_at"`
	Attempt   int     `json:"attempt"`
	LastError string  `json:"last_error,omitempty"`
	Status    string  `json:"status"` // "pending" | "needs_review"
}

type DoubanWishItem struct {
	DoubanID   string  `json:"douban_id"`
	Title      string  `json:"title"`
	Kind       string  `json:"kind"`
	Rate       float64 `json:"rate"`
	Year       int     `json:"year,omitempty"`
	Poster     string  `json:"poster"`
	URL        string  `json:"url"`
	MarkedAt   string  `json:"marked_at,omitempty"`
	Subscribed bool    `json:"subscribed,omitempty"`
}

type DoubanHistoryItem struct {
	Time     string `json:"time"`
	DoubanID string `json:"douban_id"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	TMDBID   int    `json:"tmdb_id,omitempty"`
	Source   string `json:"source"`
	SubID    int64  `json:"sub_id,omitempty"`
	Month    string `json:"month"`
}

type DoubanLogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"` // "info" | "warn" | "error"
	Message string `json:"message"`
}

type DoubanTombstone struct {
	Key       string `json:"key"`
	DoubanID  string `json:"douban_id,omitempty"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	RemovedAt string `json:"removed_at"`
	Reason    string `json:"reason,omitempty"`
}

type DoubanCenterStats struct {
	TotalSubscribed int    `json:"total_subscribed"`
	MonthSubscribed int    `json:"month_subscribed"`
	MonthKey        string `json:"month_key"`
	BlacklistHits   int    `json:"blacklist_hits"`
}

type DoubanCenterState struct {
	Settings       DoubanCenterSettings       `json:"settings"`
	Snapshot       DoubanSnapshot             `json:"snapshot"`
	Queue          []DoubanObserveItem        `json:"queue"`
	Wish           []DoubanWishItem           `json:"wish"`
	WishLastSync   string                     `json:"wish_last_sync,omitempty"`
	WishLastStatus string                     `json:"wish_last_status,omitempty"`
	History        []DoubanHistoryItem        `json:"history"`
	Logs           []DoubanLogEntry           `json:"logs"`
	Stats          DoubanCenterStats          `json:"stats"`
	NoResub        map[string]DoubanTombstone `json:"no_resub"`
}

func DefaultDoubanChartConfigs() []DoubanChartConfig {
	return []DoubanChartConfig{
		{
			Key:      "upcoming",
			Name:     "即将上映",
			Subtitle: "即将上映 HTML · 电影",
			Source:   "coming_html",
			Kind:     "movie",
			Limit:    20,
			Enabled:  true,
		},
		{
			Key:      "hot_movie",
			Name:     "热门电影",
			Subtitle: "JSON 榜单 · 电影 · 热门",
			Source:   "subjects_json",
			Kind:     "movie",
			Tag:      "热门",
			Limit:    30,
			Enabled:  true,
		},
		{
			Key:      "cn_tv",
			Name:     "国产剧口碑",
			Subtitle: "JSON 榜单 · 剧集 · 国产剧",
			Source:   "subjects_json",
			Kind:     "tv",
			Tag:      "国产剧",
			Limit:    30,
			Enabled:  true,
		},
		{
			Key:      "us_movie",
			Name:     "欧美口碑",
			Subtitle: "JSON 榜单 · 电影 · 欧美",
			Source:   "subjects_json",
			Kind:     "movie",
			Tag:      "欧美",
			Limit:    30,
			Enabled:  true,
		},
		{
			Key:      "weekly_chart",
			Name:     "一周口碑榜",
			Subtitle: "一周口碑榜 HTML · 电影",
			Source:   "chart_html",
			Kind:     "movie",
			Limit:    10,
			Enabled:  true,
		},
	}
}

func DefaultDoubanCenterState() DoubanCenterState {
	return DoubanCenterState{
		Settings: DoubanCenterSettings{
			AutoRefresh:          true,
			RefreshIntervalHours: 6,
			WishSyncEnabled:      true,
			ObservePeriodHours:   24,
			AutoSubscribe:        false,
			MinRating:            0,
			MinYear:              0,
			Regions:              []string{},
			Blacklist:            []string{},
			Lists:                DefaultDoubanChartConfigs(),
		},
		Snapshot: DoubanSnapshot{Lists: []DoubanChartSnapshot{}},
		Queue:    []DoubanObserveItem{},
		Wish:     []DoubanWishItem{},
		History:  []DoubanHistoryItem{},
		Logs:     []DoubanLogEntry{},
		Stats: DoubanCenterStats{
			MonthKey: time.Now().Format("2006-01"),
		},
		NoResub: map[string]DoubanTombstone{},
	}
}

func normalizeDoubanCenterState(st *DoubanCenterState) {
	if st == nil {
		return
	}
	if len(st.Settings.Lists) == 0 {
		st.Settings.Lists = DefaultDoubanChartConfigs()
	}
	if st.Settings.RefreshIntervalHours <= 0 {
		st.Settings.RefreshIntervalHours = 6
	}
	if st.Settings.ObservePeriodHours < 0 {
		st.Settings.ObservePeriodHours = 24
	}
	if st.Settings.Regions == nil {
		st.Settings.Regions = []string{}
	}
	if st.Settings.Blacklist == nil {
		st.Settings.Blacklist = []string{}
	}
	if st.Snapshot.Lists == nil {
		st.Snapshot.Lists = []DoubanChartSnapshot{}
	}
	if st.Queue == nil {
		st.Queue = []DoubanObserveItem{}
	}
	if st.Wish == nil {
		st.Wish = []DoubanWishItem{}
	}
	if st.History == nil {
		st.History = []DoubanHistoryItem{}
	}
	if st.Logs == nil {
		st.Logs = []DoubanLogEntry{}
	}
	if st.NoResub == nil {
		st.NoResub = map[string]DoubanTombstone{}
	}
	curMonth := time.Now().Format("2006-01")
	if st.Stats.MonthKey != curMonth {
		st.Stats.MonthKey = curMonth
		cnt := 0
		for _, h := range st.History {
			if h.Month == curMonth {
				cnt++
			}
		}
		st.Stats.MonthSubscribed = cnt
	}
}

func (s *Store) GetDoubanCenterState(ctx context.Context) (DoubanCenterState, error) {
	st := DefaultDoubanCenterState()
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT state FROM douban_center_state WHERE id=1`).Scan(&raw)
	if err != nil {
		return st, err
	}
	if raw != "" && raw != "{}" {
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			return DefaultDoubanCenterState(), nil
		}
	}
	normalizeDoubanCenterState(&st)
	return st, nil
}

func (s *Store) SaveDoubanCenterState(ctx context.Context, st DoubanCenterState) error {
	normalizeDoubanCenterState(&st)
	st.Settings.HasCookie = st.Settings.ManualCookie != ""
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO douban_center_state(id, state, updated_at) VALUES(1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET state=excluded.state, updated_at=excluded.updated_at`,
		string(raw), time.Now().Unix())
	return err
}
