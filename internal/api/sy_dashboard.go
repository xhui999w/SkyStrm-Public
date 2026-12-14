package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"skystrm/internal/organizer"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

const syDayFormat = "2006-01-02"

type syTaskCount struct {
	Running    int `json:"running"`
	Configured int `json:"configured"`
}

type syTask struct {
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	At        int64  `json:"at"`
	Created   int    `json:"created"`
	Updated   int    `json:"updated"`
	HasCounts bool   `json:"has_counts"`
}

type syTrendDay struct {
	Day      string `json:"day"`
	Runs     int    `json:"runs"`
	Created  int    `json:"created"`
	Updated  int    `json:"updated"`
	Archived int    `json:"archived"`
}

type syLibrary struct {
	Movies   int `json:"movies"`
	Series   int `json:"series"`
	Episodes int `json:"episodes"`
	Unknown  int `json:"unknown"`
}

type SkyMedia struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	At     int64  `json:"at"`
	TMDBID int    `json:"tmdb_id,omitempty"`
	Poster string `json:"poster,omitempty"`
	title  string
}

var syEpisode = regexp.MustCompile(`(?i)S([0-9]{1,3})[ ._-]*E([0-9]{1,4})`)

func (s *Server) handleSYDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	inc, err := s.store.GetIncrementalSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	share, err := s.store.GetShareSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	org, err := s.store.GetOrganizeConfig()
	if err != nil {
		writeErr(w, err)
		return
	}

	location := time.Local
	if zone := r.URL.Query().Get("tz"); zone != "" && len(zone) <= 80 {
		if parsed, err := time.LoadLocation(zone); err == nil {
			location = parsed
		}
	}
	now := time.Now().In(location)
	first := time.Date(now.Year(), now.Month(), now.Day()-29, 0, 0, 0, 0, location)
	runs, err := s.store.ListSYSyncRuns(ctx, first)
	if err != nil {
		writeErr(w, err)
		return
	}
	archived, err := s.store.ListSYArchivedTimes(ctx, first)
	if err != nil {
		writeErr(w, err)
		return
	}

	trend := make([]syTrendDay, 30)
	dayIndex := make(map[string]int, len(trend))
	for i := range trend {
		trend[i].Day = first.AddDate(0, 0, i).Format(syDayFormat)
		dayIndex[trend[i].Day] = i
	}
	recent := make([]syTask, 0, 8)
	seen := make(map[string]bool)
	for _, run := range runs {
		if len(recent) < 8 {
			recent = append(recent, syTask{
				Kind: run.Kind, Status: run.Status, At: run.FinishedAt, Created: run.Created,
				Updated: run.Updated, HasCounts: run.Status == "success",
			})
			seen[run.Kind] = true
		}
		if i, ok := dayIndex[time.Unix(run.FinishedAt, 0).In(location).Format(syDayFormat)]; ok && run.Status == "success" {
			trend[i].Runs++
			trend[i].Created += run.Created
			trend[i].Updated += run.Updated
		}
	}
	for _, at := range archived {
		if i, ok := dayIndex[at.In(location).Format(syDayFormat)]; ok {
			trend[i].Archived++
		}
	}

	fullConfigured := full.RemoteCID != "" && full.LocalDir != ""
	var links, archives syTaskCount
	for _, task := range []struct {
		kind       string
		configured bool
		lastStatus string
		lastAt     *time.Time
	}{
		{"full", fullConfigured, full.LastSyncStatus, full.LastSyncAt},
		{"incremental", fullConfigured, inc.LastSyncStatus, inc.LastSyncAt},
		{"share", share.ShareCode != "" && share.LocalDir != "", share.LastSyncStatus, share.LastSyncAt},
	} {
		if task.configured {
			links.Configured++
		}
		if s.syncEng.IsRunning(task.kind) {
			links.Running++
			recent = append(recent, syTask{Kind: task.kind, Status: "running"})
		}
		if !seen[task.kind] && task.lastAt != nil && (task.lastStatus == "success" || task.lastStatus == "failed") {
			recent = append(recent, syTask{Kind: task.kind, Status: task.lastStatus, At: task.lastAt.Unix()})
		}
	}
	if org.SourceCID != "" {
		archives.Configured = 1
	}
	if s.orgSvc.IsRunning() {
		archives.Running = 1
	}
	sort.SliceStable(recent, func(i, j int) bool {
		if recent[i].At == 0 || recent[j].At == 0 {
			return recent[i].At == 0 && recent[j].At != 0
		}
		return recent[i].At > recent[j].At
	})
	if len(recent) > 8 {
		recent = recent[:8]
	}

	var library syLibrary
	added := make([]SkyMedia, 0, 6)
	if fullConfigured {
		indexed, err := s.store.ListSYIndexedMedia(ctx, syncengine.FullSyncTaskID)
		if err != nil {
			writeErr(w, err)
			return
		}
		library, added = summarizeSYLibrary(indexed, full.LocalDir, org.CategoryYAML)
	}
	if len(added) > 0 {
		core, err := s.store.GetCoreConfig()
		if err != nil {
			writeErr(w, err)
			return
		}
		subscriptions, err := s.store.ListSYManagedSubscriptions(ctx)
		if err != nil {
			writeErr(w, err)
			return
		}
		for index, media := range added {
			for _, sub := range subscriptions {
				if sub.Kind != media.Kind ||
					(media.TMDBID > 0 && sub.Details.TMDBID != media.TMDBID) ||
					(media.TMDBID == 0 && !strings.EqualFold(sub.Title, media.title)) {
					continue
				}
				if poster := syPosterURL(core.TMDBImageDomain, sub.Details.Poster); poster != "" {
					added[index].Poster = poster
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"links": links, "archives": archives, "tasks": recent, "trend": trend,
		"library": library, "recent_media": added, "library_configured": fullConfigured,
	})
}

func summarizeSYLibrary(indexed []store.SYIndexedMedia, root, categoryYAML string) (syLibrary, []SkyMedia) {
	categoryKinds := make(map[string]string)
	if policy, err := organizer.ParseCategoryPolicy(categoryYAML); err == nil {
		for _, category := range policy.Movie {
			categoryKinds[category.Name] = "movie"
		}
		for _, category := range policy.TV {
			if categoryKinds[category.Name] == "movie" {
				categoryKinds[category.Name] = ""
			} else {
				categoryKinds[category.Name] = "tv"
			}
		}
	}

	var stats syLibrary
	recent := make([]SkyMedia, 0, 6)
	paths, movies, series, episodes := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, item := range indexed {
		localPath := filepath.Clean(item.LocalSTRM)
		rel, err := filepath.Rel(root, localPath)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || paths[localPath] {
			continue
		}
		paths[localPath] = true
		parts := strings.Split(strings.Trim(item.Path, "/"), "/")
		title := item.Title
		if title == "" {
			title = strings.TrimSuffix(item.Name, path.Ext(item.Name))
		}
		mediaTitle := title
		episode := syEpisode.FindStringSubmatch(strings.TrimSuffix(item.Name, path.Ext(item.Name)))
		kind := item.Kind
		if kind != "movie" && kind != "tv" {
			kind = categoryKinds[parts[0]]
			if kind == "" && episode != nil {
				kind = "tv"
			}
			if kind == "" && len(parts) > 1 && strings.Contains(parts[0], "电影") {
				kind = "movie"
			}
		}

		key := strings.ToLower(title + "|" + item.Year)
		if item.Title == "" && len(parts) >= 3 {
			key = strings.Join(parts[:2], "/")
		}
		if item.Title == "" && len(parts) < 3 && episode != nil {
			n := syEpisode.FindStringIndex(title)[0]
			key = strings.ToLower(strings.TrimRight(title[:n], " ._-"))
			if key == "" {
				key = path.Dir(item.Path)
			}
		}
		if item.TMDBID > 0 {
			key = strconv.Itoa(item.TMDBID)
		}
		switch kind {
		case "movie":
			movies[key] = true
		case "tv":
			series[key] = true
			episodeKey := item.Path
			if episode != nil {
				season, _ := strconv.Atoi(episode[1])
				number, _ := strconv.Atoi(episode[2])
				episodeKey = key + "|" + strconv.Itoa(season) + "|" + strconv.Itoa(number)
				if item.Title != "" {
					title += " " + strings.ToUpper(episode[0])
				}
			}
			episodes[episodeKey] = true
		default:
			stats.Unknown++
		}
		if len(recent) < cap(recent) {
			recent = append(recent, SkyMedia{Name: title, Kind: kind, At: item.IndexedAt.Unix(), TMDBID: item.TMDBID, title: mediaTitle})
		}
	}
	stats.Movies, stats.Series, stats.Episodes = len(movies), len(series), len(episodes)
	return stats, recent
}

func (s *Server) handleSYCalendar(w http.ResponseWriter, r *http.Request) {
	start, err := time.Parse(syDayFormat, r.URL.Query().Get("from"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择有效的日历日期"})
		return
	}
	days := 7
	if r.URL.Query().Get("days") == "42" {
		days = 42
	}
	ctx := r.Context()
	items, err := s.store.ListSYManagedSubscriptionsInRange(ctx, start.Format(syDayFormat), start.AddDate(0, 0, days).Format(syDayFormat))
	if err != nil {
		writeErr(w, err)
		return
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	core, err := s.store.GetCoreConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	type calendarItem struct {
		store.SYSubscription
		InLibrary bool   `json:"in_library"`
		Season    int    `json:"season,omitempty"`
		Poster    string `json:"poster,omitempty"`
	}
	result := make([]calendarItem, 0, len(items))
	until := start.AddDate(0, 0, days).Format(syDayFormat)
	from := start.Format(syDayFormat)
	for _, item := range items {
		poster := syPosterURL(core.TMDBImageDomain, item.Details.Poster)
		if item.Details.Season > 0 {
			if len(item.Airings) == 0 {
				if item.Day >= from && item.Day < until {
					result = append(result, calendarItem{SYSubscription: item.SYSubscription, Season: item.Details.Season, Poster: poster})
				}
				continue
			}
			available, err := s.sySeasonInLibrary(ctx, full.LocalDir, item)
			if err != nil {
				writeErr(w, err)
				return
			}
			for _, airing := range item.Airings {
				if airing.Day < from || airing.Day >= until {
					continue
				}
				entry := item.SYSubscription
				entry.Day = airing.Day
				entry.Episode = fmt.Sprintf("S%02dE%02d", item.Details.Season, airing.Episode)
				result = append(result, calendarItem{SYSubscription: entry, InLibrary: available[airing.Episode], Season: item.Details.Season, Poster: poster})
			}
			continue
		}
		ready, err := s.syInLibrary(ctx, full.LocalDir, item.Kind, item.Details.TMDBID, item.Title, item.Episode)
		if err != nil {
			writeErr(w, err)
			return
		}
		result = append(result, calendarItem{SYSubscription: item.SYSubscription, InLibrary: ready, Poster: poster})
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSaveSYSubscription(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		store.SYSubscription
		Details *store.SYSubscriptionDetails `json:"details"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12288)).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无法读取订阅内容"})
		return
	}
	item := payload.SYSubscription
	item.ID = 0
	if r.Method == http.MethodPut {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅编号无效"})
			return
		}
		item.ID = id
	}
	item.Title = strings.TrimSpace(item.Title)
	item.Episode = strings.TrimSpace(item.Episode)
	_, dayErr := time.Parse(syDayFormat, item.Day)
	if item.Title == "" || utf8.RuneCountInString(item.Title) > 120 || utf8.RuneCountInString(item.Episode) > 40 || dayErr != nil || (item.Kind != "movie" && item.Kind != "tv") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写名称、类型和有效日期"})
		return
	}
	if item.Kind == "movie" {
		item.Episode = ""
	}
	if details := payload.Details; details != nil && details.Season != 0 {
		if item.Kind != "tv" || details.TMDBID <= 0 || details.Season < 1 || details.Season > 999 {
			syProblem(w, http.StatusBadRequest, errors.New("按季追更需要有效的电视剧 TMDB ID 和季号"))
			return
		}
		item.Episode = ""
	}
	if payload.Details != nil && strings.TrimSpace(payload.Details.Rule) == "" {
		if cfg, cerr := s.store.GetSYSettings(r.Context()); cerr == nil && strings.TrimSpace(cfg.DefaultRule) != "" {
			payload.Details.Rule = strings.TrimSpace(cfg.DefaultRule)
		}
	}
	if err := validateSYSubscriptionDetails(payload.Details); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	found, err := s.store.SaveSYSubscription(r.Context(), &item, payload.Details)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "订阅已不存在"})
		return
	}
	if r.Method == http.MethodPost && payload.Details != nil {
		s.enqueueSYSubscriptionCheck(item, *payload.Details)
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteSYSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅编号无效"})
		return
	}
	subInfo, _ := s.findSYSubscription(r.Context(), strconv.FormatInt(id, 10))
	found, err := s.store.DeleteSYSubscription(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "订阅已不存在"})
		return
	}
	if subInfo.Title != "" {
		s.recordDoubanTombstoneOnSubDelete(r.Context(), subInfo.Title, subInfo.Kind)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
