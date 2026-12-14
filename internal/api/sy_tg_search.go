package api

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"skystrm/internal/store"
)

var (
	reTGMsgWrap   = regexp.MustCompile(`(?s)<div class="tgme_widget_message_wrap[^>]*>`)
	reTGDataPost  = regexp.MustCompile(`data-post="([^"]+)"`)
	reTGDatetime  = regexp.MustCompile(`<time[^>]+datetime="([^"]+)"`)
	reTGMsgText   = regexp.MustCompile(`(?s)<div class="tgme_widget_message_text[^"]*"[^>]*>(.*?)</div>`)
	reTGHref      = regexp.MustCompile(`href="([^"]+)"`)
	reTGPlainURL  = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)
	reTGEd2k      = regexp.MustCompile(`ed2k://\|file\|[^\s<>"']+`)
	reTGMagnet    = regexp.MustCompile(`magnet:\?xt=urn:btih:[A-Za-z0-9]+[^\s<>"']*`)
	reTGBlockTag  = regexp.MustCompile(`(?i)<\s*(?:br\s*/?|/p|/div|/blockquote|/li)\s*>`)
	reTGAnyTag    = regexp.MustCompile(`<[^>]+>`)
	reTGPassword  = regexp.MustCompile(`(?:提取码|访问码|密码|口令)[：:\s]*([A-Za-z0-9]{4,8})`)
	reTGQueryPass = regexp.MustCompile(`(?i)[?&](?:password|pwd|code)=([A-Za-z0-9]{4,8})`)
)

type tgCacheEntry struct {
	items     []syResource
	expiresAt time.Time
}

var (
	syTGCacheMu sync.RWMutex
	syTGCache   = map[string]tgCacheEntry{}
	syTGWebBase = "https://t.me/s/" // overridable in tests
)

func (s *Server) syTGHTTPClient() *http.Client {
	proxyStr := ""
	if s != nil && s.store != nil {
		if core, err := s.store.GetCoreConfig(); err == nil && strings.TrimSpace(core.HTTPProxy) != "" {
			proxyStr = strings.TrimSpace(core.HTTPProxy)
		}
		if proxyStr == "" {
			if bot, err := s.store.GetBotConfig(); err == nil && strings.TrimSpace(bot.TGProxyURL) != "" {
				proxyStr = strings.TrimSpace(bot.TGProxyURL)
			}
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if proxyStr != "" {
		if pu, err := url.Parse(proxyStr); err == nil && pu.Scheme != "" && pu.Host != "" {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: tr,
	}
}

func (s *Server) searchSYTelegramChannels(ctx context.Context, settings store.SYSettings, keyword, provider string, channelIDs []string, refresh bool) ([]syResource, error) {
	// Resolve active channel metadata
	type chSpec struct {
		id       string
		provider string
	}
	allowed := map[string]bool{}
	for _, id := range channelIDs {
		allowed[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(id), "@"))] = true
	}
	var targets []chSpec
	for _, ch := range settings.Channels {
		if !ch.Active {
			continue
		}
		if provider != "" && ch.Provider != provider {
			continue
		}
		if len(allowed) > 0 && !allowed[strings.ToLower(ch.ID)] {
			continue
		}
		targets = append(targets, chSpec{id: ch.ID, provider: ch.Provider})
	}
	// If caller passed explicit channelIDs not found in settings.Channels (e.g. tests), still support them
	if len(targets) == 0 && len(channelIDs) > 0 {
		for _, id := range channelIDs {
			clean := strings.TrimPrefix(strings.TrimSpace(id), "@")
			if clean != "" {
				p := provider
				if p == "" {
					p = "115"
				}
				targets = append(targets, chSpec{id: clean, provider: p})
			}
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("请先在「搜索 → 频道」中添加并启用 Telegram 频道")
	}

	client := s.syTGHTTPClient()
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var all []syResource
	var firstErr error
	succeeded := 0

	for _, target := range targets {
		wg.Add(1)
		go func(ch chSpec) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			limit := settings.Limits[ch.provider]
			if keyword == "" {
				if limit < 16 {
					limit = 16
				}
			} else if limit < 1 {
				limit = 10
			}

			items, err := fetchTGChannelMessages(ctx, client, ch.id, ch.provider, keyword, limit, refresh)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			succeeded++
			all = append(all, items...)
		}(target)
	}
	wg.Wait()

	if succeeded == 0 && firstErr != nil {
		return nil, errors.New("无法连接 Telegram 公开频道，请确认「核心配置 → 网络代理」可访问 t.me")
	}

	// Filter by provider if explicitly requested (keep direct provider links + channel fallback items)
	seen := map[string]bool{}
	out := make([]syResource, 0, len(all))
	for _, item := range all {
		if provider != "" && item.Provider != provider {
			continue
		}
		dedupKey := item.URL + "|" + item.Source
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		out = append(out, item)
	}

	sort.SliceStable(out, func(i, j int) bool {
		di := syResourceDirectScore(out[i].URL)
		dj := syResourceDirectScore(out[j].URL)
		if di != dj {
			return di > dj
		}
		if out[i].Datetime != out[j].Datetime {
			return out[i].Datetime > out[j].Datetime
		}
		return out[i].URL < out[j].URL
	})
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

func syResourceDirectScore(rawURL string) int {
	if syValid115ShareURL(rawURL) {
		return 3
	}
	lu := strings.ToLower(strings.TrimSpace(rawURL))
	if strings.HasPrefix(lu, "ed2k://") || strings.HasPrefix(lu, "magnet:?") || syLinkProvider(rawURL) != "" {
		return 2
	}
	if strings.Contains(lu, "api.example.com/") || strings.Contains(lu, "telegra.ph/") {
		return 1
	}
	return 0
}

func fetchTGChannelMessages(ctx context.Context, client *http.Client, channelID, providerHint, keyword string, limit int, refresh bool) ([]syResource, error) {
	cacheKey := strings.ToLower(channelID) + "|" + providerHint + "|" + strings.ToLower(strings.TrimSpace(keyword))
	if !refresh {
		syTGCacheMu.RLock()
		if entry, ok := syTGCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			syTGCacheMu.RUnlock()
			return entry.items, nil
		}
		syTGCacheMu.RUnlock()
	}

	targetURL := strings.TrimRight(syTGWebBase, "/") + "/" + url.PathEscape(channelID)
	if kw := strings.TrimSpace(keyword); kw != "" {
		targetURL += "?q=" + url.QueryEscape(kw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("telegram http " + resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	items := parseTGChannelHTML(channelID, providerHint, string(raw), limit)

	syTGCacheMu.Lock()
	if len(syTGCache) > 200 {
		now := time.Now()
		for k, v := range syTGCache {
			if now.After(v.expiresAt) {
				delete(syTGCache, k)
			}
		}
	}
	syTGCache[cacheKey] = tgCacheEntry{items: items, expiresAt: time.Now().Add(5 * time.Minute)}
	syTGCacheMu.Unlock()

	return items, nil
}

func parseTGChannelHTML(channelID, providerHint, rawHTML string, limit int) []syResource {
	locs := reTGMsgWrap.FindAllStringIndex(rawHTML, -1)
	if len(locs) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 16
	}
	// Iterate newest first (bottom of t.me/s page is newest)
	results := make([]syResource, 0, min(limit, len(locs)))
	seenURL := map[string]bool{}
	for idx := len(locs) - 1; idx >= 0 && len(results) < limit; idx-- {
		start := locs[idx][0]
		end := len(rawHTML)
		if idx+1 < len(locs) {
			end = locs[idx+1][0]
		}
		block := rawHTML[start:end]

		note := ""
		if m := reTGMsgText.FindStringSubmatch(block); len(m) == 2 {
			note = cleanTGHTMLText(m[1])
		}
		if note == "" {
			continue
		}

		dt := ""
		if m := reTGDatetime.FindStringSubmatch(block); len(m) == 2 {
			dt = strings.TrimSpace(m[1])
		}
		postURL := ""
		if m := reTGDataPost.FindStringSubmatch(block); len(m) == 2 {
			postURL = "https://t.me/" + strings.TrimLeft(strings.TrimSpace(m[1]), "/")
		}

		// Collect all candidate URLs from hrefs and plain text
		var candidates []string
		for _, m := range reTGHref.FindAllStringSubmatch(block, -1) {
			if len(m) == 2 {
				candidates = append(candidates, html.UnescapeString(strings.TrimSpace(m[1])))
			}
		}
		for _, u := range reTGPlainURL.FindAllString(note, -1) {
			candidates = append(candidates, strings.TrimRight(u, ".,;!?)]】）\"'"))
		}

		// 1. Prefer direct cloud share links (115 / 123 / quark / aliyun / tianyi / guangya)
		foundDirect := false
		for _, rawURL := range candidates {
			prov := syLinkProvider(rawURL)
			if prov == "" {
				continue
			}
			if prov == "115" && !syValid115ShareURL(rawURL) {
				continue
			}
			if seenURL[rawURL] {
				continue
			}
			seenURL[rawURL] = true
			pwd := extractTGPassword(rawURL, note)
			results = append(results, syResource{
				URL:      rawURL,
				Password: pwd,
				Source:   "tg:" + channelID,
				Note:     note,
				Datetime: dt,
				Provider: prov,
			})
			foundDirect = true
			if len(results) >= limit {
				break
			}
		}
		if foundDirect {
			continue
		}

		// 2. Fallback for channels posting ed2k/magnet or resource pages (e.g. api.example.com/resource, telegra.ph) or TG post
		fallbackURL := ""
		if m := reTGEd2k.FindString(note); m != "" {
			fallbackURL = m
		} else if m := reTGMagnet.FindString(note); m != "" {
			fallbackURL = m
		} else {
			for _, rawURL := range candidates {
				lu := strings.ToLower(rawURL)
				if strings.Contains(lu, "api.example.com/resource/") || strings.Contains(lu, "telegra.ph/") {
					fallbackURL = rawURL
					break
				}
			}
		}
		if fallbackURL == "" {
			fallbackURL = postURL
		}
		if fallbackURL == "" || seenURL[fallbackURL] {
			continue
		}
		seenURL[fallbackURL] = true
		prov := providerHint
		if prov == "" {
			prov = "115"
		}
		results = append(results, syResource{
			URL:      fallbackURL,
			Source:   "tg:" + channelID,
			Note:     note,
			Datetime: dt,
			Provider: prov,
		})
	}
	return results
}

func cleanTGHTMLText(raw string) string {
	s := reTGBlockTag.ReplaceAllString(raw, "\n")
	s = reTGAnyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func extractTGPassword(rawURL, note string) string {
	if m := reTGQueryPass.FindStringSubmatch(rawURL); len(m) == 2 {
		return m[1]
	}
	if m := reTGPassword.FindStringSubmatch(note); len(m) == 2 {
		return m[1]
	}
	return ""
}
