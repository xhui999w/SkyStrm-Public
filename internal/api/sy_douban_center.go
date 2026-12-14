package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"skystrm/internal/store"
)

const doubanDesktopUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var (
	reDoubanComingBlock = regexp.MustCompile(`(?s)<div class="item mod[^"]*"[^>]*>(.*?)</div>\s*</div>`)
	reDoubanHrefSubj    = regexp.MustCompile(`https?://movie\.douban\.com/subject/(\d+)/?`)
	reDoubanImgSrc      = regexp.MustCompile(`<img[^>]+src="([^"]+)"`)
	reDoubanH3Title     = regexp.MustCompile(`(?s)<h3>\s*<a[^>]*>(.*?)</a>`)
	reDoubanWantNum     = regexp.MustCompile(`(\d+)\s*人想看`)
	reDoubanChartBox    = regexp.MustCompile(`(?s)id="listCont2"[^>]*>(.*?)</ul>`)
	reDoubanChartItem   = regexp.MustCompile(`(?s)<a[^>]+href="https?://movie\.douban\.com/subject/(\d+)/?"[^>]*>(.*?)</a>`)
	reDoubanHTMLTag     = regexp.MustCompile(`<[^>]+>`)
	reDoubanDBCL2UID    = regexp.MustCompile(`dbcl2="?(\d+):`)
	reDoubanWishItem    = regexp.MustCompile(`(?s)<div class="item comment-item"[^>]*>(.*?)<div class="opt-r"`)
	reDoubanWishTitle   = regexp.MustCompile(`(?s)<li class="title">.*?<a[^>]+href="https?://movie\.douban\.com/subject/(\d+)/?"[^>]*>(.*?)</a>`)
	reDoubanWishDate    = regexp.MustCompile(`<span class="date">([^<]+)</span>`)
	reDoubanWishRate    = regexp.MustCompile(`rating(\d)-t`)
)

type doubanCenterRunner struct {
	mu         sync.Mutex
	refreshing bool
}

func (s *Server) doubanCenterHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if s != nil && s.store != nil {
		if core, err := s.store.GetCoreConfig(); err == nil && strings.TrimSpace(core.HTTPProxy) != "" {
			if pu, err := url.Parse(strings.TrimSpace(core.HTTPProxy)); err == nil && pu.Scheme != "" && pu.Host != "" {
				tr.Proxy = http.ProxyURL(pu)
			}
		}
	}
	return &http.Client{Timeout: 18 * time.Second, Transport: tr}
}

func (s *Server) doubanFetchURL(ctx context.Context, rawURL, accept, referer, ua, cookie string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	if ua == "" {
		ua = doubanDesktopUA
	}
	if referer == "" {
		referer = "https://movie.douban.com/"
	}
	if accept == "" {
		accept = "application/json, text/plain, */*"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", strings.TrimSpace(cookie))
	}
	resp, err := s.doubanCenterHTTPClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return body, resp.StatusCode, nil
}

func cleanDoubanText(s string) string {
	s = reDoubanHTMLTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func doubanItemKey(kind, doubanID, title string) string {
	if strings.TrimSpace(doubanID) != "" {
		return "db:" + strings.TrimSpace(doubanID)
	}
	return strings.ToLower(strings.TrimSpace(kind)) + ":" + strings.ToLower(strings.TrimSpace(title))
}

func appendDoubanLog(st *store.DoubanCenterState, level, msg string) {
	st.Logs = append([]store.DoubanLogEntry{{
		Time:    time.Now().Format("2006-01-02 15:04:05"),
		Level:   level,
		Message: msg,
	}}, st.Logs...)
	if len(st.Logs) > 200 {
		st.Logs = st.Logs[:200]
	}
}

func (s *Server) fetchDoubanSubjectsJSON(ctx context.Context, cfg store.DoubanChartConfig) ([]store.DoubanChartItem, error) {
	limit := cfg.Limit
	if limit <= 0 || limit > 60 {
		limit = 30
	}
	q := url.Values{}
	q.Set("type", cfg.Kind)
	q.Set("tag", cfg.Tag)
	q.Set("sort", "recommend")
	q.Set("page_limit", strconv.Itoa(limit))
	q.Set("page_start", "0")
	body, _, err := s.doubanFetchURL(ctx, "https://movie.douban.com/j/search_subjects?"+q.Encode(), "application/json, text/plain;q=0.9", "https://movie.douban.com/explore", "", "")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Subjects []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Rate  string `json:"rate"`
			Cover string `json:"cover"`
			URL   string `json:"url"`
		} `json:"subjects"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	items := make([]store.DoubanChartItem, 0, len(payload.Subjects))
	for i, it := range payload.Subjects {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		rate, _ := strconv.ParseFloat(strings.TrimSpace(it.Rate), 64)
		link := strings.TrimSpace(it.URL)
		if link == "" && it.ID != "" {
			link = "https://movie.douban.com/subject/" + it.ID + "/"
		}
		items = append(items, store.DoubanChartItem{
			ID:        strings.TrimSpace(it.ID),
			Title:     title,
			Kind:      cfg.Kind,
			Rank:      i + 1,
			Rate:      rate,
			Poster:    strings.TrimSpace(it.Cover),
			URL:       link,
			ChartKey:  cfg.Key,
			ChartName: cfg.Name,
		})
	}
	return items, nil
}

func (s *Server) fetchDoubanComingHTML(ctx context.Context, cfg store.DoubanChartConfig) ([]store.DoubanChartItem, error) {
	limit := cfg.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	body, _, err := s.doubanFetchURL(ctx, "https://movie.douban.com/cinema/later/", "text/html,application/xhtml+xml;q=0.9", "https://movie.douban.com/", "", "")
	if err != nil {
		return nil, err
	}
	blocks := reDoubanComingBlock.FindAllStringSubmatch(string(body), -1)
	items := make([]store.DoubanChartItem, 0, min(limit, len(blocks)))
	seen := map[string]bool{}
	for _, m := range blocks {
		if len(items) >= limit {
			break
		}
		seg := m[1]
		idM := reDoubanHrefSubj.FindStringSubmatch(seg)
		tM := reDoubanH3Title.FindStringSubmatch(seg)
		if len(idM) < 2 || len(tM) < 2 {
			continue
		}
		id := idM[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		title := cleanDoubanText(tM[1])
		if title == "" {
			continue
		}
		poster := ""
		if pM := reDoubanImgSrc.FindStringSubmatch(seg); len(pM) >= 2 {
			poster = strings.TrimSpace(pM[1])
		}
		want := 0
		if wM := reDoubanWantNum.FindStringSubmatch(seg); len(wM) >= 2 {
			want, _ = strconv.Atoi(wM[1])
		}
		items = append(items, store.DoubanChartItem{
			ID:        id,
			Title:     title,
			Kind:      "movie",
			Rank:      len(items) + 1,
			Want:      want,
			Poster:    poster,
			URL:       "https://movie.douban.com/subject/" + id + "/",
			ChartKey:  cfg.Key,
			ChartName: cfg.Name,
		})
	}
	return items, nil
}

func (s *Server) lookupDoubanSuggestPoster(ctx context.Context, title, subjectID string) string {
	q := url.Values{}
	q.Set("q", title)
	body, _, err := s.doubanFetchURL(ctx, "https://movie.douban.com/j/subject_suggest?"+q.Encode(), "application/json", "https://movie.douban.com/", "", "")
	if err != nil {
		return ""
	}
	var list []struct {
		ID  string `json:"id"`
		Img string `json:"img"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return ""
	}
	for _, it := range list {
		if it.ID == subjectID && strings.TrimSpace(it.Img) != "" {
			return strings.TrimSpace(it.Img)
		}
	}
	if len(list) > 0 && strings.TrimSpace(list[0].Img) != "" {
		return strings.TrimSpace(list[0].Img)
	}
	return ""
}

func (s *Server) fetchDoubanChartHTML(ctx context.Context, cfg store.DoubanChartConfig) ([]store.DoubanChartItem, error) {
	limit := cfg.Limit
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	body, _, err := s.doubanFetchURL(ctx, "https://movie.douban.com/chart", "text/html,application/xhtml+xml;q=0.9", "https://movie.douban.com/", "", "")
	if err != nil {
		return nil, err
	}
	htmlStr := string(body)
	target := htmlStr
	if box := reDoubanChartBox.FindStringSubmatch(htmlStr); len(box) >= 2 {
		target = box[1]
	}
	matches := reDoubanChartItem.FindAllStringSubmatch(target, -1)
	items := make([]store.DoubanChartItem, 0, min(limit, len(matches)))
	seen := map[string]bool{}
	for _, m := range matches {
		if len(items) >= limit {
			break
		}
		id := m[1]
		title := cleanDoubanText(m[2])
		if title == "" || seen[id] {
			continue
		}
		seen[id] = true
		items = append(items, store.DoubanChartItem{
			ID:        id,
			Title:     title,
			Kind:      "movie",
			Rank:      len(items) + 1,
			URL:       "https://movie.douban.com/subject/" + id + "/",
			ChartKey:  cfg.Key,
			ChartName: cfg.Name,
		})
	}
	// Enrich posters concurrently for weekly chart (at most 10 items)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range items {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			pCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			if img := s.lookupDoubanSuggestPoster(pCtx, items[idx].Title, items[idx].ID); img != "" {
				items[idx].Poster = img
			}
		}(i)
	}
	wg.Wait()
	return items, nil
}

func (s *Server) matchTMDBForDouban(ctx context.Context, title, kind string, year int) (tmdbID int, releaseDay string, matchedTitle string) {
	if s.orgSvc == nil || strings.TrimSpace(title) == "" {
		return 0, "", ""
	}
	if kind != "tv" {
		kind = "movie"
	}
	q := url.Values{}
	q.Set("query", strings.TrimSpace(title))
	q.Set("language", "zh-CN")
	if year > 1900 {
		if kind == "movie" {
			q.Set("year", strconv.Itoa(year))
		} else {
			q.Set("first_air_date_year", strconv.Itoa(year))
		}
	}
	var resp struct {
		Results []struct {
			ID           int     `json:"id"`
			Title        string  `json:"title"`
			Name         string  `json:"name"`
			ReleaseDate  string  `json:"release_date"`
			FirstAirDate string  `json:"first_air_date"`
			Popularity   float64 `json:"popularity"`
		} `json:"results"`
	}
	if err := s.orgSvc.ReadTMDB(ctx, "search/"+kind, q, &resp); err != nil || len(resp.Results) == 0 {
		// Retry without year if year filter yielded nothing
		if year > 1900 {
			q.Del("year")
			q.Del("first_air_date_year")
			_ = s.orgSvc.ReadTMDB(ctx, "search/"+kind, q, &resp)
		}
	}
	if len(resp.Results) == 0 {
		return 0, "", ""
	}
	normTarget := strings.ToLower(strings.TrimSpace(title))
	best := resp.Results[0]
	bestScore := -1.0
	for _, r := range resp.Results {
		candTitle := r.Title
		if candTitle == "" {
			candTitle = r.Name
		}
		sc := r.Popularity * 0.01
		if strings.ToLower(strings.TrimSpace(candTitle)) == normTarget {
			sc += 100
		} else if strings.Contains(strings.ToLower(candTitle), normTarget) {
			sc += 40
		}
		if sc > bestScore {
			bestScore = sc
			best = r
		}
	}
	d := best.ReleaseDate
	if d == "" {
		d = best.FirstAirDate
	}
	t := best.Title
	if t == "" {
		t = best.Name
	}
	return best.ID, d, t
}

func (s *Server) listExistingSYSubSet(ctx context.Context) (byTitle map[string]bool, byTMDB map[int]bool) {
	byTitle = map[string]bool{}
	byTMDB = map[int]bool{}
	subs, err := s.store.ListSYManagedSubscriptions(ctx)
	if err != nil {
		return byTitle, byTMDB
	}
	for _, sub := range subs {
		byTitle[strings.ToLower(strings.TrimSpace(sub.Title))] = true
		if sub.Details.TMDBID > 0 {
			byTMDB[sub.Details.TMDBID] = true
		}
	}
	return byTitle, byTMDB
}

func (s *Server) subscribeDoubanItem(ctx context.Context, st *store.DoubanCenterState, doubanID, title, kind string, year int, source string) (int64, int, bool, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, 0, false, errors.New("片名不能为空")
	}
	if kind != "tv" {
		kind = "movie"
	}
	byTitle, byTMDB := s.listExistingSYSubSet(ctx)
	if byTitle[strings.ToLower(title)] {
		return 0, 0, true, nil
	}
	tmdbID, releaseDay, _ := s.matchTMDBForDouban(ctx, title, kind, year)
	if tmdbID > 0 && byTMDB[tmdbID] {
		return 0, tmdbID, true, nil
	}
	day := releaseDay
	if _, err := time.Parse(syDayFormat, day); err != nil {
		day = time.Now().Format(syDayFormat)
	}
	defaultRule := ""
	if cfg, err := s.store.GetSYSettings(ctx); err == nil {
		defaultRule = strings.TrimSpace(cfg.DefaultRule)
	}
	sub := store.SYSubscription{
		Title: title,
		Kind:  kind,
		Day:   day,
	}
	details := &store.SYSubscriptionDetails{
		TMDBID: tmdbID,
		Rule:   defaultRule,
	}
	if kind == "tv" && tmdbID > 0 {
		details.Season = 1
	}
	ok, err := s.store.SaveSYSubscription(ctx, &sub, details)
	if err != nil || !ok {
		if err == nil {
			err = errors.New("保存订阅失败")
		}
		return 0, tmdbID, false, err
	}
	s.enqueueSYSubscriptionCheck(sub, *details)

	// Remove from observe queue if present
	key := doubanItemKey(kind, doubanID, title)
	filteredQ := make([]store.DoubanObserveItem, 0, len(st.Queue))
	for _, q := range st.Queue {
		if q.Key != key && !strings.EqualFold(q.Title, title) {
			filteredQ = append(filteredQ, q)
		}
	}
	st.Queue = filteredQ
	// Clear tombstone if user explicitly subscribed
	delete(st.NoResub, key)
	// Record history & stats
	now := time.Now()
	monthKey := now.Format("2006-01")
	st.History = append([]store.DoubanHistoryItem{{
		Time:     now.Format("2006-01-02 15:04:05"),
		DoubanID: doubanID,
		Title:    title,
		Kind:     kind,
		TMDBID:   tmdbID,
		Source:   source,
		SubID:    sub.ID,
		Month:    monthKey,
	}}, st.History...)
	if len(st.History) > 240 {
		st.History = st.History[:240]
	}
	st.Stats.TotalSubscribed++
	if st.Stats.MonthKey != monthKey {
		st.Stats.MonthKey = monthKey
		st.Stats.MonthSubscribed = 1
	} else {
		st.Stats.MonthSubscribed++
	}
	appendDoubanLog(st, "info", fmt.Sprintf("已订阅「%s」(%s, TMDB:%d, 来源:%s)", title, kind, tmdbID, source))
	return sub.ID, tmdbID, false, nil
}

func matchesDoubanBlacklist(title string, blacklist []string) bool {
	lt := strings.ToLower(strings.TrimSpace(title))
	for _, kw := range blacklist {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" && strings.Contains(lt, kw) {
			return true
		}
	}
	return false
}

func (s *Server) runDoubanCenterRefresh(ctx context.Context, trigger string) (store.DoubanCenterState, error) {
	s.doubanCenter.mu.Lock()
	if s.doubanCenter.refreshing {
		s.doubanCenter.mu.Unlock()
		return store.DoubanCenterState{}, errors.New("榜单正在刷新中，请稍候")
	}
	s.doubanCenter.refreshing = true
	s.doubanCenter.mu.Unlock()
	defer func() {
		s.doubanCenter.mu.Lock()
		s.doubanCenter.refreshing = false
		s.doubanCenter.mu.Unlock()
	}()

	st, err := s.store.GetDoubanCenterState(ctx)
	if err != nil {
		return st, err
	}
	byTitle, _ := s.listExistingSYSubSet(ctx)
	existingQueue := map[string]bool{}
	for _, q := range st.Queue {
		existingQueue[q.Key] = true
	}

	snapshots := make([]store.DoubanChartSnapshot, 0, len(st.Settings.Lists))
	totalItems := 0
	failedCharts := []string{}
	addedQueue := 0

	for _, cfg := range st.Settings.Lists {
		if !cfg.Enabled {
			continue
		}
		var items []store.DoubanChartItem
		var fetchErr error
		switch cfg.Source {
		case "subjects_json":
			items, fetchErr = s.fetchDoubanSubjectsJSON(ctx, cfg)
		case "coming_html":
			items, fetchErr = s.fetchDoubanComingHTML(ctx, cfg)
		case "chart_html":
			items, fetchErr = s.fetchDoubanChartHTML(ctx, cfg)
		default:
			fetchErr = fmt.Errorf("未知榜单来源 %q", cfg.Source)
		}
		snap := store.DoubanChartSnapshot{
			Key:      cfg.Key,
			Name:     cfg.Name,
			Subtitle: cfg.Subtitle,
			Source:   cfg.Source,
			Kind:     cfg.Kind,
			Items:    items,
		}
		if fetchErr != nil {
			snap.Error = fetchErr.Error()
			failedCharts = append(failedCharts, cfg.Name+"("+fetchErr.Error()+")")
			appendDoubanLog(&st, "warn", fmt.Sprintf("榜单「%s」抓取失败: %v", cfg.Name, fetchErr))
			// Keep previous snapshot items if available
			for _, prev := range st.Snapshot.Lists {
				if prev.Key == cfg.Key && len(prev.Items) > 0 {
					snap.Items = prev.Items
					break
				}
			}
		} else {
			totalItems += len(items)
			for _, it := range items {
				key := doubanItemKey(it.Kind, it.ID, it.Title)
				if matchesDoubanBlacklist(it.Title, st.Settings.Blacklist) {
					st.Stats.BlacklistHits++
					continue
				}
				if _, tomb := st.NoResub[key]; tomb {
					continue
				}
				if byTitle[strings.ToLower(it.Title)] || existingQueue[key] {
					continue
				}
				if st.Settings.MinRating > 0 && it.Rate > 0 && it.Rate < st.Settings.MinRating {
					continue
				}
				if st.Settings.MinYear > 0 && it.Year > 0 && it.Year < st.Settings.MinYear {
					continue
				}
				now := time.Now()
				due := now.Add(time.Duration(st.Settings.ObservePeriodHours) * time.Hour)
				st.Queue = append(st.Queue, store.DoubanObserveItem{
					Key:      key,
					DoubanID: it.ID,
					Title:    it.Title,
					Kind:     it.Kind,
					Rate:     it.Rate,
					Want:     it.Want,
					Year:     it.Year,
					Poster:   it.Poster,
					URL:      it.URL,
					Source:   cfg.Name,
					AddedAt:  now.Format("2006-01-02 15:04"),
					DueAt:    due.Format("2006-01-02 15:04"),
					Status:   "pending",
				})
				existingQueue[key] = true
				addedQueue++
			}
		}
		snapshots = append(snapshots, snap)
	}

	st.Snapshot = store.DoubanSnapshot{
		UpdatedAt: time.Now().Format("2006-01-02 15:04"),
		Lists:     snapshots,
	}

	// Process due items if AutoSubscribe is enabled
	autoSubCount := 0
	if st.Settings.AutoSubscribe && len(st.Queue) > 0 {
		nowStr := time.Now().Format("2006-01-02 15:04")
		dueItems := make([]store.DoubanObserveItem, 0)
		for _, q := range st.Queue {
			if q.Status == "pending" && q.DueAt <= nowStr {
				dueItems = append(dueItems, q)
			}
		}
		for _, q := range dueItems {
			if autoSubCount >= 10 {
				break
			}
			_, _, dup, subErr := s.subscribeDoubanItem(ctx, &st, q.DoubanID, q.Title, q.Kind, q.Year, "观察队列自动订阅")
			if subErr == nil && !dup {
				autoSubCount++
			}
		}
	}

	summary := fmt.Sprintf("[%s] 刷新完成：%d 个榜单 / %d 条，入观察队列 +%d", trigger, len(snapshots), totalItems, addedQueue)
	if autoSubCount > 0 {
		summary += fmt.Sprintf("，自动订阅 %d 条", autoSubCount)
	}
	if len(failedCharts) > 0 {
		summary += "，失败: " + strings.Join(failedCharts, "; ")
	}
	appendDoubanLog(&st, "info", summary)

	if err := s.store.SaveDoubanCenterState(ctx, st); err != nil {
		return st, err
	}
	return st, nil
}

func (s *Server) runDoubanWishSync(ctx context.Context) (store.DoubanCenterState, error) {
	st, err := s.store.GetDoubanCenterState(ctx)
	if err != nil {
		return st, err
	}
	cookie := strings.TrimSpace(st.Settings.ManualCookie)
	if cookie == "" {
		st.WishLastSync = time.Now().Format("2006-01-02 15:04")
		st.WishLastStatus = "未配置豆瓣 Cookie（需包含 dbcl2）"
		appendDoubanLog(&st, "warn", "同步想看跳过：尚未在「设置」中配置豆瓣 Cookie")
		_ = s.store.SaveDoubanCenterState(ctx, st)
		return st, errors.New(st.WishLastStatus)
	}
	uid := ""
	if m := reDoubanDBCL2UID.FindStringSubmatch(cookie); len(m) >= 2 {
		uid = m[1]
	}
	if uid == "" {
		st.WishLastSync = time.Now().Format("2006-01-02 15:04")
		st.WishLastStatus = "Cookie 中未找到 dbcl2 用户 ID"
		appendDoubanLog(&st, "warn", "同步想看失败：Cookie 缺少 dbcl2")
		_ = s.store.SaveDoubanCenterState(ctx, st)
		return st, errors.New(st.WishLastStatus)
	}

	byTitle, _ := s.listExistingSYSubSet(ctx)
	items := make([]store.DoubanWishItem, 0)
	seen := map[string]bool{}

	// Try mobile rexxar API first for movie & tv
	rexxarOK := false
	for _, typ := range []string{"movie", "tv"} {
		apiURL := fmt.Sprintf("https://m.douban.com/rexxar/api/v2/user/%s/interests?type=%s&status=mark&count=50&start=0", uid, typ)
		body, _, err := s.doubanFetchURL(ctx, apiURL, "application/json", "https://m.douban.com/mine/"+typ, syDoubanMobileUA, cookie)
		if err != nil {
			continue
		}
		var payload struct {
			Interests []struct {
				CreateTime string `json:"create_time"`
				Subject    struct {
					ID     string `json:"id"`
					Title  string `json:"title"`
					Type   string `json:"type"`
					Year   string `json:"year"`
					URL    string `json:"url"`
					Rating struct {
						Value float64 `json:"value"`
					} `json:"rating"`
					Pic struct {
						Normal string `json:"normal"`
						Large  string `json:"large"`
					} `json:"pic"`
				} `json:"subject"`
			} `json:"interests"`
		}
		if err := json.Unmarshal(body, &payload); err == nil {
			rexxarOK = true
			for _, it := range payload.Interests {
				id := strings.TrimSpace(it.Subject.ID)
				title := strings.TrimSpace(it.Subject.Title)
				if title == "" || (id != "" && seen[id]) {
					continue
				}
				if id != "" {
					seen[id] = true
				}
				kind := typ
				if it.Subject.Type == "tv" {
					kind = "tv"
				}
				yr, _ := strconv.Atoi(strings.TrimSpace(it.Subject.Year))
				poster := it.Subject.Pic.Normal
				if poster == "" {
					poster = it.Subject.Pic.Large
				}
				link := it.Subject.URL
				if link == "" && id != "" {
					link = "https://movie.douban.com/subject/" + id + "/"
				}
				items = append(items, store.DoubanWishItem{
					DoubanID:   id,
					Title:      title,
					Kind:       kind,
					Rate:       it.Subject.Rating.Value,
					Year:       yr,
					Poster:     poster,
					URL:        link,
					MarkedAt:   it.CreateTime,
					Subscribed: byTitle[strings.ToLower(title)],
				})
			}
		}
	}

	// Fallback to desktop HTML wish page if rexxar didn't work
	if !rexxarOK {
		wishURL := fmt.Sprintf("https://movie.douban.com/people/%s/wish?start=0&sort=time&rating=all&filter=all&mode=grid", uid)
		body, _, err := s.doubanFetchURL(ctx, wishURL, "text/html", "https://movie.douban.com/", doubanDesktopUA, cookie)
		if err != nil {
			st.WishLastSync = time.Now().Format("2006-01-02 15:04")
			st.WishLastStatus = "抓取想看失败: " + err.Error()
			appendDoubanLog(&st, "error", st.WishLastStatus)
			_ = s.store.SaveDoubanCenterState(ctx, st)
			return st, err
		}
		blocks := reDoubanWishItem.FindAllStringSubmatch(string(body), -1)
		for _, b := range blocks {
			seg := b[1]
			tm := reDoubanWishTitle.FindStringSubmatch(seg)
			if len(tm) < 3 {
				continue
			}
			id := tm[1]
			if seen[id] {
				continue
			}
			seen[id] = true
			rawTitle := cleanDoubanText(tm[2])
			if idx := strings.Index(rawTitle, " / "); idx > 0 {
				rawTitle = strings.TrimSpace(rawTitle[:idx])
			}
			poster := ""
			if pm := reDoubanImgSrc.FindStringSubmatch(seg); len(pm) >= 2 {
				poster = pm[1]
			}
			marked := ""
			if dm := reDoubanWishDate.FindStringSubmatch(seg); len(dm) >= 2 {
				marked = strings.TrimSpace(dm[1])
			}
			var rate float64
			if rm := reDoubanWishRate.FindStringSubmatch(seg); len(rm) >= 2 {
				r, _ := strconv.Atoi(rm[1])
				rate = float64(r * 2)
			}
			items = append(items, store.DoubanWishItem{
				DoubanID:   id,
				Title:      rawTitle,
				Kind:       "movie",
				Rate:       rate,
				Poster:     poster,
				URL:        "https://movie.douban.com/subject/" + id + "/",
				MarkedAt:   marked,
				Subscribed: byTitle[strings.ToLower(rawTitle)],
			})
		}
	}

	st.Wish = items
	st.WishLastSync = time.Now().Format("2006-01-02 15:04")
	st.WishLastStatus = fmt.Sprintf("同步成功，共 %d 条想看", len(items))
	appendDoubanLog(&st, "info", st.WishLastStatus)
	if err := s.store.SaveDoubanCenterState(ctx, st); err != nil {
		return st, err
	}
	return st, nil
}

func (s *Server) decorateDoubanCenterView(ctx context.Context, st store.DoubanCenterState) map[string]any {
	byTitle, _ := s.listExistingSYSubSet(ctx)
	queueMap := map[string]string{}
	dueCount := 0
	nowStr := time.Now().Format("2006-01-02 15:04")
	for _, q := range st.Queue {
		queueMap[q.Key] = q.Status
		if q.DueAt <= nowStr {
			dueCount++
		}
	}
	totalChartItems := 0
	for i := range st.Snapshot.Lists {
		for j := range st.Snapshot.Lists[i].Items {
			it := &st.Snapshot.Lists[i].Items[j]
			totalChartItems++
			key := doubanItemKey(it.Kind, it.ID, it.Title)
			if byTitle[strings.ToLower(it.Title)] {
				it.Status = "subscribed"
			} else if _, tomb := st.NoResub[key]; tomb {
				it.Status = "tombstone"
			} else if qst, ok := queueMap[key]; ok {
				if qst == "needs_review" {
					it.Status = "needs_review"
				} else {
					it.Status = "observing"
				}
			} else if matchesDoubanBlacklist(it.Title, st.Settings.Blacklist) {
				it.Status = "blacklisted"
			} else {
				it.Status = ""
			}
		}
	}
	for i := range st.Wish {
		st.Wish[i].Subscribed = byTitle[strings.ToLower(st.Wish[i].Title)]
	}
	// Mask cookie in response
	st.Settings.HasCookie = strings.TrimSpace(st.Settings.ManualCookie) != ""
	st.Settings.ManualCookie = ""

	tombstones := make([]store.DoubanTombstone, 0, len(st.NoResub))
	for _, v := range st.NoResub {
		tombstones = append(tombstones, v)
	}

	return map[string]any{
		"settings":         st.Settings,
		"snapshot":         st.Snapshot,
		"queue":            st.Queue,
		"wish":             st.Wish,
		"wish_last_sync":   st.WishLastSync,
		"wish_last_status": st.WishLastStatus,
		"history":          st.History,
		"logs":             st.Logs,
		"stats":            st.Stats,
		"tombstones":       tombstones,
		"summary": map[string]any{
			"chart_items":    totalChartItems,
			"chart_count":    len(st.Snapshot.Lists),
			"queue_count":    len(st.Queue),
			"due_count":      dueCount,
			"wish_count":     len(st.Wish),
			"no_resub_count": len(st.NoResub),
		},
	}
}

func (s *Server) handleDoubanCenterState(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetDoubanCenterState(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) handleDoubanCenterRefresh(w http.ResponseWriter, r *http.Request) {
	st, err := s.runDoubanCenterRefresh(r.Context(), "手动刷新")
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) handleDoubanCenterWishSync(w http.ResponseWriter, r *http.Request) {
	st, err := s.runDoubanWishSync(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": err.Error(),
			"state": s.decorateDoubanCenterView(r.Context(), st),
		})
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) handleDoubanCenterSubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DoubanID string `json:"douban_id"`
		Title    string `json:"title"`
		Kind     string `json:"kind"`
		Year     int    `json:"year"`
		Source   string `json:"source"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数无效"})
		return
	}
	if strings.TrimSpace(req.Source) == "" {
		req.Source = "豆瓣榜单"
	}
	st, err := s.store.GetDoubanCenterState(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	subID, tmdbID, dup, err := s.subscribeDoubanItem(r.Context(), &st, req.DoubanID, req.Title, req.Kind, req.Year, req.Source)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.SaveDoubanCenterState(r.Context(), st); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sub_id":    subID,
		"tmdb_id":   tmdbID,
		"duplicate": dup,
		"state":     s.decorateDoubanCenterView(r.Context(), st),
	})
}

func (s *Server) handleDoubanCenterObserveRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key        string `json:"key"`
		AddNoResub bool   `json:"add_no_resub"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数无效"})
		return
	}
	st, err := s.store.GetDoubanCenterState(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	var removed *store.DoubanObserveItem
	next := make([]store.DoubanObserveItem, 0, len(st.Queue))
	for _, q := range st.Queue {
		if q.Key == req.Key {
			cp := q
			removed = &cp
			continue
		}
		next = append(next, q)
	}
	st.Queue = next
	if removed != nil && req.AddNoResub {
		st.NoResub[removed.Key] = store.DoubanTombstone{
			Key:       removed.Key,
			DoubanID:  removed.DoubanID,
			Title:     removed.Title,
			Kind:      removed.Kind,
			RemovedAt: time.Now().Format("2006-01-02 15:04"),
			Reason:    "从观察队列忽略",
		}
		appendDoubanLog(&st, "info", fmt.Sprintf("已移除并加入不重订：「%s」", removed.Title))
	} else if removed != nil {
		appendDoubanLog(&st, "info", fmt.Sprintf("已从观察队列移除：「%s」", removed.Title))
	}
	if err := s.store.SaveDoubanCenterState(r.Context(), st); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) handleDoubanCenterBlacklist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action  string `json:"action"` // "add" | "remove"
		Keyword string `json:"keyword"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数无效"})
		return
	}
	kw := strings.TrimSpace(req.Keyword)
	if kw == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "关键词不能为空"})
		return
	}
	st, err := s.store.GetDoubanCenterState(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if req.Action == "remove" {
		next := make([]string, 0, len(st.Settings.Blacklist))
		for _, item := range st.Settings.Blacklist {
			if !strings.EqualFold(item, kw) {
				next = append(next, item)
			}
		}
		st.Settings.Blacklist = next
		appendDoubanLog(&st, "info", "已移除黑名单关键词："+kw)
	} else {
		exists := false
		for _, item := range st.Settings.Blacklist {
			if strings.EqualFold(item, kw) {
				exists = true
				break
			}
		}
		if !exists {
			st.Settings.Blacklist = append(st.Settings.Blacklist, kw)
			appendDoubanLog(&st, "info", "已添加黑名单关键词："+kw)
		}
	}
	if err := s.store.SaveDoubanCenterState(r.Context(), st); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) handleDoubanCenterNoResubClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"` // empty = clear all
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	st, err := s.store.GetDoubanCenterState(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if strings.TrimSpace(req.Key) == "" {
		n := len(st.NoResub)
		st.NoResub = map[string]store.DoubanTombstone{}
		appendDoubanLog(&st, "info", fmt.Sprintf("已清空 %d 条「已删除不重订」记录", n))
	} else {
		if t, ok := st.NoResub[req.Key]; ok {
			delete(st.NoResub, req.Key)
			appendDoubanLog(&st, "info", fmt.Sprintf("已解除不重订限制：「%s」", t.Title))
		}
	}
	if err := s.store.SaveDoubanCenterState(r.Context(), st); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) handleDoubanCenterSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AutoRefresh          bool                      `json:"auto_refresh"`
		RefreshIntervalHours int                       `json:"refresh_interval_hours"`
		WishSyncEnabled      bool                      `json:"wish_sync_enabled"`
		ManualCookie         string                    `json:"manual_cookie"`
		ClearCookie          bool                      `json:"clear_cookie"`
		ObservePeriodHours   int                       `json:"observe_period_hours"`
		AutoSubscribe        bool                      `json:"auto_subscribe"`
		MinRating            float64                   `json:"min_rating"`
		MinYear              int                       `json:"min_year"`
		Regions              []string                  `json:"regions"`
		Lists                []store.DoubanChartConfig `json:"lists"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无法解析设置参数"})
		return
	}
	st, err := s.store.GetDoubanCenterState(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	st.Settings.AutoRefresh = req.AutoRefresh
	if req.RefreshIntervalHours > 0 {
		st.Settings.RefreshIntervalHours = req.RefreshIntervalHours
	}
	st.Settings.WishSyncEnabled = req.WishSyncEnabled
	if req.ClearCookie {
		st.Settings.ManualCookie = ""
	} else if strings.TrimSpace(req.ManualCookie) != "" {
		st.Settings.ManualCookie = strings.TrimSpace(req.ManualCookie)
	}
	if req.ObservePeriodHours >= 0 {
		st.Settings.ObservePeriodHours = req.ObservePeriodHours
	}
	st.Settings.AutoSubscribe = req.AutoSubscribe
	if req.MinRating >= 0 && req.MinRating <= 10 {
		st.Settings.MinRating = req.MinRating
	}
	if req.MinYear >= 0 {
		st.Settings.MinYear = req.MinYear
	}
	if req.Regions != nil {
		st.Settings.Regions = req.Regions
	}
	if len(req.Lists) > 0 {
		st.Settings.Lists = req.Lists
	}
	appendDoubanLog(&st, "info", "已更新豆瓣中心设置")
	if err := s.store.SaveDoubanCenterState(r.Context(), st); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.decorateDoubanCenterView(r.Context(), st))
}

func (s *Server) recordDoubanTombstoneOnSubDelete(ctx context.Context, title, kind string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	st, err := s.store.GetDoubanCenterState(ctx)
	if err != nil {
		return
	}
	doubanID := ""
	for _, h := range st.History {
		if strings.EqualFold(h.Title, title) {
			doubanID = h.DoubanID
			break
		}
	}
	if doubanID == "" {
		// Also check current snapshot
		for _, l := range st.Snapshot.Lists {
			for _, it := range l.Items {
				if strings.EqualFold(it.Title, title) {
					doubanID = it.ID
					break
				}
			}
		}
	}
	if doubanID == "" {
		return
	}
	key := doubanItemKey(kind, doubanID, title)
	st.NoResub[key] = store.DoubanTombstone{
		Key:       key,
		DoubanID:  doubanID,
		Title:     title,
		Kind:      kind,
		RemovedAt: time.Now().Format("2006-01-02 15:04"),
		Reason:    "已删除订阅，自动订阅跳过",
	}
	_ = s.store.SaveDoubanCenterState(ctx, st)
}

func (s *Server) startDoubanCenterScheduler(appCtx context.Context) {
	if appCtx == nil {
		appCtx = context.Background()
	}
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-appCtx.Done():
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(appCtx, 2*time.Minute)
				st, err := s.store.GetDoubanCenterState(ctx)
				if err == nil && st.Settings.AutoRefresh {
					needRefresh := st.Snapshot.UpdatedAt == ""
					if !needRefresh {
						if t, err := time.ParseInLocation("2006-01-02 15:04", st.Snapshot.UpdatedAt, time.Local); err == nil {
							if time.Since(t) >= time.Duration(st.Settings.RefreshIntervalHours)*time.Hour {
								needRefresh = true
							}
						}
					}
					if needRefresh {
						_, _ = s.runDoubanCenterRefresh(ctx, "定时刷新")
					}
					if st.Settings.WishSyncEnabled && strings.TrimSpace(st.Settings.ManualCookie) != "" {
						_, _ = s.runDoubanWishSync(ctx)
					}
				}
				cancel()
			}
		}
	}()
}
