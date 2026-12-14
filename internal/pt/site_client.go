package pt

import (
	"bytes"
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
	"time"

	"skystrm/internal/model"
)

const defaultBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// SearchResult represents a single torrent search hit from a configured PT site.
type SearchResult struct {
	SiteID      int64  `json:"site_id"`
	SiteName    string `json:"site_name"`
	SiteDomain  string `json:"site_domain"`
	TorrentID   string `json:"torrent_id"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	SizeBytes   int64  `json:"size_bytes"`
	SizeText    string `json:"size_text"`
	Seeders      int    `json:"seeders"`
	Leechers     int    `json:"leechers"`
	Promo        string `json:"promo"` // "Free" | "2xFree" | "50%" | "30%" | "2x" | ""
	PromoRemain  string `json:"promo_remain,omitempty"`
	PromoEndTime string `json:"promo_end_time,omitempty"`
	DownloadURL  string `json:"download_url"`
	DetailsURL  string `json:"details_url"`
	PublishTime string `json:"publish_time"`
}

func newSiteHTTPClient(useProxy bool, proxyURL string, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
	}
	if useProxy && strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			// Preserve Cookie & User-Agent across same-site redirects (e.g. hdsky.me <-> www.hdsky.me)
			if len(via) > 0 && req.URL != nil && via[0].URL != nil {
				h1 := strings.ToLower(strings.TrimPrefix(req.URL.Hostname(), "www."))
				h0 := strings.ToLower(strings.TrimPrefix(via[0].URL.Hostname(), "www."))
				if h1 == h0 || strings.HasSuffix(h1, "."+h0) || strings.HasSuffix(h0, "."+h1) {
					if ck := via[0].Header.Get("Cookie"); ck != "" && req.Header.Get("Cookie") == "" {
						req.Header.Set("Cookie", ck)
					}
					if ua := via[0].Header.Get("User-Agent"); ua != "" && req.Header.Get("User-Agent") == "" {
						req.Header.Set("User-Agent", ua)
					}
				}
			}
			return nil
		},
	}
}

func siteUA(site *model.PTSite) string {
	if site != nil && strings.TrimSpace(site.UserAgent) != "" {
		return strings.TrimSpace(site.UserAgent)
	}
	return defaultBrowserUA
}

func mteamAPIBase(site *model.PTSite) string {
	base := strings.TrimRight(strings.TrimSpace(site.BaseURL), "/")
	if u, err := url.Parse(base); err == nil && u.Hostname() != "" {
		host := strings.ToLower(u.Hostname())
		if strings.HasPrefix(host, "api.") {
			return base
		}
		if strings.Contains(host, "m-team.io") {
			return "https://api.m-team.io"
		}
	}
	return "https://api.m-team.cc"
}

// CheckinSite runs daily check-in (or API profile verification for M-Team) against a single PT site.
// Returned status is one of: "ok", "already", "skipped", "failed".
func CheckinSite(ctx context.Context, site *model.PTSite, globalProxyURL string) (status, message string, err error) {
	if site == nil {
		return "failed", "站点不存在", errors.New("nil site")
	}
	cli := newSiteHTTPClient(site.UseProxy, globalProxyURL, 25*time.Second)

	if strings.EqualFold(site.SiteType, "mteam") {
		if strings.TrimSpace(site.APIKey) == "" {
			return "failed", "M-Team 需要填写 x-api-key", errors.New("missing m-team api key")
		}
		apiBase := mteamAPIBase(site)
		req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/api/member/profile", nil)
		if rerr != nil {
			return "failed", rerr.Error(), rerr
		}
		req.Header.Set("x-api-key", strings.TrimSpace(site.APIKey))
		req.Header.Set("User-Agent", siteUA(site))
		req.Header.Set("Accept", "application/json")
		resp, derr := cli.Do(req)
		if derr != nil {
			return "failed", fmt.Sprintf("请求失败: %v", derr), derr
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		var out struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Data    struct {
				Username    string `json:"username"`
				MemberCount struct {
					Bonus string `json:"bonus"`
				} `json:"memberCount"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &out) == nil && (out.Code == "0" || strings.EqualFold(out.Message, "SUCCESS")) {
			msg := fmt.Sprintf("M-Team 免签到 · 凭证有效（%s", out.Data.Username)
			if out.Data.MemberCount.Bonus != "" {
				msg += "，魔力 " + out.Data.MemberCount.Bonus
			}
			msg += "）"
			return "already", msg, nil
		}
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "failed", "M-Team 验证失败: " + msg, errors.New(msg)
	}

	if strings.TrimSpace(site.Cookie) == "" {
		return "failed", "站点未配置 Cookie（可用 CookieCloud 一键同步）", errors.New("missing site cookie")
	}
	checkinPath := strings.TrimSpace(site.CheckinPath)
	if checkinPath == "" {
		checkinPath = "/attendance.php"
	}
	targetURL := resolveSiteURL(site.BaseURL, checkinPath)

	method := http.MethodGet
	var reqBody io.Reader
	if strings.Contains(strings.ToLower(checkinPath), "showup.php") {
		method = http.MethodPost
		form := url.Values{"action": {"show"}}
		reqBody = strings.NewReader(form.Encode())
	}

	req, rerr := http.NewRequestWithContext(ctx, method, targetURL, reqBody)
	if rerr != nil {
		return "failed", rerr.Error(), rerr
	}
	req.Header.Set("Cookie", strings.TrimSpace(site.Cookie))
	req.Header.Set("User-Agent", siteUA(site))
	req.Header.Set("Referer", strings.TrimRight(site.BaseURL, "/")+"/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, derr := cli.Do(req)
	if derr != nil {
		return "failed", fmt.Sprintf("请求站点失败: %v", derr), derr
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	st, msg := ParseNexusPHPCheckinResponse(resp.StatusCode, finalURL, string(raw))
	if st == "failed" {
		return st, msg, errors.New(msg)
	}
	return st, msg, nil
}

var (
	reScriptBlock = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	reStyleBlock  = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`)
	reHTMLTag     = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`\s+`)
)

// ParseNexusPHPCheckinResponse classifies HTML/JSON check-in responses from mainstream NexusPHP sites.
func ParseNexusPHPCheckinResponse(statusCode int, finalURL, body string) (status, message string) {
	lowerURL := strings.ToLower(finalURL)
	if strings.Contains(lowerURL, "login.php") || strings.Contains(lowerURL, "takelogin.php") {
		return "failed", "Cookie 已失效，被重定向到登录页"
	}
	if statusCode == http.StatusForbidden || statusCode == http.StatusServiceUnavailable {
		if strings.Contains(strings.ToLower(body), "cloudflare") || strings.Contains(strings.ToLower(body), "cf-browser-verification") {
			return "failed", fmt.Sprintf("触发 Cloudflare 防护 (HTTP %d)，请更新 Cookie 或开启代理", statusCode)
		}
		return "failed", fmt.Sprintf("站点拒绝访问 (HTTP %d)", statusCode)
	}
	if statusCode >= 400 {
		return "failed", fmt.Sprintf("站点返回 HTTP %d", statusCode)
	}

	trimmed := strings.TrimSpace(body)
	// Handle JSON AJAX check-in responses (e.g. PTerClub attendance-ajax.php)
	if strings.HasPrefix(trimmed, "{") {
		var js map[string]any
		if json.Unmarshal([]byte(trimmed), &js) == nil {
			msg := strings.TrimSpace(fmt.Sprintf("%v", js["message"]))
			if msg == "<nil>" || msg == "" {
				msg = strings.TrimSpace(fmt.Sprintf("%v", js["msg"]))
			}
			if msg == "<nil>" {
				msg = trimmed
			}
			low := strings.ToLower(msg)
			if strings.Contains(low, "已经") || strings.Contains(low, "重复") || strings.Contains(low, "already") {
				return "already", truncateText(stripHTML(msg), 120)
			}
			if statusVal, ok := js["status"]; ok {
				sval := strings.TrimSpace(fmt.Sprintf("%v", statusVal))
				if sval == "1" || sval == "true" || sval == "ok" {
					return "ok", truncateText(stripHTML(msg), 120)
				}
			}
			if strings.Contains(low, "成功") || strings.Contains(low, "签到") || strings.Contains(low, "获得") {
				return "ok", truncateText(stripHTML(msg), 120)
			}
		}
	}

	plain := stripHTML(body)
	lowPlain := strings.ToLower(plain)

	if (strings.Contains(lowPlain, "用户名") && strings.Contains(lowPlain, "密码") && strings.Contains(lowPlain, "登录")) ||
		strings.Contains(lowPlain, "you are not logged in") ||
		strings.Contains(lowPlain, "未登录") {
		return "failed", "Cookie 已失效或未登录"
	}

	alreadyKeys := []string{
		"已经签到", "已签到", "重复签到", "今日已签", "今天已经签到", "already attended", "already signed", "请勿重复",
	}
	for _, k := range alreadyKeys {
		if strings.Contains(lowPlain, k) {
			return "already", extractCheckinSnippet(plain, k, "今日已签到")
		}
	}

	okKeys := []string{
		"签到成功", "连续签到", "这是您的第", "获得魔力", "魔力值", "奖励", "签到排名", "attendance successful", "signed in",
	}
	for _, k := range okKeys {
		if strings.Contains(lowPlain, k) {
			return "ok", extractCheckinSnippet(plain, k, "签到成功")
		}
	}

	return "ok", "已访问签到页（HTTP 200）"
}

func extractCheckinSnippet(plain, keyword, fallback string) string {
	idx := strings.Index(strings.ToLower(plain), strings.ToLower(keyword))
	if idx < 0 {
		return fallback
	}
	runes := []rune(plain)
	// Map byte index roughly to rune index
	rIdx := len([]rune(plain[:idx]))
	start := rIdx - 12
	if start < 0 {
		start = 0
	}
	end := rIdx + 68
	if end > len(runes) {
		end = len(runes)
	}
	return strings.TrimSpace(string(runes[start:end]))
}

// SearchSite queries a single PT site by keyword and returns parsed torrent results.
func SearchSite(ctx context.Context, site *model.PTSite, keyword, globalProxyURL string) ([]SearchResult, error) {
	keyword = strings.TrimSpace(keyword)
	if site == nil || keyword == "" {
		return nil, nil
	}
	cli := newSiteHTTPClient(site.UseProxy, globalProxyURL, 15*time.Second)

	if strings.EqualFold(site.SiteType, "mteam") {
		return searchMTeamSite(ctx, cli, site, keyword)
	}
	return searchNexusPHPSite(ctx, cli, site, keyword)
}

func searchMTeamSite(ctx context.Context, cli *http.Client, site *model.PTSite, keyword string) ([]SearchResult, error) {
	if strings.TrimSpace(site.APIKey) == "" {
		return nil, errors.New("M-Team 未配置 x-api-key")
	}
	apiBase := mteamAPIBase(site)
	payload := map[string]any{
		"mode":       "normal",
		"keyword":    keyword,
		"pageNumber": 1,
		"pageSize":   25,
	}
	if site.OnlyFree {
		payload["discount"] = "FREE"
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/api/torrent/search", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-api-key", strings.TrimSpace(site.APIKey))
	req.Header.Set("User-Agent", siteUA(site))

	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("M-Team 搜索返回 HTTP %d", resp.StatusCode)
	}
	return ParseMTeamSearchJSON(site, raw)
}

// ParseMTeamSearchJSON parses M-Team v2 /api/torrent/search JSON payload.
func ParseMTeamSearchJSON(site *model.PTSite, raw []byte) ([]SearchResult, error) {
	var resp struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Data []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				SmallDescr  string `json:"smallDescr"`
				Size        string `json:"size"`
				CreatedDate string `json:"createdDate"`
				Status      struct {
					Seeders         string `json:"seeders"`
					Leechers        string `json:"leechers"`
					Discount        string `json:"discount"`
					DiscountEndTime string `json:"discountEndTime"`
				} `json:"status"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if resp.Code != "" && resp.Code != "0" {
		return nil, fmt.Errorf("M-Team 错误: %s", resp.Message)
	}
	out := make([]SearchResult, 0, len(resp.Data.Data))
	base := strings.TrimRight(site.BaseURL, "/")
	for _, it := range resp.Data.Data {
		if strings.TrimSpace(it.ID) == "" || strings.TrimSpace(it.Name) == "" {
			continue
		}
		sz, _ := strconv.ParseInt(strings.TrimSpace(it.Size), 10, 64)
		seeders, _ := strconv.Atoi(strings.TrimSpace(it.Status.Seeders))
		leechers, _ := strconv.Atoi(strings.TrimSpace(it.Status.Leechers))
		promo := mapMTeamDiscount(it.Status.Discount)
		promoEnd := strings.TrimSpace(it.Status.DiscountEndTime)
		promoRemain := ""
		if promo != "" {
			if promoEnd != "" {
				promoRemain = formatPromoRemainFromEnd(promoEnd)
			} else {
				promoRemain = "永久"
			}
		}
		out = append(out, SearchResult{
			SiteID:       site.ID,
			SiteName:     site.Name,
			SiteDomain:   site.Domain,
			TorrentID:    it.ID,
			Title:        strings.TrimSpace(it.Name),
			Subtitle:     strings.TrimSpace(it.SmallDescr),
			SizeBytes:    sz,
			SizeText:     FormatBytes(sz),
			Seeders:      seeders,
			Leechers:     leechers,
			Promo:        promo,
			PromoRemain:  promoRemain,
			PromoEndTime: promoEnd,
			DownloadURL:  "mteam://" + it.ID,
			DetailsURL:   base + "/detail/" + it.ID,
			PublishTime:  strings.TrimSpace(it.CreatedDate),
		})
	}
	return out, nil
}

func mapMTeamDiscount(d string) string {
	switch strings.ToUpper(strings.TrimSpace(d)) {
	case "FREE":
		return "Free"
	case "_2X_FREE":
		return "2xFree"
	case "PERCENT_50":
		return "50%"
	case "PERCENT_30":
		return "30%"
	case "_2X":
		return "2x"
	case "_2X_PERCENT_50":
		return "2x50%"
	default:
		return ""
	}
}

func searchNexusPHPSite(ctx context.Context, cli *http.Client, site *model.PTSite, keyword string) ([]SearchResult, error) {
	if strings.TrimSpace(site.Cookie) == "" {
		return nil, errors.New("站点未配置 Cookie")
	}
	searchPath := strings.TrimSpace(site.SearchPath)
	if searchPath == "" {
		searchPath = "/torrents.php"
	}
	rawURL := resolveSiteURL(site.BaseURL, searchPath)
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if strings.Contains(strings.ToLower(u.Path), "browse.php") {
		q.Set("search_field", keyword)
	} else {
		q.Set("search", keyword)
		q.Set("search_area", "0")
		q.Set("incldead", "1")
		if site.OnlyFree {
			q.Set("spstate", "2")
		}
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", strings.TrimSpace(site.Cookie))
	req.Header.Set("User-Agent", siteUA(site))
	req.Header.Set("Referer", strings.TrimRight(site.BaseURL, "/")+"/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Upgrade-Insecure-Requests", "1")

	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("搜索返回 HTTP %d", resp.StatusCode)
	}
	if resp.Request != nil && resp.Request.URL != nil && strings.Contains(strings.ToLower(resp.Request.URL.Path), "login") {
		return nil, errors.New("Cookie 已失效，需重新同步")
	}
	return ParseNexusPHPSearchHTML(site, string(raw)), nil
}

var (
	reTorrentsTableStart = regexp.MustCompile(`(?is)<table[^>]*class="[^"]*\btorrents\b[^"]*"[^>]*>`)
	reTableCell          = regexp.MustCompile(`(?is)<td\b[^>]*>(.*?)</td>`)
	reDownloadHref       = regexp.MustCompile(`(?i)href=["']((?:https?://[^"']*/|\./|/)?download\.php\?[^"']*)["']`)
	reDetailsAnchor      = regexp.MustCompile(`(?is)<a\b([^>]*href=["']((?:https?://[^"']*/|\./|/)?details\.php\?[^"']*)["'][^>]*)>(.*?)</a>`)
	reAttrTitle          = regexp.MustCompile(`(?i)\btitle=["']([^"']+)["']`)
	reTorrentIDParam     = regexp.MustCompile(`(?i)(?:^|[?&])id=(\d+)`)
	reSizeText           = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(TB|TiB|GB|GiB|MB|MiB|KB|KiB)`)
	reSeedersLink        = regexp.MustCompile(`(?is)#seeders[^>]*>(.*?)</a>`)
	reLeechersLink       = regexp.MustCompile(`(?is)#leechers[^>]*>(.*?)</a>`)
	reDateTimeText       = regexp.MustCompile(`20\d{2}-\d{2}-\d{2}[\sT]\d{2}:\d{2}(?::\d{2})?`)
	reBrSplit            = regexp.MustCompile(`(?i)<br\s*/?>`)
	reTableTagToken      = regexp.MustCompile(`(?i)</?table\b[^>]*>`)
	reTrTagToken         = regexp.MustCompile(`(?i)</?tr\b[^>]*>`)
)

// extractBalancedTable extracts the inner HTML of the first balanced <table> starting after openTagEnd.
func extractBalancedTable(doc string, openTagEnd int) string {
	rest := doc[openTagEnd:]
	locs := reTableTagToken.FindAllStringIndex(rest, -1)
	depth := 1
	for _, loc := range locs {
		tok := strings.ToLower(rest[loc[0]:loc[1]])
		if strings.HasPrefix(tok, "</table") {
			depth--
			if depth == 0 {
				return rest[:loc[0]]
			}
		} else {
			depth++
		}
	}
	return rest
}

// extractTopLevelTRs extracts top-level <tr>...</tr> inner HTML blocks, safely ignoring nested <table><tr>...</tr></table>.
func extractTopLevelTRs(tableInner string) []string {
	locs := reTrTagToken.FindAllStringIndex(tableInner, -1)
	var rows []string
	depth := 0
	start := -1
	for _, loc := range locs {
		tok := strings.ToLower(tableInner[loc[0]:loc[1]])
		if strings.HasPrefix(tok, "</tr") {
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					rows = append(rows, tableInner[start:loc[0]])
					start = -1
				}
			}
		} else {
			if depth == 0 {
				start = loc[1]
			}
			depth++
		}
	}
	return rows
}

// ParseNexusPHPSearchHTML extracts torrent listings from a standard NexusPHP torrents.php HTML page.
func ParseNexusPHPSearchHTML(site *model.PTSite, htmlDoc string) []SearchResult {
	scope := htmlDoc
	if loc := reTorrentsTableStart.FindStringIndex(htmlDoc); loc != nil {
		scope = extractBalancedTable(htmlDoc, loc[1])
	}
	rows := extractTopLevelTRs(scope)
	if len(rows) == 0 {
		return nil
	}
	out := make([]SearchResult, 0, 25)
	seen := make(map[string]bool)
	for _, rowHTML := range rows {
		dlMatch := reDownloadHref.FindStringSubmatch(rowHTML)
		detMatch := reDetailsAnchor.FindStringSubmatch(rowHTML)
		if len(detMatch) < 4 && len(dlMatch) < 2 {
			continue
		}
		var detailsPath, title, torrentID string
		if len(detMatch) >= 4 {
			attrs := detMatch[1]
			detailsPath = html.UnescapeString(detMatch[2])
			if tm := reAttrTitle.FindStringSubmatch(attrs); len(tm) > 1 {
				title = strings.TrimSpace(html.UnescapeString(tm[1]))
			}
			if title == "" {
				title = strings.TrimSpace(stripHTML(detMatch[3]))
			}
			if idm := reTorrentIDParam.FindStringSubmatch(detailsPath); len(idm) > 1 {
				torrentID = idm[1]
			}
		}
		var dlPath string
		if len(dlMatch) >= 2 {
			dlPath = html.UnescapeString(dlMatch[1])
			if torrentID == "" {
				if idm := reTorrentIDParam.FindStringSubmatch(dlPath); len(idm) > 1 {
					torrentID = idm[1]
				}
			}
		} else if torrentID != "" {
			dlPath = "download.php?id=" + torrentID
		}
		if title == "" || dlPath == "" {
			continue
		}
		if torrentID != "" && seen[torrentID] {
			continue
		}
		if torrentID != "" {
			seen[torrentID] = true
		}

		// Extract subtitle (typically appears after <br/> inside the embedded torrentname cell)
		subtitle := extractNexusPHPSubtitle(rowHTML, title)

		// Extract promo tags & remaining time
		promo := detectNexusPHPPromo(rowHTML)
		promoRemain, promoEnd := extractNexusPHPPromoRemain(rowHTML, promo)

		// Extract size, seeders, leechers, publish time
		var sizeBytes int64
		var sizeText string
		var seeders, leechers int
		var pubTime string

		if sm := reSeedersLink.FindStringSubmatch(rowHTML); len(sm) > 1 {
			seeders = parseLeadingInt(stripHTML(sm[1]))
		}
		if lm := reLeechersLink.FindStringSubmatch(rowHTML); len(lm) > 1 {
			leechers = parseLeadingInt(stripHTML(lm[1]))
		}
		if dt := reDateTimeText.FindString(rowHTML); dt != "" {
			pubTime = dt
		}

		cells := reTableCell.FindAllStringSubmatch(rowHTML, -1)
		numTail := make([]int, 0, 4)
		for _, c := range cells {
			txt := strings.TrimSpace(stripHTML(c[1]))
			if sizeBytes == 0 {
				if szm := reSizeText.FindStringSubmatch(txt); len(szm) == 3 {
					sizeBytes = parseSizeToBytes(szm[1], szm[2])
					sizeText = szm[1] + " " + strings.ToUpper(szm[2])
				}
			}
			if len(txt) > 0 && len(txt) <= 8 {
				if v, ok := parsePureInt(txt); ok {
					numTail = append(numTail, v)
				}
			}
		}
		if seeders == 0 && len(numTail) >= 2 {
			seeders = numTail[0]
			leechers = numTail[1]
		}
		if sizeText == "" && sizeBytes > 0 {
			sizeText = FormatBytes(sizeBytes)
		}

		dlURL := resolveSiteURL(site.BaseURL, dlPath)
		detURL := ""
		if detailsPath != "" {
			detURL = resolveSiteURL(site.BaseURL, detailsPath)
		}

		out = append(out, SearchResult{
			SiteID:       site.ID,
			SiteName:     site.Name,
			SiteDomain:   site.Domain,
			TorrentID:    torrentID,
			Title:        title,
			Subtitle:     subtitle,
			SizeBytes:    sizeBytes,
			SizeText:     sizeText,
			Seeders:      seeders,
			Leechers:     leechers,
			Promo:        promo,
			PromoRemain:  promoRemain,
			PromoEndTime: promoEnd,
			DownloadURL:  dlURL,
			DetailsURL:   detURL,
			PublishTime:  pubTime,
		})
		if len(out) >= 30 {
			break
		}
	}
	return out
}

func extractNexusPHPSubtitle(rowHTML, title string) string {
	// Look for the text after <br> following details.php anchor
	idx := strings.Index(strings.ToLower(rowHTML), "details.php")
	if idx < 0 {
		return ""
	}
	rest := rowHTML[idx:]
	tdEnd := strings.Index(strings.ToLower(rest), "</td>")
	if tdEnd > 0 {
		rest = rest[:tdEnd]
	}
	parts := reBrSplit.Split(rest, -1)
	if len(parts) < 2 {
		return ""
	}
	for i := len(parts) - 1; i >= 1; i-- {
		cand := strings.TrimSpace(stripHTML(parts[i]))
		if cand == "" || cand == title {
			continue
		}
		// Skip pure tag noise if very short
		if len([]rune(cand)) >= 2 {
			return truncateText(cand, 160)
		}
	}
	return ""
}

func detectNexusPHPPromo(rowHTML string) string {
	low := strings.ToLower(rowHTML)
	switch {
	case strings.Contains(low, "pro_free2up") || strings.Contains(low, "2x free") || strings.Contains(low, "2xfree"):
		return "2xFree"
	case strings.Contains(low, "pro_free") || strings.Contains(low, `alt="free"`) || strings.Contains(low, `title="free"`):
		return "Free"
	case strings.Contains(low, "pro_50pctdown2up"):
		return "2x50%"
	case strings.Contains(low, "pro_50pctdown") || strings.Contains(low, `alt="50%"`):
		return "50%"
	case strings.Contains(low, "pro_30pctdown") || strings.Contains(low, `alt="30%"`):
		return "30%"
	case strings.Contains(low, "pro_2up"):
		return "2x"
	default:
		return ""
	}
}

var (
	rePromoRemainSpan  = regexp.MustCompile(`(?is)(?:优惠剩余时间|剩余时间|限时|免费剩余|优惠至|截止)[:：\s]*(?:<[^>]+>)*([^<\[\]()]{2,28})`)
	rePromoAfterImg    = regexp.MustCompile(`(?is)class=["'][^"']*pro_(?:free|free2up|50pctdown|30pctdown|2up)[^"']*["'][^>]*>\s*(?:<b>)?\s*(?:<font[^>]*>)?\s*(?:限时|剩余时间|优惠剩余时间|免费)?[:：\s]*<span[^>]*title=["'](20\d{2}-\d{2}-\d{2}[\sT]\d{2}:\d{2}(?::\d{2})?)["'][^>]*>([^<]{1,24})</span>`)
	rePromoTitleAfter  = regexp.MustCompile(`(?is)(?:优惠剩余时间|剩余时间|限时|免费剩余)[^<]{0,20}<span[^>]*title=["'](20\d{2}-\d{2}-\d{2}[\sT]\d{2}:\d{2}(?::\d{2})?)["'][^>]*>([^<]{1,24})</span>`)
	reDurationTextOnly = regexp.MustCompile(`(?i)(\d+\s*(?:天|日|d)\s*\d*\s*(?:小时|时|h)?|\d+\s*(?:小时|时|h)\s*\d*\s*(?:分钟|分|m)?|\d+\s*(?:分钟|分|m))`)
)

func extractNexusPHPPromoRemain(rowHTML, promo string) (remain, endTime string) {
	if promo == "" {
		return "", ""
	}
	if m := rePromoTitleAfter.FindStringSubmatch(rowHTML); len(m) >= 3 {
		endTime = strings.TrimSpace(m[1])
		remain = cleanRemainText(m[2])
		if remain == "" {
			remain = formatPromoRemainFromEnd(endTime)
		}
		return remain, endTime
	}
	if m := rePromoAfterImg.FindStringSubmatch(rowHTML); len(m) >= 3 {
		endTime = strings.TrimSpace(m[1])
		remain = cleanRemainText(m[2])
		if remain == "" {
			remain = formatPromoRemainFromEnd(endTime)
		}
		return remain, endTime
	}
	if m := rePromoRemainSpan.FindStringSubmatch(rowHTML); len(m) >= 2 {
		txt := cleanRemainText(m[1])
		if txt != "" {
			if dt := reDateTimeText.FindString(txt); dt != "" {
				return formatPromoRemainFromEnd(dt), dt
			}
			if dm := reDurationTextOnly.FindString(txt); dm != "" {
				return "剩 " + strings.ReplaceAll(strings.TrimSpace(dm), " ", ""), ""
			}
		}
	}
	// Check subtitle / plain text for "[优惠剩余时间：2时15分]" style patterns
	plain := stripHTML(rowHTML)
	if m := rePromoRemainSpan.FindStringSubmatch(plain); len(m) >= 2 {
		if dm := reDurationTextOnly.FindString(m[1]); dm != "" {
			return "剩 " + strings.ReplaceAll(strings.TrimSpace(dm), " ", ""), ""
		}
	}
	return "永久", ""
}

func cleanRemainText(s string) string {
	s = strings.TrimSpace(stripHTML(s))
	if s == "" {
		return ""
	}
	if dm := reDurationTextOnly.FindString(s); dm != "" {
		return "剩 " + strings.ReplaceAll(strings.TrimSpace(dm), " ", "")
	}
	return ""
}

func formatPromoRemainFromEnd(endStr string) string {
	endStr = strings.TrimSpace(endStr)
	if endStr == "" {
		return ""
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04",
		time.RFC3339,
	}
	var parsed time.Time
	var err error
	for _, layout := range layouts {
		parsed, err = time.ParseInLocation(layout, endStr, time.Local)
		if err == nil {
			break
		}
	}
	if err != nil {
		return endStr
	}
	diff := time.Until(parsed)
	if diff <= 0 {
		return "即将结束"
	}
	totalMin := int(diff.Minutes())
	days := totalMin / (60 * 24)
	hours := (totalMin % (60 * 24)) / 60
	mins := totalMin % 60
	switch {
	case days > 365:
		return "永久"
	case days > 0:
		return fmt.Sprintf("剩 %d天%d时", days, hours)
	case hours > 0:
		return fmt.Sprintf("剩 %d时%d分", hours, mins)
	default:
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("剩 %d分", mins)
	}
}

// DownloadTorrentBytes downloads the raw .torrent file bytes authenticated with site credentials.
func DownloadTorrentBytes(ctx context.Context, site *model.PTSite, downloadURL, globalProxyURL string) (string, []byte, error) {
	downloadURL = strings.TrimSpace(downloadURL)
	if downloadURL == "" {
		return "", nil, errors.New("种子下载地址为空")
	}
	useProxy := site != nil && site.UseProxy
	cli := newSiteHTTPClient(useProxy, globalProxyURL, 30*time.Second)

	// M-Team special token exchange: mteam://<torrent_id>
	if strings.HasPrefix(downloadURL, "mteam://") {
		if site == nil || strings.TrimSpace(site.APIKey) == "" {
			return "", nil, errors.New("M-Team 缺少 x-api-key")
		}
		tid := strings.TrimPrefix(downloadURL, "mteam://")
		apiBase := mteamAPIBase(site)
		form := url.Values{"id": {tid}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/api/torrent/genDlToken", strings.NewReader(form.Encode()))
		if err != nil {
			return "", nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("x-api-key", strings.TrimSpace(site.APIKey))
		req.Header.Set("User-Agent", siteUA(site))
		resp, err := cli.Do(req)
		if err != nil {
			return "", nil, fmt.Errorf("M-Team 获取下载令牌失败: %w", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		var tok struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Data    string `json:"data"`
		}
		if err := json.Unmarshal(raw, &tok); err != nil || strings.TrimSpace(tok.Data) == "" {
			return "", nil, fmt.Errorf("M-Team 获取下载链接失败: %s", strings.TrimSpace(tok.Message))
		}
		downloadURL = strings.TrimSpace(tok.Data)
	} else if site != nil {
		downloadURL = resolveSiteURL(site.BaseURL, downloadURL)
		if pk := strings.TrimSpace(site.Passkey); pk != "" && !strings.Contains(strings.ToLower(downloadURL), "passkey=") {
			sep := "?"
			if strings.Contains(downloadURL, "?") {
				sep = "&"
			}
			downloadURL += sep + "passkey=" + url.QueryEscape(pk)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", siteUA(site))
	if site != nil {
		if strings.TrimSpace(site.Cookie) != "" {
			req.Header.Set("Cookie", strings.TrimSpace(site.Cookie))
		}
		if strings.TrimSpace(site.BaseURL) != "" {
			req.Header.Set("Referer", strings.TrimRight(site.BaseURL, "/")+"/")
		}
	}

	resp, err := cli.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("下载种子文件失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("下载种子返回 HTTP %d", resp.StatusCode)
	}
	if len(data) < 2 || data[0] != 'd' {
		return "", nil, errors.New("返回内容不是有效的 .torrent 文件（请检查站点 Cookie 或 Passkey 是否有效）")
	}
	fileName := "skystrm.torrent"
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if idx := strings.Index(strings.ToLower(cd), "filename="); idx >= 0 {
			fn := strings.Trim(cd[idx+len("filename="):], ` "'`)
			if semi := strings.IndexByte(fn, ';'); semi >= 0 {
				fn = strings.Trim(fn[:semi], ` "'`)
			}
			if fn != "" {
				fileName = fn
			}
		}
	}
	return fileName, data, nil
}

func resolveSiteURL(baseURL, rawPath string) string {
	rawPath = strings.TrimSpace(rawPath)
	if strings.HasPrefix(rawPath, "http://") || strings.HasPrefix(rawPath, "https://") {
		return rawPath
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" {
		return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(rawPath, "/")
	}
	ref, err := url.Parse(rawPath)
	if err != nil {
		return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(rawPath, "/")
	}
	return base.ResolveReference(ref).String()
}

func stripHTML(s string) string {
	s = reScriptBlock.ReplaceAllString(s, " ")
	s = reStyleBlock.ReplaceAllString(s, " ")
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reMultiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// ProbeOutcome holds the connectivity & authentication check result for a single mode (direct or proxy).
type ProbeOutcome struct {
	OK           bool   `json:"ok"`
	Reachable    bool   `json:"reachable"`
	Cloudflare   bool   `json:"cloudflare"`
	LoginExpired bool   `json:"login_expired"`
	StatusCode   int    `json:"status_code"`
	LatencyMs    int64  `json:"latency_ms"`
	Message      string `json:"message"`
}

// SimulateLoginSite performs an ultra-lightweight single HTTP request (/index.php or M-Team profile)
// to refresh the tracker's last-seen/login timestamp without any headless browser overhead.
func SimulateLoginSite(ctx context.Context, site *model.PTSite, globalProxyURL string) ProbeOutcome {
	if site == nil {
		return ProbeOutcome{Message: "站点不存在"}
	}
	clone := *site
	if !strings.EqualFold(clone.SiteType, "mteam") {
		clone.SearchPath = "/index.php"
	}
	return ProbeSiteConnectivity(ctx, &clone, site.UseProxy, globalProxyURL)
}

// ProbeSiteConnectivity tests whether a PT site can be reached and authenticated with useProxy=false or true.
func ProbeSiteConnectivity(ctx context.Context, site *model.PTSite, useProxy bool, globalProxyURL string) ProbeOutcome {
	start := time.Now()
	cli := newSiteHTTPClient(useProxy, globalProxyURL, 9*time.Second)

	if strings.EqualFold(site.SiteType, "mteam") {
		if strings.TrimSpace(site.APIKey) == "" {
			return ProbeOutcome{Message: "未配置 M-Team x-api-key"}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, mteamAPIBase(site)+"/api/member/profile", nil)
		if err != nil {
			return ProbeOutcome{Message: err.Error()}
		}
		req.Header.Set("x-api-key", strings.TrimSpace(site.APIKey))
		req.Header.Set("User-Agent", siteUA(site))
		req.Header.Set("Accept", "application/json")
		resp, err := cli.Do(req)
		lat := time.Since(start).Milliseconds()
		if err != nil {
			return ProbeOutcome{LatencyMs: lat, Message: "网络不可达: " + err.Error()}
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var out struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if resp.StatusCode == http.StatusOK && json.Unmarshal(body, &out) == nil && (out.Code == "0" || strings.EqualFold(out.Message, "SUCCESS")) {
			return ProbeOutcome{OK: true, Reachable: true, StatusCode: 200, LatencyMs: lat, Message: fmt.Sprintf("连通正常 (%dms)", lat)}
		}
		return ProbeOutcome{StatusCode: resp.StatusCode, LatencyMs: lat, Message: fmt.Sprintf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(out.Message))}
	}

	probePath := strings.TrimSpace(site.SearchPath)
	if probePath == "" {
		probePath = "/index.php"
	}
	targetURL := resolveSiteURL(site.BaseURL, probePath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return ProbeOutcome{Message: err.Error()}
	}
	if strings.TrimSpace(site.Cookie) != "" {
		req.Header.Set("Cookie", strings.TrimSpace(site.Cookie))
	}
	req.Header.Set("User-Agent", siteUA(site))
	req.Header.Set("Referer", strings.TrimRight(site.BaseURL, "/")+"/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Upgrade-Insecure-Requests", "1")

	resp, err := cli.Do(req)
	lat := time.Since(start).Milliseconds()
	if err != nil {
		return ProbeOutcome{LatencyMs: lat, Message: "网络超时/不可达"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	bodyStr := string(raw)
	lowBody := strings.ToLower(bodyStr)
	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = strings.ToLower(resp.Request.URL.String())
	}

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		isCF := strings.Contains(lowBody, "cloudflare") || strings.Contains(lowBody, "cf-browser-verification") || strings.Contains(lowBody, "just a moment")
		msg := fmt.Sprintf("HTTP %d 拦截", resp.StatusCode)
		if isCF {
			msg = fmt.Sprintf("Cloudflare 拦截 (HTTP %d)", resp.StatusCode)
		}
		return ProbeOutcome{Cloudflare: isCF, StatusCode: resp.StatusCode, LatencyMs: lat, Message: msg}
	}
	if strings.Contains(finalURL, "login.php") || strings.Contains(finalURL, "takelogin.php") {
		return ProbeOutcome{Reachable: true, LoginExpired: true, StatusCode: resp.StatusCode, LatencyMs: lat, Message: "网络可达但 Cookie 已失效（跳转登录页）"}
	}
	if resp.StatusCode >= 400 {
		return ProbeOutcome{StatusCode: resp.StatusCode, LatencyMs: lat, Message: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	plain := strings.ToLower(stripHTML(bodyStr))
	if (strings.Contains(plain, "用户名") && strings.Contains(plain, "密码") && strings.Contains(plain, "登录")) || strings.Contains(plain, "you are not logged in") {
		return ProbeOutcome{Reachable: true, LoginExpired: true, StatusCode: resp.StatusCode, LatencyMs: lat, Message: "网络可达但 Cookie 已失效"}
	}
	return ProbeOutcome{OK: true, Reachable: true, StatusCode: resp.StatusCode, LatencyMs: lat, Message: fmt.Sprintf("连通正常 (%dms)", lat)}
}

func truncateText(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}

func parseLeadingInt(s string) int {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break
		}
	}
	v, _ := strconv.Atoi(b.String())
	return v
}

func parsePureInt(s string) (int, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, false
	}
	v, err := strconv.Atoi(s)
	return v, err == nil
}

func parseSizeToBytes(numStr, unit string) int64 {
	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil || v <= 0 {
		return 0
	}
	switch strings.ToUpper(strings.TrimSpace(unit)) {
	case "TB", "TIB":
		return int64(v * 1024 * 1024 * 1024 * 1024)
	case "GB", "GIB":
		return int64(v * 1024 * 1024 * 1024)
	case "MB", "MIB":
		return int64(v * 1024 * 1024)
	case "KB", "KIB":
		return int64(v * 1024)
	default:
		return int64(v)
	}
}

// FormatBytes formats a byte size into a compact human-readable string.
func FormatBytes(b int64) string {
	if b <= 0 {
		return ""
	}
	const (
		KB = 1024.0
		MB = KB * 1024
		GB = MB * 1024
		TB = GB * 1024
	)
	f := float64(b)
	switch {
	case f >= TB:
		return fmt.Sprintf("%.2f TB", f/TB)
	case f >= GB:
		return fmt.Sprintf("%.2f GB", f/GB)
	case f >= MB:
		return fmt.Sprintf("%.1f MB", f/MB)
	default:
		return fmt.Sprintf("%.0f KB", f/KB)
	}
}
