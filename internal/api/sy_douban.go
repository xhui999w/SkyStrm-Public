package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	syDoubanSource     = "https://doudarr.kfstorm.com"
	syDoubanRexxarBase = "https://m.douban.com/rexxar/api/v2"
	syDoubanPageSize   = 24
	syDoubanMobileUA   = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
)

var (
	syDoubanNumber     = regexp.MustCompile(`^[1-9][0-9]{0,14}$`)
	syDoubanCollection = regexp.MustCompile(`^[a-z][a-z0-9_]{0,79}$`)
	syDoubanPosterHost = regexp.MustCompile(`^img[0-9]+\.doubanio\.com$`)
	syYear4            = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)
	syIMDbID           = regexp.MustCompile(`^tt[0-9]{7,12}$`)
	syDoubanClient     = &http.Client{
		Timeout:       14 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	syDoubanPosterMu    sync.RWMutex
	syDoubanPosterCache = map[string]syDoubanPosterCacheItem{}
)

type syDoubanPosterCacheItem struct {
	data        []byte
	contentType string
	expires     time.Time
}

type syDoubanEntry struct {
	ID     string `json:"douban_id"`
	Title  string `json:"title"`
	IMDbID string `json:"imdb_id"`
}

type syDoubanRichItem struct {
	DoubanID     string
	Kind         string
	Title        string
	Overview     string
	Date         string
	Year         int
	Poster       string
	Score        float64
	CardSubtitle string
	RegionText   string
	GenreText    string
}

type syDoubanPage struct {
	entries []syDoubanEntry
	expires time.Time
}

type syDoubanRichPage struct {
	items   []syDoubanRichItem
	total   int
	expires time.Time
}

type syDoubanCatalog struct {
	client     *http.Client
	rexxarBase string // overridable in tests
	mu         sync.Mutex
	lists      map[string]syDoubanPage
	rexxar     map[string]syDoubanRichPage
}

type syDoubanChartDef struct {
	Collection string
	Name       string
	Kind       string
	MaxItems   int
}

var syDoubanMovieCharts = map[string]syDoubanChartDef{
	"realtime": {Collection: "movie_real_time_hotest", Name: "豆瓣电影实时热榜", Kind: "movie", MaxItems: 50},
	"hot":      {Collection: "movie_hot_gaia", Name: "豆瓣热门电影", Kind: "movie", MaxItems: 100},
	"top":      {Collection: "movie_top250", Name: "豆瓣电影 Top 250", Kind: "movie", MaxItems: 250},
	"showing":  {Collection: "movie_showing", Name: "豆瓣正在上映", Kind: "movie", MaxItems: 50},
	"weekly":   {Collection: "movie_weekly_best", Name: "豆瓣电影一周口碑榜", Kind: "movie", MaxItems: 50},
}

var syDoubanTVCharts = map[string]syDoubanChartDef{
	"realtime":       {Collection: "tv_real_time_hotest", Name: "豆瓣剧集实时热榜", Kind: "tv", MaxItems: 50},
	"hot":            {Collection: "tv_hot", Name: "豆瓣热门剧集", Kind: "tv", MaxItems: 100},
	"chinese_weekly": {Collection: "tv_chinese_best_weekly", Name: "豆瓣华语口碑剧集榜", Kind: "tv", MaxItems: 50},
	"global_weekly":  {Collection: "tv_global_best_weekly", Name: "豆瓣全球口碑剧集榜", Kind: "tv", MaxItems: 50},
	"domestic":       {Collection: "tv_domestic", Name: "豆瓣华语剧集", Kind: "tv", MaxItems: 50},
	"american":       {Collection: "tv_american", Name: "豆瓣欧美剧", Kind: "tv", MaxItems: 50},
	"korean":         {Collection: "tv_korean", Name: "豆瓣韩剧", Kind: "tv", MaxItems: 50},
	"japanese":       {Collection: "tv_japanese", Name: "豆瓣日剧", Kind: "tv", MaxItems: 50},
	"animation":      {Collection: "tv_animation", Name: "豆瓣动画剧集", Kind: "tv", MaxItems: 50},
	"show":           {Collection: "show_hot", Name: "豆瓣热门综艺", Kind: "tv", MaxItems: 60},
}

var syDoubanChineseRegions = []string{"中国大陆", "中国香港", "中国台湾", "华语", "香港", "台湾", "中国"}
var syDoubanWesternRegions = []string{
	"美国", "英国", "法国", "德国", "加拿大", "意大利", "西班牙", "澳大利亚",
	"瑞典", "丹麦", "挪威", "爱尔兰", "新西兰", "比利时", "荷兰", "瑞士",
	"奥地利", "波兰", "捷克", "俄罗斯", "墨西哥", "阿根廷", "巴西", "芬兰", "冰岛", "匈牙利", "希腊", "葡萄牙",
}

func syDoubanListPath(input string) (string, bool) {
	input = strings.TrimSpace(input)
	if syDoubanNumber.MatchString(input) {
		return "/doulist/" + input, true
	}
	parsed, err := url.Parse(input)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return "", false
	}
	group, id, _ := strings.Cut(strings.Trim(parsed.Path, "/"), "/")
	switch parsed.Host {
	case "www.douban.com", "douban.com", "m.douban.com":
		if group == "doulist" && syDoubanNumber.MatchString(id) {
			return "/doulist/" + id, true
		}
		if group == "subject_collection" && syDoubanCollection.MatchString(id) {
			return "/collection/" + id, true
		}
	}
	return "", false
}

func (catalog *syDoubanCatalog) httpClient() *http.Client {
	if catalog.client != nil {
		return catalog.client
	}
	return syDoubanClient
}

func (catalog *syDoubanCatalog) baseRexxar() string {
	if strings.TrimSpace(catalog.rexxarBase) != "" {
		return strings.TrimRight(catalog.rexxarBase, "/")
	}
	return syDoubanRexxarBase
}

func (catalog *syDoubanCatalog) entries(ctx context.Context, path string) ([]syDoubanEntry, error) {
	catalog.mu.Lock()
	cached := catalog.lists[path]
	catalog.mu.Unlock()
	if time.Now().Before(cached.expires) {
		return cached.entries, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, syDoubanSource+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := catalog.httpClient().Do(req)
	if err != nil {
		return nil, errors.New("豆瓣列表服务暂时无法连接")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("豆瓣列表服务返回 HTTP %d", resp.StatusCode)
	}
	const maxResponse = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	var rows []syDoubanEntry
	if err != nil || len(body) > maxResponse || json.Unmarshal(body, &rows) != nil || rows == nil {
		return nil, errors.New("豆瓣列表数据无法读取")
	}
	seen := make(map[string]bool)
	entries := rows[:0]
	for _, row := range rows {
		row.Title = strings.TrimSpace(row.Title)
		if !syDoubanNumber.MatchString(row.ID) || seen[row.ID] || row.Title == "" || len([]rune(row.Title)) > 120 {
			continue
		}
		entries = append(entries, row)
		seen[row.ID] = true
	}
	catalog.mu.Lock()
	if len(catalog.lists) >= 32 || catalog.lists == nil {
		catalog.lists = make(map[string]syDoubanPage, 32)
	}
	ttl := 20 * time.Minute
	if len(entries) == 0 {
		ttl = time.Minute
	}
	catalog.lists[path] = syDoubanPage{entries: entries, expires: time.Now().Add(ttl)}
	catalog.mu.Unlock()
	return entries, nil
}

func (catalog *syDoubanCatalog) collectionItems(ctx context.Context, collectionID, defaultKind string, maxItems int) ([]syDoubanRichItem, error) {
	cacheKey := collectionID + "|" + defaultKind
	catalog.mu.Lock()
	cached := catalog.rexxar[cacheKey]
	catalog.mu.Unlock()
	if time.Now().Before(cached.expires) {
		return cached.items, nil
	}

	if maxItems <= 0 {
		maxItems = 50
	}
	const chunkSize = 50
	items := make([]syDoubanRichItem, 0, min(maxItems, 100))
	seen := make(map[string]bool)

	for start := 0; start < maxItems; start += chunkSize {
		count := min(chunkSize, maxItems-start)
		endpoint := fmt.Sprintf("%s/subject_collection/%s/items?start=%d&count=%d", catalog.baseRexxar(), collectionID, start, count)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", syDoubanMobileUA)
		req.Header.Set("Referer", "https://m.douban.com/movie/")
		req.Header.Set("Accept", "application/json, text/plain, */*")

		resp, err := catalog.httpClient().Do(req)
		if err != nil {
			if len(items) > 0 {
				break
			}
			return nil, errors.New("豆瓣榜单服务暂时无法连接")
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			if len(items) > 0 {
				break
			}
			return nil, fmt.Errorf("豆瓣榜单返回 HTTP %d", resp.StatusCode)
		}

		var payload struct {
			Total int `json:"total"`
			Items []struct {
				ID           any    `json:"id"`
				Title        string `json:"title"`
				Type         string `json:"type"`
				Year         any    `json:"year"`
				ReleaseDate  string `json:"release_date"`
				CardSubtitle string `json:"card_subtitle"`
				Description  string `json:"description"`
				CoverURL     string `json:"cover_url"`
				Cover        *struct {
					URL string `json:"url"`
				} `json:"cover"`
				Pic *struct {
					Large  string `json:"large"`
					Normal string `json:"normal"`
				} `json:"pic"`
				Rating *struct {
					Value float64 `json:"value"`
				} `json:"rating"`
			} `json:"subject_collection_items"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			if len(items) > 0 {
				break
			}
			return nil, errors.New("豆瓣榜单数据解析失败")
		}
		if len(payload.Items) == 0 {
			break
		}

		for _, raw := range payload.Items {
			idStr := strings.TrimSpace(anyString(raw.ID))
			title := strings.TrimSpace(raw.Title)
			if idStr == "" || title == "" || seen[idStr] {
				continue
			}
			seen[idStr] = true

			kind := defaultKind
			if strings.EqualFold(raw.Type, "tv") {
				kind = "tv"
			} else if strings.EqualFold(raw.Type, "movie") {
				kind = "movie"
			}
			if kind != "movie" && kind != "tv" {
				kind = "movie"
			}

			poster := ""
			if raw.Cover != nil && strings.TrimSpace(raw.Cover.URL) != "" {
				poster = strings.TrimSpace(raw.Cover.URL)
			} else if raw.Pic != nil && strings.TrimSpace(raw.Pic.Large) != "" {
				poster = strings.TrimSpace(raw.Pic.Large)
			} else if raw.Pic != nil && strings.TrimSpace(raw.Pic.Normal) != "" {
				poster = strings.TrimSpace(raw.Pic.Normal)
			} else if strings.TrimSpace(raw.CoverURL) != "" {
				poster = strings.TrimSpace(raw.CoverURL)
			}
			poster = normalizeDoubanPosterURL(poster)

			score := 0.0
			if raw.Rating != nil && raw.Rating.Value > 0 {
				score = raw.Rating.Value
			}

			yearStr, regionText, genreText := parseDoubanCardSubtitle(raw.CardSubtitle)
			if y := strings.TrimSpace(anyString(raw.Year)); syYear4.MatchString(y) {
				yearStr = syYear4.FindString(y)
			}
			yearNum, _ := strconv.Atoi(yearStr)
			dateStr := yearStr
			if rd := strings.TrimSpace(raw.ReleaseDate); rd != "" && yearStr != "" {
				if strings.HasPrefix(rd, yearStr) {
					dateStr = rd
				} else if len(rd) == 5 && strings.Contains(rd, ".") {
					dateStr = yearStr + "-" + strings.ReplaceAll(rd, ".", "-")
				}
			}

			overview := strings.TrimSpace(raw.Description)
			if overview == "" {
				overview = strings.TrimSpace(raw.CardSubtitle)
			}

			items = append(items, syDoubanRichItem{
				DoubanID:     idStr,
				Kind:         kind,
				Title:        title,
				Overview:     overview,
				Date:         dateStr,
				Year:         yearNum,
				Poster:       poster,
				Score:        score,
				CardSubtitle: strings.TrimSpace(raw.CardSubtitle),
				RegionText:   regionText,
				GenreText:    genreText,
			})
		}

		if payload.Total > 0 && start+len(payload.Items) >= payload.Total {
			break
		}
		if len(payload.Items) < count {
			break
		}
	}

	catalog.mu.Lock()
	if catalog.rexxar == nil || len(catalog.rexxar) >= 32 {
		catalog.rexxar = make(map[string]syDoubanRichPage, 32)
	}
	ttl := 25 * time.Minute
	if len(items) == 0 {
		ttl = 2 * time.Minute
	}
	catalog.rexxar[cacheKey] = syDoubanRichPage{items: items, total: len(items), expires: time.Now().Add(ttl)}
	catalog.mu.Unlock()
	return items, nil
}

func (catalog *syDoubanCatalog) recommendItems(ctx context.Context, kind, sortBy, year, region, genre string, start, count int) ([]syDoubanRichItem, int, error) {
	if kind != "tv" {
		kind = "movie"
	}
	if start < 0 {
		start = 0
	}
	if count <= 0 {
		count = syDoubanPageSize
	}

	var tagList []string
	cats := map[string]string{}
	if region != "" {
		tagList = append(tagList, region)
		cats["地区"] = region
	}
	if genre != "" {
		tagList = append(tagList, genre)
		cats["类型"] = genre
	}
	if year != "" {
		tagList = append(tagList, year)
	}

	// Map Douban explore sort modes cleanly so all 4 modes always return 500 rich results:
	// - "hot" (近期热门): current year + sort=T (when year blank) or selected year + sort=U
	// - "" / "T" (综合排序): sort=T when tags non-empty, else sort=U (avoids Douban's 8-item empty-tag quirk)
	// - "R" (最新上映): sort=R
	// - "S" (高分优先): sort=S
	apiSort := "U"
	switch sortBy {
	case "hot":
		if year == "" {
			tagList = append(tagList, strconv.Itoa(time.Now().Year()))
			apiSort = "T"
		} else {
			apiSort = "U"
		}
	case "R":
		apiSort = "R"
	case "S":
		apiSort = "S"
	default: // "" or "T" (综合排序)
		if len(tagList) > 0 {
			apiSort = "T"
		} else {
			apiSort = "U"
		}
	}
	tagsStr := strings.Join(tagList, ",")
	catsJSON, _ := json.Marshal(cats)

	cacheKey := fmt.Sprintf("rec|%s|%s|%s|%d|%d", kind, apiSort, tagsStr, start, count)
	catalog.mu.Lock()
	cached := catalog.rexxar[cacheKey]
	catalog.mu.Unlock()
	if time.Now().Before(cached.expires) {
		return cached.items, cached.total, nil
	}

	params := url.Values{
		"refresh":             {"0"},
		"start":               {strconv.Itoa(start)},
		"count":               {strconv.Itoa(count)},
		"selected_categories": {string(catsJSON)},
		"uncollect":           {"false"},
		"sort":                {apiSort},
		"tags":                {tagsStr},
	}
	endpoint := fmt.Sprintf("%s/%s/recommend?%s", catalog.baseRexxar(), kind, params.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", syDoubanMobileUA)
	req.Header.Set("Referer", fmt.Sprintf("https://m.douban.com/%s/", kind))
	req.Header.Set("Accept", "application/json, text/plain, */*")

	resp, err := catalog.httpClient().Do(req)
	if err != nil {
		return nil, 0, errors.New("豆瓣推荐服务暂时无法连接")
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil || resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("豆瓣推荐返回 HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Total int `json:"total"`
		Items []struct {
			ID           any    `json:"id"`
			Title        string `json:"title"`
			Type         string `json:"type"`
			Year         any    `json:"year"`
			ReleaseDate  string `json:"release_date"`
			CardSubtitle string `json:"card_subtitle"`
			Description  string `json:"description"`
			CoverURL     string `json:"cover_url"`
			Cover        *struct {
				URL string `json:"url"`
			} `json:"cover"`
			Pic *struct {
				Large  string `json:"large"`
				Normal string `json:"normal"`
			} `json:"pic"`
			Rating *struct {
				Value float64 `json:"value"`
			} `json:"rating"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, 0, errors.New("豆瓣推荐数据解析失败")
	}

	items := make([]syDoubanRichItem, 0, len(payload.Items))
	seen := make(map[string]bool, len(payload.Items))
	for _, raw := range payload.Items {
		if raw.Type != "" && !strings.EqualFold(raw.Type, "movie") && !strings.EqualFold(raw.Type, "tv") {
			continue
		}
		idStr := strings.TrimSpace(anyString(raw.ID))
		title := strings.TrimSpace(raw.Title)
		if idStr == "" || title == "" || seen[idStr] {
			continue
		}
		seen[idStr] = true

		itemKind := kind
		if strings.EqualFold(raw.Type, "tv") {
			itemKind = "tv"
		} else if strings.EqualFold(raw.Type, "movie") {
			itemKind = "movie"
		}

		poster := ""
		if raw.Cover != nil && strings.TrimSpace(raw.Cover.URL) != "" {
			poster = strings.TrimSpace(raw.Cover.URL)
		} else if raw.Pic != nil && strings.TrimSpace(raw.Pic.Large) != "" {
			poster = strings.TrimSpace(raw.Pic.Large)
		} else if raw.Pic != nil && strings.TrimSpace(raw.Pic.Normal) != "" {
			poster = strings.TrimSpace(raw.Pic.Normal)
		} else if strings.TrimSpace(raw.CoverURL) != "" {
			poster = strings.TrimSpace(raw.CoverURL)
		}
		poster = normalizeDoubanPosterURL(poster)

		score := 0.0
		if raw.Rating != nil && raw.Rating.Value > 0 {
			score = raw.Rating.Value
		}

		yearStr, regionText, genreText := parseDoubanCardSubtitle(raw.CardSubtitle)
		if y := strings.TrimSpace(anyString(raw.Year)); syYear4.MatchString(y) {
			yearStr = syYear4.FindString(y)
		}
		yearNum, _ := strconv.Atoi(yearStr)
		dateStr := yearStr
		if rd := strings.TrimSpace(raw.ReleaseDate); rd != "" && yearStr != "" && strings.HasPrefix(rd, yearStr) {
			dateStr = rd
		}
		overview := strings.TrimSpace(raw.Description)
		if overview == "" {
			overview = strings.TrimSpace(raw.CardSubtitle)
		}

		items = append(items, syDoubanRichItem{
			DoubanID:     idStr,
			Kind:         itemKind,
			Title:        title,
			Overview:     overview,
			Date:         dateStr,
			Year:         yearNum,
			Poster:       poster,
			Score:        score,
			CardSubtitle: strings.TrimSpace(raw.CardSubtitle),
			RegionText:   regionText,
			GenreText:    genreText,
		})
	}

	total := payload.Total
	if total < start+len(items) {
		total = start + len(items)
	}
	if total > 500 {
		total = 500
	}

	catalog.mu.Lock()
	if catalog.rexxar == nil || len(catalog.rexxar) >= 64 {
		catalog.rexxar = make(map[string]syDoubanRichPage, 64)
	}
	ttl := 15 * time.Minute
	if len(items) == 0 {
		ttl = 2 * time.Minute
	}
	catalog.rexxar[cacheKey] = syDoubanRichPage{items: items, total: total, expires: time.Now().Add(ttl)}
	catalog.mu.Unlock()
	return items, total, nil
}

func normalizeDoubanPosterURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") {
		raw = "https://" + strings.TrimPrefix(raw, "http://")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !syDoubanPosterHost.MatchString(strings.ToLower(u.Hostname())) {
		return ""
	}
	return raw
}

func anyString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(x)
	}
}

func parseDoubanCardSubtitle(sub string) (year, region, genre string) {
	parts := strings.Split(sub, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) >= 1 {
		if m := syYear4.FindString(parts[0]); m != "" {
			year = m
		}
	}
	if len(parts) >= 2 {
		region = parts[1]
	}
	if len(parts) >= 3 {
		genre = parts[2]
	}
	return year, region, genre
}

func matchesDoubanRegion(item syDoubanRichItem, region string) bool {
	region = strings.TrimSpace(region)
	if region == "" {
		return true
	}
	hay := item.RegionText
	if hay == "" {
		hay = item.CardSubtitle
	}
	switch region {
	case "华语":
		for _, kw := range syDoubanChineseRegions {
			if strings.Contains(hay, kw) {
				return true
			}
		}
		return false
	case "欧美":
		for _, kw := range syDoubanWesternRegions {
			if strings.Contains(hay, kw) {
				return true
			}
		}
		return false
	default:
		return strings.Contains(hay, region)
	}
}

func matchesDoubanGenre(item syDoubanRichItem, genre string) bool {
	genre = strings.TrimSpace(genre)
	if genre == "" {
		return true
	}
	hay := item.GenreText
	if hay == "" {
		hay = item.CardSubtitle
	}
	return strings.Contains(hay, genre)
}

func (s *Server) handleSYDoubanCatalog(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	view := query.Get("view")
	kind := strings.ToLower(strings.TrimSpace(query.Get("kind")))
	if kind != "tv" {
		kind = "movie"
	}
	keyword := strings.ToLower(strings.TrimSpace(query.Get("q")))
	if len([]rune(keyword)) > 120 {
		syProblem(w, http.StatusBadRequest, errors.New("片名过长"))
		return
	}
	year := strings.TrimSpace(query.Get("year"))
	region := strings.TrimSpace(query.Get("region"))
	genre := strings.TrimSpace(query.Get("genre"))
	sortBy := strings.TrimSpace(query.Get("sort"))
	status := strings.TrimSpace(query.Get("status"))

	if view == "browse" {
		page, _ := strconv.Atoi(query.Get("page"))
		if page < 1 {
			page = 1
		}
		kindLabel := "电影"
		if kind == "tv" {
			kindLabel = "剧集"
		}
		sortLabel := "近期热门"
		switch sortBy {
		case "R":
			sortLabel = "最新上映"
		case "S":
			sortLabel = "高分推荐"
		case "", "T":
			sortLabel = "综合推荐"
		}
		name := "豆瓣" + sortLabel + kindLabel

		fetchStart := (page - 1) * syDoubanPageSize
		fetchCount := syDoubanPageSize
		if keyword != "" || status == "in" || status == "out" {
			fetchStart = 0
			fetchCount = 60
		}
		richItems, total, err := s.doubanCatalog.recommendItems(r.Context(), kind, sortBy, year, region, genre, fetchStart, fetchCount)
		if err != nil {
			syProblem(w, http.StatusBadGateway, err)
			return
		}

		allCatalog := make([]syCatalogItem, 0, len(richItems))
		for _, it := range richItems {
			if keyword != "" &&
				!strings.Contains(strings.ToLower(it.Title), keyword) &&
				!strings.Contains(strings.ToLower(it.CardSubtitle), keyword) &&
				it.DoubanID != keyword {
				continue
			}
			allCatalog = append(allCatalog, syCatalogItem{
				DoubanID: it.DoubanID,
				Kind:     it.Kind,
				Title:    it.Title,
				Overview: it.Overview,
				Date:     it.Date,
				Poster:   it.Poster,
				Score:    it.Score,
			})
		}

		enriched, err := s.enrichSYCatalog(r.Context(), allCatalog, status)
		if err != nil {
			writeErr(w, err)
			return
		}
		if keyword != "" || status == "in" || status == "out" {
			total = len(enriched)
			pages := max(1, (total+syDoubanPageSize-1)/syDoubanPageSize)
			page = max(1, min(page, pages))
			start := min((page-1)*syDoubanPageSize, total)
			pageItems := enriched[start:min(start+syDoubanPageSize, total)]
			writeJSON(w, http.StatusOK, map[string]any{
				"items": pageItems, "name": name, "page": page, "pages": pages, "total": total, "message": "",
			})
			return
		}

		pages := max(1, (total+syDoubanPageSize-1)/syDoubanPageSize)
		writeJSON(w, http.StatusOK, map[string]any{
			"items": enriched, "name": name, "page": page, "pages": pages, "total": total, "message": "",
		})
		return
	}

	if view == "chart" {
		var def syDoubanChartDef
		chartKey := strings.TrimSpace(query.Get("chart"))
		if kind == "tv" {
			var ok bool
			def, ok = syDoubanTVCharts[chartKey]
			if !ok {
				def = syDoubanTVCharts["realtime"]
			}
		} else {
			var ok bool
			def, ok = syDoubanMovieCharts[chartKey]
			if !ok {
				def = syDoubanMovieCharts["realtime"]
			}
		}

		richItems, err := s.doubanCatalog.collectionItems(r.Context(), def.Collection, def.Kind, def.MaxItems)
		if err != nil {
			syProblem(w, http.StatusBadGateway, err)
			return
		}

		filtered := make([]syDoubanRichItem, 0, len(richItems))
		for _, item := range richItems {
			if keyword != "" &&
				!strings.Contains(strings.ToLower(item.Title), keyword) &&
				!strings.Contains(strings.ToLower(item.CardSubtitle), keyword) &&
				item.DoubanID != keyword {
				continue
			}
			if !matchesDoubanRegion(item, region) || !matchesDoubanGenre(item, genre) {
				continue
			}
			filtered = append(filtered, item)
		}

		switch sortBy {
		case "score_desc":
			sort.SliceStable(filtered, func(i, j int) bool {
				if filtered[i].Score == filtered[j].Score {
					return filtered[i].Year > filtered[j].Year
				}
				return filtered[i].Score > filtered[j].Score
			})
		case "score_asc":
			sort.SliceStable(filtered, func(i, j int) bool {
				si, sj := filtered[i].Score, filtered[j].Score
				if si <= 0 {
					si = 99
				}
				if sj <= 0 {
					sj = 99
				}
				return si < sj
			})
		case "year_desc":
			sort.SliceStable(filtered, func(i, j int) bool {
				return filtered[i].Year > filtered[j].Year
			})
		case "year_asc":
			sort.SliceStable(filtered, func(i, j int) bool {
				yi, yj := filtered[i].Year, filtered[j].Year
				if yi <= 0 {
					yi = 9999
				}
				if yj <= 0 {
					yj = 9999
				}
				return yi < yj
			})
		}

		allCatalog := make([]syCatalogItem, 0, len(filtered))
		for _, it := range filtered {
			allCatalog = append(allCatalog, syCatalogItem{
				DoubanID: it.DoubanID,
				Kind:     it.Kind,
				Title:    it.Title,
				Overview: it.Overview,
				Date:     it.Date,
				Poster:   it.Poster,
				Score:    it.Score,
			})
		}

		// When filtering by in/out library status, enrich full filtered set first so pagination counts stay exact
		var pageItems []syCatalogItem
		var total int
		if status == "in" || status == "out" {
			enriched, err := s.enrichSYCatalog(r.Context(), allCatalog, status)
			if err != nil {
				writeErr(w, err)
				return
			}
			total = len(enriched)
			pages := max(1, (total+syDoubanPageSize-1)/syDoubanPageSize)
			page, _ := strconv.Atoi(query.Get("page"))
			page = max(1, min(page, pages))
			start := min((page-1)*syDoubanPageSize, total)
			pageItems = enriched[start:min(start+syDoubanPageSize, total)]
			writeJSON(w, http.StatusOK, map[string]any{
				"items": pageItems, "name": def.Name, "page": page, "pages": pages, "total": total, "message": "",
			})
			return
		}

		total = len(allCatalog)
		pages := max(1, (total+syDoubanPageSize-1)/syDoubanPageSize)
		page, _ := strconv.Atoi(query.Get("page"))
		page = max(1, min(page, pages))
		start := min((page-1)*syDoubanPageSize, total)
		slice := allCatalog[start:min(start+syDoubanPageSize, total)]
		pageItems, err = s.enrichSYCatalog(r.Context(), slice, "")
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": pageItems, "name": def.Name, "page": page, "pages": pages, "total": total, "message": "",
		})
		return
	}

	if view != "list" {
		syProblem(w, http.StatusBadRequest, errors.New("请选择豆瓣发现、榜单或片单"))
		return
	}

	// Custom Douban doulist / subject_collection URL via doudarr (preserves IMDb->TMDB matching)
	path, valid := syDoubanListPath(query.Get("list"))
	if !valid {
		syProblem(w, http.StatusBadRequest, errors.New("请输入豆瓣公开片单链接或豆列编号"))
		return
	}
	entries, err := s.doubanCatalog.entries(r.Context(), path)
	if err != nil {
		syProblem(w, http.StatusBadGateway, err)
		return
	}
	if keyword != "" {
		filtered := make([]syDoubanEntry, 0, len(entries))
		for _, entry := range entries {
			if strings.Contains(strings.ToLower(entry.Title), keyword) || entry.ID == keyword || entry.IMDbID == keyword {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	pages := (len(entries) + syDoubanPageSize - 1) / syDoubanPageSize
	page, _ := strconv.Atoi(query.Get("page"))
	page = max(1, min(page, pages))
	start := min((page-1)*syDoubanPageSize, len(entries))
	core, err := s.store.GetCoreConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	items := s.syMatchDoubanPage(r.Context(), entries[start:min(start+syDoubanPageSize, len(entries))], core.TMDBImageDomain)
	items, err = s.enrichSYCatalog(r.Context(), items, status)
	if err != nil {
		writeErr(w, err)
		return
	}
	message := ""
	if keyword == "" && len(entries) == 0 {
		message = "数据源未返回条目，部分豆瓣片单可能仅含剧集或尚未收录。"
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "name": "豆瓣片单", "page": page, "pages": pages, "message": message})
}

func (s *Server) handleSYDoubanPoster(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || !syDoubanPosterHost.MatchString(strings.ToLower(u.Hostname())) || !strings.HasPrefix(u.Path, "/view/") {
		http.NotFound(w, r)
		return
	}

	syDoubanPosterMu.RLock()
	cached, ok := syDoubanPosterCache[rawURL]
	syDoubanPosterMu.RUnlock()
	if ok && time.Now().Before(cached.expires) {
		w.Header().Set("Content-Type", cached.contentType)
		w.Header().Set("Cache-Control", "private, max-age=43200")
		w.Header().Set("Vary", "Authorization")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(cached.data)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	candidates := []string{rawURL}
	// Mirror fallback img1/img2/img3/img9 + s_ratio -> m_ratio
	for _, host := range []string{"img1.doubanio.com", "img2.doubanio.com", "img3.doubanio.com", "img9.doubanio.com"} {
		if !strings.EqualFold(u.Hostname(), host) {
			cp := *u
			cp.Host = host
			candidates = append(candidates, cp.String())
		}
	}
	if strings.Contains(u.Path, "s_ratio_poster") {
		cp := *u
		cp.Path = strings.Replace(cp.Path, "s_ratio_poster", "m_ratio_poster", 1)
		candidates = append(candidates, cp.String())
	}

	var data []byte
	ct := "image/jpeg"
	const maxImg = 4 << 20
	client := s.doubanCatalog.httpClient()
	for _, cand := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cand, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", doubanDesktopUA)
		req.Header.Set("Referer", "https://movie.douban.com/")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, maxImg+1))
		resp.Body.Close()
		if rerr == nil && resp.StatusCode == http.StatusOK && len(body) > 0 && len(body) <= maxImg {
			data = body
			if hct := resp.Header.Get("Content-Type"); strings.HasPrefix(strings.ToLower(hct), "image/") {
				ct = hct
			}
			break
		}
	}
	if len(data) == 0 {
		http.Error(w, "豆瓣海报加载失败", http.StatusBadGateway)
		return
	}

	syDoubanPosterMu.Lock()
	if len(syDoubanPosterCache) >= 300 {
		syDoubanPosterCache = make(map[string]syDoubanPosterCacheItem, 300)
	}
	syDoubanPosterCache[rawURL] = syDoubanPosterCacheItem{
		data:        data,
		contentType: ct,
		expires:     time.Now().Add(6 * time.Hour),
	}
	syDoubanPosterMu.Unlock()

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=43200")
	w.Header().Set("Vary", "Authorization")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *Server) syMatchDoubanPage(ctx context.Context, entries []syDoubanEntry, imageBase string) []syCatalogItem {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	items := make([]syCatalogItem, len(entries))
	workers := min(6, len(entries))
	var group sync.WaitGroup
	for worker := range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := worker; index < len(entries); index += workers {
				entry := entries[index]
				item := syCatalogItem{Title: entry.Title, Kind: "movie", DoubanID: entry.ID}
				var match struct {
					Movies []syTMDBItem `json:"movie_results"`
					TV     []syTMDBItem `json:"tv_results"`
				}
				if ctx.Err() == nil && syIMDbID.MatchString(entry.IMDbID) &&
					s.orgSvc.ReadTMDB(ctx, "find/"+entry.IMDbID, url.Values{"external_source": {"imdb_id"}}, &match) == nil {
					media, kind := match.Movies, "movie"
					if len(media) == 0 {
						media, kind = match.TV, "tv"
					}
					if len(match.Movies)+len(match.TV) == 1 && !media[0].Adult && media[0].ID > 0 {
						item = media[0].catalog(kind, imageBase)
						item.Title, item.DoubanID = entry.Title, entry.ID
					}
				}
				items[index] = item
			}
		}()
	}
	group.Wait()
	return items
}
