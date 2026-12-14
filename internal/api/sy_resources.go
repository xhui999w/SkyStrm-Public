package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

var syChannelID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{2,63}$`)

var syProviderAliases = map[string]string{
	"115": "115", "115pan": "115", "p115": "115",
	"123": "123", "123pan": "123",
	"aliyun": "aliyun", "quark": "quark", "tianyi": "tianyi", "cloud189": "tianyi",
	"guangya": "guangya", "guangyao": "guangya",
}

var syProviderHosts = map[string][]string{
	"115": {"115.com", "115cdn.com", "anxia.com"}, "123": {"123pan.com", "123684.com", "123865.com"},
	"aliyun": {"aliyundrive.com", "alipan.com"}, "quark": {"quark.cn"}, "tianyi": {"cloud.189.cn"},
	"guangya": {"gyg.la", "guangya.cn"},
}

func syProblem(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decodeSY(w http.ResponseWriter, r *http.Request, target any, limit int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if err := decoder.Decode(target); err != nil {
		return errors.New("请求内容无效")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("请求内容无效")
	}
	return nil
}

func syHTTPURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	return u, err == nil && len(raw) <= 2000 && u.Hostname() != "" &&
		u.User == nil && (u.Scheme == "https" || u.Scheme == "http")
}

func syLinkProvider(raw string) string {
	u, ok := syHTTPURL(raw)
	if !ok || u.Scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for provider, domains := range syProviderHosts {
		for _, domain := range domains {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return provider
			}
		}
	}
	return ""
}

func syValid115ShareURL(value string) bool {
	code, _ := syncengine.ParseShareLink(value)
	return syLinkProvider(value) == "115" && code != ""
}

func validateSYSubscriptionDetails(details *store.SYSubscriptionDetails) error {
	if details == nil {
		return nil
	}
	details.PublishURL = ""
	if details.TMDBID < 0 || (details.Poster != "" && !syPosterPath.MatchString(details.Poster)) || len(details.ChannelIDs) > 20 ||
		len(details.Include) > 420 || len(details.Exclude) > 420 || len(details.Rule) > 180 {
		return errors.New("订阅配置无效")
	}
	if _, ok := syProviderHosts[details.Provider]; details.Provider != "" && !ok {
		return errors.New("请选择有效的网盘")
	}
	if details.SourceURL != "" {
		if syIsOfflineURL(details.SourceURL) {
			if details.Provider != "115" {
				return errors.New("磁力 / ED2K 离线订阅仅支持 115 网盘")
			}
		} else {
			if details.Provider == "" || syLinkProvider(details.SourceURL) != details.Provider {
				return errors.New("订阅链接与所选网盘不匹配")
			}
			if details.Provider == "115" && !syValid115ShareURL(details.SourceURL) {
				return errors.New("请输入可识别的 115 分享链接，或 magnet / ed2k 离线链接")
			}
		}
	}
	if details.AutoSave && (details.Provider != "115" || (details.SourceURL == "" && details.Rule == "" && details.Include == "")) {
		return errors.New("115 自动转存需要已有分享链接、订阅规则或必含关键词")
	}
	if details.TargetCID != "" && !syDigits.MatchString(details.TargetCID) {
		return errors.New("转存目录 CID 必须为数字")
	}
	for _, id := range details.ChannelIDs {
		if !syChannelID.MatchString(id) {
			return errors.New("频道 ID 无效")
		}
	}
	details.PTSiteIDs = sanitizeInt64Slice(details.PTSiteIDs, 100)
	return nil
}

func (s *Server) handleSYSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	saved, err := s.store.GetSYSettings(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	if r.Method == http.MethodPut {
		var input store.SYSettings
		if err := decodeSY(w, r, &input, 524288); err != nil {
			syProblem(w, http.StatusBadRequest, err)
			return
		}
		input.SearchURL = strings.TrimSpace(input.SearchURL)
		input.Cron = strings.TrimSpace(input.Cron)
		if input.SearchURL != "" {
			u, ok := syHTTPURL(input.SearchURL)
			if !ok || u.RawQuery != "" || u.Fragment != "" {
				syProblem(w, http.StatusBadRequest, errors.New("请输入有效的搜索服务地址"))
				return
			}
		}
		if input.Cron != "" {
			if _, err := syncengine.ParseCron(input.Cron); err != nil {
				syProblem(w, http.StatusBadRequest, err)
				return
			}
		}
		if input.SearchToken == "" && input.SearchURL == saved.SearchURL {
			input.SearchToken = saved.SearchToken
		}
		input.OfflineTargetCID = strings.TrimSpace(input.OfflineTargetCID)
		input.OfflineTargetPath = strings.TrimSpace(input.OfflineTargetPath)
		if input.OfflineTargetCID != "" && !syDigits.MatchString(input.OfflineTargetCID) {
			syProblem(w, http.StatusBadRequest, errors.New("离线下载默认目录 CID 必须为数字"))
			return
		}
		if utf8.RuneCountInString(input.OfflineTargetPath) > 500 {
			syProblem(w, http.StatusBadRequest, errors.New("离线下载目录路径过长"))
			return
		}
		if len(input.SearchToken) > 4096 || strings.ContainsAny(input.SearchToken, "\r\n") || len(input.Channels) > 100 || len(input.Rules) > 50 {
			syProblem(w, http.StatusBadRequest, errors.New("配置内容过长"))
			return
		}
		seen := map[string]bool{}
		for i := range input.Channels {
			c := &input.Channels[i]
			c.ID = strings.TrimPrefix(strings.TrimSpace(c.ID), "@")
			c.Name = strings.TrimSpace(c.Name)
			_, providerOK := syProviderHosts[c.Provider]
			key := c.Provider + "|" + strings.ToLower(c.ID)
			if !syChannelID.MatchString(c.ID) || !providerOK || utf8.RuneCountInString(c.Name) > 80 || seen[key] {
				syProblem(w, http.StatusBadRequest, errors.New("频道不合法或重复"))
				return
			}
			seen[key] = true
		}
		seen = map[string]bool{}
		for i := range input.Rules {
			rule := &input.Rules[i]
			if err := validateAndNormalizeSYRule(rule); err != nil {
				syProblem(w, http.StatusBadRequest, err)
				return
			}
			if seen[rule.Name] {
				syProblem(w, http.StatusBadRequest, errors.New("规则名称重复"))
				return
			}
			seen[rule.Name] = true
		}
		if err := validateAndNormalizeSYStrategy(&input); err != nil {
			syProblem(w, http.StatusBadRequest, err)
			return
		}
		if input.DefaultRule != "" && !seen[input.DefaultRule] {
			input.DefaultRule = ""
		}
		if input.MovieDefaultRule != "" && !seen[input.MovieDefaultRule] {
			input.MovieDefaultRule = ""
		}
		if input.TVDefaultRule != "" && !seen[input.TVDefaultRule] {
			input.TVDefaultRule = ""
		}
		for provider, limit := range input.Limits {
			if _, ok := syProviderHosts[provider]; !ok || limit < 1 || limit > 20 {
				syProblem(w, http.StatusBadRequest, errors.New("每个频道的结果数应为 1 到 20"))
				return
			}
		}
		if err := s.store.SaveSYSettings(ctx, input); err != nil {
			writeErr(w, err)
			return
		}
		saved = input
	}
	hasToken := saved.SearchToken != ""
	saved.SearchToken = ""
	writeJSON(w, http.StatusOK, struct {
		store.SYSettings
		HasToken bool `json:"has_token"`
	}{
		SYSettings: saved,
		HasToken:   hasToken,
	})
}

type syResource struct {
	URL          string   `json:"url"`
	Password     string   `json:"password"`
	Source       string   `json:"source"`
	Note         string   `json:"note"`
	Datetime     string   `json:"datetime"`
	Provider     string   `json:"provider"`
	Images       []string `json:"images"`
	Slug         string   `json:"slug,omitempty"`
	UnlockPoints int      `json:"unlock_points,omitempty"`
	Unlocked     bool     `json:"unlocked,omitempty"`
	PTSiteID     int64    `json:"pt_site_id,omitempty"`
	PTSiteName   string   `json:"pt_site_name,omitempty"`
	PTSizeBytes  int64    `json:"pt_size_bytes,omitempty"`
	PTSizeText   string   `json:"pt_size_text,omitempty"`
	PTSeeders      int      `json:"pt_seeders,omitempty"`
	PTLeechers     int      `json:"pt_leechers,omitempty"`
	PTPromo        string   `json:"pt_promo,omitempty"`
	PTPromoRemain  string   `json:"pt_promo_remain,omitempty"`
	PTPromoEndTime string   `json:"pt_promo_end_time,omitempty"`
	PTDetailsURL   string   `json:"pt_details_url,omitempty"`
}

func (s *Server) handleSYResources(w http.ResponseWriter, r *http.Request) {
	keyword := strings.TrimSpace(r.URL.Query().Get("q"))
	provider := r.URL.Query().Get("provider")
	channel := r.URL.Query().Get("channel")
	if utf8.RuneCountInString(keyword) > 120 || (provider != "" && syProviderHosts[provider] == nil) {
		syProblem(w, http.StatusBadRequest, errors.New("请输入有效的影视名称与网盘类型"))
		return
	}
	settings, err := s.store.GetSYSettings(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	var channels []string
	for _, item := range settings.Channels {
		if item.Active && (provider == "" || provider == item.Provider) && (channel == "" || channel == item.ID) {
			channels = append(channels, item.ID)
		}
	}
	if channel != "" && len(channels) == 0 {
		syProblem(w, http.StatusBadRequest, errors.New("请选择已启用的频道"))
		return
	}
	ptSiteIDs := parseCommaInt64s(r.URL.Query().Get("pt_site_ids"))
	skipPT := r.URL.Query().Get("skip_pt") == "1" || r.URL.Query().Get("skip_pt") == "true"
	ptOnlyFree := r.URL.Query().Get("pt_only_free") == "1" || r.URL.Query().Get("pt_only_free") == "true"
	ptReady := !skipPT && s.ptSvc != nil && channel == "" && keyword != "" && (provider == "" || provider == "115")
	if keyword == "" && len(channels) == 0 && !ptReady {
		syProblem(w, http.StatusBadRequest, errors.New("请先在「频道」中添加并启用公开频道，或配置自定义搜索服务 / PT 站点"))
		return
	}

	refresh := r.URL.Query().Get("refresh") == "true"

	// Run PT site search concurrently so it adds no serial latency to cloud search
	ptDone := make(chan []syResource, 1)
	if ptReady {
		go func() {
			ptRes, _ := s.ptSvc.SearchSelected(r.Context(), keyword, ptSiteIDs, ptOnlyFree)
			conv := make([]syResource, 0, len(ptRes))
			for _, pr := range ptRes {
				note := pr.Title
				if pr.Subtitle != "" {
					note += "\n" + pr.Subtitle
				}
				meta := make([]string, 0, 3)
				if pr.Promo != "" {
					meta = append(meta, "["+pr.Promo+"]")
				}
				if pr.SizeText != "" {
					meta = append(meta, pr.SizeText)
				}
				if pr.Seeders > 0 || pr.Leechers > 0 {
					meta = append(meta, "做种 "+strconv.Itoa(pr.Seeders)+" / 下载 "+strconv.Itoa(pr.Leechers))
				}
				if len(meta) > 0 {
					note += "\n" + strings.Join(meta, " · ")
				}
				conv = append(conv, syResource{
					URL:          pr.DownloadURL,
					Source:       "pt:" + pr.SiteName,
					Note:         note,
					Datetime:     pr.PublishTime,
					Provider:     "pt",
					Unlocked:     true,
					PTSiteID:     pr.SiteID,
					PTSiteName:   pr.SiteName,
					PTSizeBytes:  pr.SizeBytes,
					PTSizeText:   pr.SizeText,
					PTSeeders:    pr.Seeders,
					PTLeechers:   pr.Leechers,
					PTPromo:      pr.Promo,
					PTDetailsURL: pr.DetailsURL,
				})
			}
			ptDone <- conv
		}()
	} else {
		ptDone <- nil
	}

	ptItems := <-ptDone

	var items []syResource
	if len(channels) > 0 || settings.SearchURL != "" {
		items, err = s.searchSYResources(r.Context(), settings, keyword, provider, channels, refresh)
		if err != nil {
			if len(ptItems) > 0 {
				items = nil
			} else {
				syProblem(w, http.StatusBadGateway, err)
				return
			}
		}
	}

	merged := make([]syResource, 0, len(ptItems)+len(items))
	seenURL := make(map[string]bool, len(ptItems)+len(items))
	appendUnique := func(src []syResource) {
		for _, it := range src {
			key := strings.TrimSpace(it.URL)
			if key != "" && seenURL[key] {
				continue
			}
			if key != "" {
				seenURL[key] = true
			}
			merged = append(merged, it)
		}
	}
	appendUnique(ptItems)
	appendUnique(items)
	writeJSON(w, http.StatusOK, merged)
}

func (s *Server) searchSYResources(ctx context.Context, settings store.SYSettings, keyword, provider string, channels []string, refresh bool) ([]syResource, error) {
	base := settings.SearchURL
	if base == "" && s != nil && s.store != nil {
		if bot, err := s.store.GetBotConfig(); err == nil {
			base = bot.SearchAPIURL
		}
	}
	u, ok := syHTTPURL(base)
	// When PanSou is not configured (or browsing latest channel feed with empty keyword),
	// directly scrape the user's configured public Telegram channels!
	if !ok || strings.TrimSpace(keyword) == "" {
		hasChannels := len(channels) > 0
		if !hasChannels {
			for _, ch := range settings.Channels {
				if ch.Active && (provider == "" || ch.Provider == provider) {
					hasChannels = true
					break
				}
			}
		}
		if hasChannels {
			return s.searchSYTelegramChannels(ctx, settings, keyword, provider, channels, refresh)
		}
		if !ok {
			return nil, errors.New("请先在「搜索 → 频道」中添加并启用 Telegram 频道，或在订阅配置中填写 PanSou 兼容服务地址")
		}
		return nil, errors.New("请输入有效的影视名称")
	}
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/api/search") {
		u.Path = strings.TrimRight(u.Path, "/") + "/api/search"
	}
	q := url.Values{"kw": {keyword}, "res": {"merge"}}
	if len(channels) > 0 {
		q.Set("src", "tg")
		q.Set("channels", strings.Join(channels, ","))
	}
	if refresh {
		q.Set("refresh", "true")
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("搜索服务地址无效")
	}
	if settings.SearchToken != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(settings.SearchToken, "Bearer "))
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接搜索服务")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("搜索服务返回 HTTP " + strconv.Itoa(resp.StatusCode))
	}
	type groupResponse struct {
		Groups map[string][]syResource `json:"merged_by_type"`
	}
	var response struct {
		groupResponse
		Code int           `json:"code"`
		Data groupResponse `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(&response); err != nil {
		return nil, errors.New("无法读取搜索服务结果")
	}
	if response.Code != 0 && response.Code != 200 {
		return nil, errors.New("搜索服务返回错误")
	}
	items := make([]syResource, 0)
	seen := map[string]bool{}
	counts := map[string]int{}
	groups := response.Groups
	if response.Data.Groups != nil {
		groups = response.Data.Groups
	}
	for typeName, results := range groups {
		key := syProviderAliases[typeName]
		if key == "" || (provider != "" && provider != key) {
			continue
		}
		limit := settings.Limits[key]
		if limit < 1 {
			limit = 5
		}
		for _, item := range results {
			if syLinkProvider(item.URL) != key || seen[item.URL] {
				continue
			}
			group := key + "|" + item.Source
			if counts[group] >= limit {
				continue
			}
			counts[group]++
			seen[item.URL] = true
			item.Provider = key
			item.Images = syResourcePoster(item.Images)
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Datetime != items[j].Datetime {
			return items[i].Datetime > items[j].Datetime
		}
		return items[i].URL < items[j].URL
	})
	return items[:min(200, len(items))], nil
}

func syResourcePoster(images []string) []string {
	const tmdbImageBase = "https://image.tmdb.org/t/p/"
	for _, image := range images {
		tmdbPath, ok := strings.CutPrefix(image, tmdbImageBase)
		if !ok {
			continue
		}
		size, poster, ok := strings.Cut(tmdbPath, "/")
		if !ok || size == "" || !syPosterPath.MatchString("/"+poster) {
			continue
		}
		return []string{tmdbImageBase + "w342/" + poster}
	}
	return nil
}

func syKeywordMatch(value, include, exclude string) bool {
	ok, _ := syKeywordMatchExplain(value, include, exclude)
	return ok
}

func (s *Server) runSYSubscription(ctx context.Context, settings store.SYSettings, subscription store.SYManagedSubscription) (items []syResource, runErr error) {
	defer func() {
		message := ""
		if runErr != nil {
			message = runErr.Error()
		}
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.store.SetSYSearchError(persist, subscription.ID, message); err != nil && s.log != nil {
			s.log.Warn("skymedia", "订阅 #%d 写入搜索结果失败", subscription.ID)
		}
	}()
	details := subscription.Details
	eff := resolveSYEffectiveStrategy(settings, details, subscription.Kind)
	var results []syResource
	if details.SourceURL != "" {
		results = []syResource{{URL: details.SourceURL, Provider: details.Provider, Note: subscription.Title, Source: "订阅链接"}}
	} else {
		var selectedChannels []string
		for _, channel := range settings.Channels {
			if !channel.Active || channel.Provider != details.Provider {
				continue
			}
			for _, id := range details.ChannelIDs {
				if id == channel.ID {
					selectedChannels = append(selectedChannels, id)
				}
			}
		}
		if len(details.ChannelIDs) > 0 && len(selectedChannels) == 0 {
			return nil, errors.New("订阅选择的频道均未启用")
		}

		// Run PT search concurrently when enabled by rule / global subscription strategy
		ptDone := make(chan []syResource, 1)
		if eff.PTEnabled && s.ptSvc != nil && len(details.ChannelIDs) == 0 {
			go func() {
				// If non-free fallback whitelist is configured, fetch all torrents so evaluateSYResources
				// can enforce free > minHours first and fall back to whitelisted sites (e.g. 示例站点A > 馒头).
				onlyFreeFetch := eff.OnlyFree && len(eff.PTNonFreeSiteIDs) == 0
				ptRes, _ := s.ptSvc.SearchSelected(ctx, subscription.Title, eff.PTSiteIDs, onlyFreeFetch)
				conv := make([]syResource, 0, len(ptRes))
				for _, pr := range ptRes {
					note := pr.Title
					if pr.Subtitle != "" {
						note += "\n" + pr.Subtitle
					}
					meta := make([]string, 0, 3)
					if pr.Promo != "" {
						meta = append(meta, "["+pr.Promo+"]")
					}
					if pr.SizeText != "" {
						meta = append(meta, pr.SizeText)
					}
					if pr.Seeders > 0 || pr.Leechers > 0 {
						meta = append(meta, "做种 "+strconv.Itoa(pr.Seeders)+" / 下载 "+strconv.Itoa(pr.Leechers))
					}
					if len(meta) > 0 {
						note += "\n" + strings.Join(meta, " · ")
					}
					conv = append(conv, syResource{
						URL:          pr.DownloadURL,
						Source:       "pt:" + pr.SiteName,
						Note:         note,
						Datetime:     pr.PublishTime,
						Provider:     "pt",
						Unlocked:     true,
						PTSiteID:     pr.SiteID,
						PTSiteName:   pr.SiteName,
						PTSizeBytes:  pr.SizeBytes,
						PTSizeText:   pr.SizeText,
						PTSeeders:      pr.Seeders,
						PTLeechers:     pr.Leechers,
						PTPromo:        pr.Promo,
						PTPromoRemain:  pr.PromoRemain,
						PTPromoEndTime: pr.PromoEndTime,
						PTDetailsURL:   pr.DetailsURL,
					})
				}
				ptDone <- conv
			}()
		} else {
			ptDone <- nil
		}

		var tgRes []syResource
		var tgErr error
		if eff.allowCloudSource("tg") || len(details.ChannelIDs) > 0 {
			tgRes, tgErr = s.searchSYResources(ctx, settings, subscription.Title, details.Provider, selectedChannels, false)
		}
		ptRes := <-ptDone

		if tgErr != nil {
			if len(ptRes) > 0 {
				tgRes = nil
			} else if !eff.PTEnabled {
				return nil, tgErr
			}
		}
		combined := make([]syResource, 0, len(ptRes)+len(tgRes))
		combined = append(combined, ptRes...)
		combined = append(combined, tgRes...)
		results = combined
	}
	selected := filterAndRankSYResources(results, eff, details)
	if err := s.store.UpdateSYSubscriptionCheck(ctx, subscription.ID, len(selected)); err != nil {
		return nil, err
	}
	return selected, nil
}

func (s *Server) handleRunSYSubscription(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	item, err := s.findSYSubscription(ctx, r.PathValue("id"))
	if err != nil {
		syProblem(w, http.StatusNotFound, err)
		return
	}
	settings, err := s.store.GetSYSettings(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	results, err := s.runSYSubscription(ctx, settings, item)
	if err != nil {
		syProblem(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) enqueueSYSubscriptionCheck(item store.SYSubscription, details store.SYSubscriptionDetails) {
	if s.appCtx == nil {
		return
	}
	settings, err := s.store.GetSYSettings(s.appCtx)
	if err != nil || (details.Season == 0 && (!settings.SearchOnAdd || details.Provider == "")) {
		return
	}
	go func() {
		sub := store.SYManagedSubscription{SYSubscription: item, Details: details}
		if details.Season > 0 {
			if !settings.SearchOnAdd {
				if _, err := s.refreshSYSeason(s.appCtx, sub, time.Now()); err != nil {
					s.log.Warn("skymedia", "订阅 #%d 刷新分集排期失败: %v", sub.ID, err)
				}
			} else if full, err := s.store.GetFullSyncConfig(); err == nil {
				s.runSYSeasonCheck(s.appCtx, settings, sub, full.LocalDir)
			}
			return
		}
		s.runSYAutomatedCheck(s.appCtx, settings, sub, nil)
	}()
}

func (s *Server) StartSYSubscriptionScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		var lastMinute time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				minute := now.Truncate(time.Minute)
				if minute.Equal(lastMinute) {
					continue
				}
				settings, err := s.store.GetSYSettings(ctx)
				if err != nil || settings.Cron == "" {
					continue
				}
				schedule, err := syncengine.ParseCron(settings.Cron)
				if err != nil || !schedule.Match(now) {
					continue
				}
				lastMinute = minute
				s.runSYScheduledSearches(ctx, settings)
			}
		}
	}()
}

func (s *Server) runSYScheduledSearches(ctx context.Context, settings store.SYSettings) {
	items, err := s.store.ListSYManagedSubscriptions(ctx)
	if err != nil {
		s.log.Warn("skymedia", "读取订阅失败: %v", err)
		return
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		s.log.Warn("skymedia", "读取媒体库配置失败: %v", err)
		return
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		if item.Details.Season > 0 {
			s.runSYSeasonCheck(ctx, settings, item, full.LocalDir)
			continue
		}
		if item.Details.Provider == "" {
			continue
		}
		skipLib := settings.SkipInLibrary == nil || *settings.SkipInLibrary
		if skipLib {
			ready, err := s.syInLibrary(ctx, full.LocalDir, item.Kind, item.Details.TMDBID, item.Title, item.Episode)
			if err != nil {
				s.log.Warn("skymedia", "检查订阅 #%d 入库失败: %v", item.ID, err)
				continue
			}
			if ready && (item.Kind == "movie" || item.Episode != "") {
				continue
			}
		}
		s.runSYAutomatedCheck(ctx, settings, item, nil)
	}
}

func (s *Server) runSYAutomatedCheck(ctx context.Context, settings store.SYSettings, item store.SYManagedSubscription, missingEpisodes map[int]bool) {
	results, err := s.runSYSubscription(ctx, settings, item)
	if err != nil {
		s.log.Warn("skymedia", "订阅 #%d 搜索失败: %v", item.ID, err)
		return
	}
	if err := s.trySYAutoTransfer(ctx, item, results, missingEpisodes); err != nil {
		s.log.Warn("skymedia", "订阅 #%d 自动转存失败: %v", item.ID, err)
	}
}
