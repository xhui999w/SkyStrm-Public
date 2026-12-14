package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

type syTMDBItem struct {
	ID            int     `json:"id"`
	Kind          string  `json:"media_type"`
	Adult         bool    `json:"adult"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	Name          string  `json:"name"`
	OriginalName  string  `json:"original_name"`
	Overview      string  `json:"overview"`
	Release       string  `json:"release_date"`
	FirstAir      string  `json:"first_air_date"`
	Poster        string  `json:"poster_path"`
	Score         float64 `json:"vote_average"`
	Language      string  `json:"original_language"`
	Genres        []int   `json:"genre_ids"`
	Next          *struct {
		AirDate string `json:"air_date"`
		Season  int    `json:"season_number"`
		Episode int    `json:"episode_number"`
	} `json:"next_episode_to_air"`
}

type syCatalogItem struct {
	ID              int     `json:"id"`
	DoubanID        string  `json:"douban_id,omitempty"`
	Kind            string  `json:"kind"`
	Title           string  `json:"title"`
	OriginalTitle   string  `json:"-"`
	Overview        string  `json:"overview"`
	Date            string  `json:"date"`
	Poster          string  `json:"poster"`
	Score           float64 `json:"score"`
	InLibrary       bool    `json:"in_library"`
	SubscribedID    int64   `json:"subscribed_id"`
	CanShare        bool    `json:"can_share"`
	ScheduleDay     string  `json:"schedule_day,omitempty"`
	ScheduleEpisode string  `json:"schedule_episode,omitempty"`
}

var (
	syPosterPath = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,100}\.(jpg|jpeg|png|webp)$`)
	syLanguage   = regexp.MustCompile(`^[a-z]{2}$`)
	syDigits     = regexp.MustCompile(`^[0-9]{1,25}$`)
	syEpisodeKey = regexp.MustCompile(`(?i)^S[0-9]{1,3}[ ._-]*E[0-9]{1,4}$`)
)

func (s *Server) handleSYCatalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	listID, listErr := strconv.ParseInt(q.Get("list_id"), 10, 32)
	kind := q.Get("kind")
	if q.Has("list_id") && (listErr != nil || listID < 1) {
		syProblem(w, http.StatusBadRequest, errors.New("请输入有效的 TMDB 片单编号"))
		return
	}
	if listID == 0 && kind != "movie" && kind != "tv" {
		syProblem(w, http.StatusBadRequest, errors.New("请选择电影或剧集"))
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 || page > 500 {
		page = 1
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "include_adult": {"false"}}
	endpoint := "discover/" + kind
	keyword := strings.TrimSpace(q.Get("q"))
	id, _ := strconv.Atoi(q.Get("id"))
	trending := q.Get("trending")
	switch {
	case listID > 0:
	case id > 0:
		endpoint = kind + "/" + strconv.Itoa(id)
	case keyword != "":
		if len([]rune(keyword)) > 120 {
			syProblem(w, http.StatusBadRequest, errors.New("片名过长"))
			return
		}
		endpoint = "search/" + kind
		query.Set("query", keyword)
	case trending == "day" || trending == "week":
		endpoint = "trending/" + kind + "/" + trending
	case q.Get("chart") == "top":
		endpoint = kind + "/top_rated"
	case q.Get("chart") == "current":
		endpoint = "movie/now_playing"
		if kind == "tv" {
			endpoint = "tv/on_the_air"
		}
	default:
		sortBy := q.Get("sort")
		switch sortBy {
		case "popularity.asc", "vote_average.asc", "vote_average.desc":
		case "old", "new":
			field := "primary_release_date"
			if kind == "tv" {
				field = "first_air_date"
			}
			if sortBy == "new" {
				sortBy = field + ".desc"
			} else {
				sortBy = field + ".asc"
			}
		default:
			sortBy = "popularity.desc"
		}
		query.Set("sort_by", sortBy)
		if strings.HasPrefix(sortBy, "vote_average.") {
			query.Set("vote_count.gte", "25")
		}
		if language := q.Get("language"); syLanguage.MatchString(language) {
			query.Set("with_original_language", language)
		}
		if genre := q.Get("genre"); syDigits.MatchString(genre) {
			query.Set("with_genres", genre)
		}
	}
	yearField, dateField := "primary_release_year", "primary_release_date"
	if kind == "tv" {
		yearField, dateField = "first_air_date_year", "first_air_date"
	}
	year, _ := strconv.Atoi(q.Get("year"))
	if year >= 1880 && year <= 2100 {
		query.Set(yearField, strconv.Itoa(year))
	}
	if strings.HasSuffix(q.Get("year"), "s") {
		decade, _ := strconv.Atoi(strings.TrimSuffix(q.Get("year"), "s"))
		if decade >= 1880 && decade <= 2100 && decade%10 == 0 {
			query.Set(dateField+".gte", strconv.Itoa(decade)+"-01-01")
			query.Set(dateField+".lte", strconv.Itoa(decade+9)+"-12-31")
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
	defer cancel()
	var response struct {
		Name       string       `json:"name"`
		Results    []syTMDBItem `json:"results"`
		TotalPages int          `json:"total_pages"`
	}
	if listID > 0 {
		if err := s.orgSvc.ReadTMDBList(ctx, int(listID), url.Values{"page": {strconv.Itoa(page)}}, &response); err != nil {
			syProblem(w, http.StatusBadGateway, fmt.Errorf("无法读取 TMDB 公开片单：%w", err))
			return
		}
	} else if id > 0 {
		var item syTMDBItem
		if err := s.orgSvc.ReadTMDB(ctx, endpoint, query, &item); err != nil {
			syProblem(w, http.StatusBadGateway, err)
			return
		}
		response.Results, response.TotalPages = []syTMDBItem{item}, 1
	} else if err := s.orgSvc.ReadTMDB(ctx, endpoint, query, &response); err != nil {
		syProblem(w, http.StatusBadGateway, err)
		return
	}

	core, err := s.store.GetCoreConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	items := make([]syCatalogItem, 0, len(response.Results))
	for _, item := range response.Results {
		itemKind := kind
		if listID > 0 {
			itemKind = item.Kind
		}
		if item.Adult || item.ID <= 0 || (itemKind != "movie" && itemKind != "tv") {
			continue
		}
		catalog := item.catalog(itemKind, core.TMDBImageDomain)
		if catalog.Title == "" || !syMatchesTMDBFilters(item, catalog, q) {
			continue
		}
		items = append(items, catalog)
	}
	items, err = s.enrichSYCatalog(ctx, items, q.Get("status"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "page": page, "pages": min(response.TotalPages, 500), "name": response.Name})
}

func (s *Server) enrichSYCatalog(ctx context.Context, items []syCatalogItem, status string) ([]syCatalogItem, error) {
	if len(items) == 0 {
		return items, nil
	}
	subscriptions, err := s.store.ListSYManagedSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		return nil, err
	}
	localHits := make([]bool, len(items))
	for i, catalog := range items {
		localHits[i], err = s.syInLibrary(ctx, full.LocalDir, catalog.Kind, catalog.ID, catalog.Title, "")
		if err != nil {
			return nil, err
		}
	}
	embyHits := s.syCheckEmbyLibraryBatch(ctx, items, localHits)

	result := items[:0]
	for i, catalog := range items {
		localInLibrary := localHits[i]
		catalog.InLibrary = localInLibrary || embyHits[i]
		if (status == "in" && !catalog.InLibrary) || (status == "out" && catalog.InLibrary) {
			continue
		}
		for _, sub := range subscriptions {
			if sub.Kind != catalog.Kind ||
				(sub.Details.TMDBID != 0 && sub.Details.TMDBID != catalog.ID) ||
				(sub.Details.TMDBID == 0 && !strings.EqualFold(sub.Title, catalog.Title)) {
				continue
			}
			if catalog.SubscribedID == 0 {
				catalog.SubscribedID = sub.ID
			}
			if sub.Episode == "" && sub.Details.Season == 0 && localInLibrary {
				catalog.CanShare, catalog.SubscribedID = true, sub.ID
				break
			}
			if localInLibrary {
				ready, err := s.sySubscriptionInLibrary(ctx, full.LocalDir, sub)
				if err != nil {
					return nil, err
				}
				if ready {
					catalog.CanShare, catalog.SubscribedID = true, sub.ID
					break
				}
			}
		}
		result = append(result, catalog)
	}
	return result, nil
}

func (item syTMDBItem) catalog(kind, imageBase string) syCatalogItem {
	title, origTitle, date, schedule := item.Title, item.OriginalTitle, item.Release, item.Release
	episode := ""
	if kind == "tv" {
		title, origTitle, date, schedule = item.Name, item.OriginalName, item.FirstAir, ""
		if item.Next != nil && item.Next.AirDate != "" {
			schedule = item.Next.AirDate
			if item.Next.Episode > 0 {
				episode = fmt.Sprintf("S%02dE%02d", item.Next.Season, item.Next.Episode)
			}
		}
	}
	return syCatalogItem{
		ID: item.ID, Kind: kind, Title: title, OriginalTitle: origTitle, Overview: item.Overview, Date: date, ScheduleDay: schedule, ScheduleEpisode: episode,
		Poster: syPosterURL(imageBase, item.Poster), Score: item.Score,
	}
}

func syMatchesTMDBFilters(item syTMDBItem, catalog syCatalogItem, q url.Values) bool {
	if value := q.Get("language"); value != "" && value != item.Language {
		return false
	}
	if genre, err := strconv.Atoi(q.Get("genre")); err == nil && len(item.Genres) > 0 {
		matched := false
		for _, id := range item.Genres {
			matched = matched || id == genre
		}
		if !matched {
			return false
		}
	}
	date := item.Release
	if catalog.Kind == "tv" {
		date = item.FirstAir
	}
	if len(date) >= 4 {
		year := q.Get("year")
		if len(year) == 4 && date[:4] != year {
			return false
		}
		if len(year) == 5 && year[4] == 's' && date[:3] != year[:3] {
			return false
		}
	}
	return true
}

func syPosterURL(base, path string) string {
	if !syPosterPath.MatchString(path) {
		return ""
	}
	if parsed, err := url.Parse(base); err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		base = "https://image.tmdb.org"
	}
	return strings.TrimRight(base, "/") + "/t/p/w342" + path
}

func (s *Server) handleSYPoster(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("file")
	if !syPosterPath.MatchString(path) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	contents, contentType, err := s.orgSvc.ReadTMDBPoster(ctx, path)
	if err != nil {
		http.Error(w, "无法加载 TMDB 海报", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=43200")
	w.Header().Set("Vary", "Authorization")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(contents)
}

func (s *Server) syInLibrary(ctx context.Context, root, kind string, tmdbID int, title, episode string) (bool, error) {
	if root == "" {
		return false, nil
	}
	files, err := s.store.SkyMediaFiles(ctx, syncengine.FullSyncTaskID, kind, tmdbID, title)
	if err != nil {
		return false, err
	}
	if episode != "" && !syEpisodeKey.MatchString(episode) {
		return false, nil
	}
	wanted := syEpisode.FindStringSubmatch(episode)
	for _, item := range files {
		if wanted != nil {
			found := syEpisode.FindStringSubmatch(item.Name)
			if found == nil || strings.TrimLeft(wanted[1], "0") != strings.TrimLeft(found[1], "0") ||
				strings.TrimLeft(wanted[2], "0") != strings.TrimLeft(found[2], "0") {
				continue
			}
		}
		if sySTRMExists(root, item.LocalSTRM) {
			return true, nil
		}
	}
	return false, nil
}

func sySTRMExists(root, path string) bool {
	if root == "" || !strings.EqualFold(filepath.Ext(path), ".strm") {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

type sySubscriptionView struct {
	store.SYManagedSubscription
	InLibrary bool `json:"in_library"`
	CanShare  bool `json:"can_share"`
}

func (s *Server) handleSYSubscriptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	subscriptions, err := s.store.ListSYManagedSubscriptions(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	items := make([]sySubscriptionView, 0, len(subscriptions))
	for _, item := range subscriptions {
		ready, err := s.sySubscriptionInLibrary(ctx, full.LocalDir, item)
		if err != nil {
			writeErr(w, err)
			return
		}
		item.Details.PublishURL = ""
		items = append(items, sySubscriptionView{SYManagedSubscription: item, InLibrary: ready, CanShare: ready})
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) findSYSubscription(ctx context.Context, id string) (store.SYManagedSubscription, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		return store.SYManagedSubscription{}, errors.New("订阅编号无效")
	}
	items, err := s.store.ListSYManagedSubscriptions(ctx)
	if err != nil {
		return store.SYManagedSubscription{}, err
	}
	for _, item := range items {
		if item.ID == n {
			return item, nil
		}
	}
	return store.SYManagedSubscription{}, errors.New("订阅不存在")
}

func (s *Server) handleSYShare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	item, err := s.findSYSubscription(ctx, r.PathValue("id"))
	if err != nil {
		syProblem(w, http.StatusNotFound, err)
		return
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	ready, err := s.sySubscriptionInLibrary(ctx, full.LocalDir, item)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ready {
		syProblem(w, http.StatusConflict, errors.New("订阅入库并生成 STRM 后才能分享"))
		return
	}

	publishURL := item.Details.PublishURL
	if r.Method == http.MethodPut {
		var input struct {
			URL string `json:"url"`
		}
		if err := decodeSY(w, r, &input, 4096); err != nil {
			syProblem(w, http.StatusBadRequest, err)
			return
		}
		publishURL = strings.TrimSpace(input.URL)
		if publishURL != "" && !syValid115ShareURL(publishURL) {
			syProblem(w, http.StatusBadRequest, errors.New("请输入有效的 115 分享链接"))
			return
		}
		found, err := s.store.SetSYPublishURL(ctx, item, publishURL)
		if err != nil {
			writeErr(w, err)
			return
		}
		if !found {
			syProblem(w, http.StatusNotFound, errors.New("订阅已不存在"))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"title": item.Title, "episode": item.Episode, "url": publishURL})
}
