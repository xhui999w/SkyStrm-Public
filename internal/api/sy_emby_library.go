package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	syEmbyLibCacheTTL      = 3 * time.Minute
	syEmbyLibCacheMaxItems = 5000
	syEmbyLibConcurrency   = 6
	syEmbyLibReqTimeout    = 4 * time.Second
)

var (
	reSYSeasonSuffix     = regexp.MustCompile(`(?i)[\s:：·\-—]*((第\s*[0-9一二三四五六七八九十百两]+\s*[季部])|(season\s*[0-9]+)|(part\s*[0-9]+)|(s[0-9]{1,2}))\s*$`)
	reSYYear4            = regexp.MustCompile(`\b(19|20)\d{2}\b`)
	reSYFolderMetaSuffix = regexp.MustCompile(`(?i)(?:[\s.\-_]*[\[\(\{]\s*(?:tmdb|imdb|tmdbid|imdbid)[=:\-\s]*[a-z0-9]+\s*[\]\)\}])+$`)
	reSYTrailingYear     = regexp.MustCompile(`[\s.\-_]*[\(\[]?(19|20)\d{2}[\)\]]?\s*$`)
	reSYPinyinPrefix     = regexp.MustCompile(`^(?:([A-Za-z])|(#|0-9))\s*[-_·]\s*(.+)$`)
)

type syEmbyLibCacheEntry struct {
	found   bool
	expires time.Time
}

type syEmbyLibraryCache struct {
	mu      sync.RWMutex
	entries map[string]syEmbyLibCacheEntry
}

func (c *syEmbyLibraryCache) Get(key string) (bool, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.entries == nil {
		return false, false
	}
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expires) {
		return false, false
	}
	return e.found, true
}

func (c *syEmbyLibraryCache) Set(key string, found bool, ttl time.Duration) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]syEmbyLibCacheEntry, 128)
	}
	if len(c.entries) >= syEmbyLibCacheMaxItems {
		for k, v := range c.entries {
			if now.After(v.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= syEmbyLibCacheMaxItems {
			c.entries = make(map[string]syEmbyLibCacheEntry, 128)
		}
	}
	c.entries[key] = syEmbyLibCacheEntry{
		found:   found,
		expires: now.Add(ttl),
	}
}

func (c *syEmbyLibraryCache) Clear() {
	c.mu.Lock()
	c.entries = nil
	c.mu.Unlock()
}

type syEmbySearchItem struct {
	ID             string            `json:"Id"`
	Name           string            `json:"Name"`
	OriginalTitle  string            `json:"OriginalTitle"`
	Type           string            `json:"Type"`
	ProductionYear int               `json:"ProductionYear"`
	ProviderIds    map[string]string `json:"ProviderIds"`
}

func syStripSeasonSuffix(kind, title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	if kind != "tv" || trimmed == "" {
		return trimmed, false
	}
	cleaned := strings.TrimSpace(reSYSeasonSuffix.ReplaceAllString(trimmed, ""))
	if cleaned == "" || cleaned == trimmed {
		return trimmed, false
	}
	return cleaned, true
}

func syNormalizeMediaTitle(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func syExtractYear(date string) int {
	m := reSYYear4.FindString(date)
	if m == "" {
		return 0
	}
	y, _ := strconv.Atoi(m)
	return y
}

func syEmbyProviderTMDBID(providerIDs map[string]string) int {
	for k, v := range providerIDs {
		if strings.EqualFold(strings.TrimSpace(k), "tmdb") {
			if id, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && id > 0 {
				return id
			}
		}
	}
	return 0
}

func syStripPinyinFolderPrefix(s string) string {
	trimmed := strings.TrimSpace(s)
	m := reSYPinyinPrefix.FindStringSubmatch(trimmed)
	if m == nil {
		return trimmed
	}
	letter, bucket, rest := m[1], m[2], strings.TrimSpace(m[3])
	if rest == "" {
		return trimmed
	}
	// Always strip explicit numeric/symbol index prefixes like "0-9-..." or "#-..."
	if bucket != "" {
		return rest
	}
	// Strip single-letter pinyin index prefix (e.g. "X-小城良方", "A-A计划") when the remainder
	// starts with non-ASCII/CJK or repeats the same letter alongside CJK, so real English titles
	// like "X-Men" are never stripped into "Men".
	firstRune := rune(0)
	hasNonASCII := false
	for i, r := range rest {
		if i == 0 {
			firstRune = r
		}
		if r > 127 {
			hasNonASCII = true
			break
		}
	}
	if firstRune > 127 || (hasNonASCII && strings.EqualFold(string(firstRune), letter)) {
		return rest
	}
	return trimmed
}

func syEmbyCandidateTitleVariants(kind, raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	seen := make(map[string]struct{}, 4)
	var out []string
	add := func(s string) {
		n := syNormalizeMediaTitle(s)
		if n == "" {
			return
		}
		if _, ok := seen[n]; ok {
			return
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}

	base, _ := syStripSeasonSuffix(kind, trimmed)
	add(base)

	// Strip unscraped folder suffixes such as "-[tmdb=285625]" and trailing "-2026" / "(2026)"
	cleaned := strings.TrimSpace(reSYFolderMetaSuffix.ReplaceAllString(trimmed, ""))
	cleaned = strings.TrimSpace(reSYTrailingYear.ReplaceAllString(cleaned, ""))
	cleaned, _ = syStripSeasonSuffix(kind, cleaned)
	add(cleaned)

	// Strip pinyin initial prefix such as "X-小城良方" -> "小城良方", "A-A计划" -> "A计划"
	add(syStripPinyinFolderPrefix(base))
	add(syStripPinyinFolderPrefix(cleaned))
	return out
}

func syEmbyItemMatches(item syCatalogItem, cand syEmbySearchItem, hadSeasonSuffix bool) bool {
	wantType := "Movie"
	if item.Kind == "tv" {
		wantType = "Series"
	}
	if cand.Type != "" && !strings.EqualFold(cand.Type, wantType) {
		return false
	}

	candTMDB := syEmbyProviderTMDBID(cand.ProviderIds)
	if item.ID > 0 && candTMDB > 0 {
		return candTMDB == item.ID
	}

	baseTitle, _ := syStripSeasonSuffix(item.Kind, item.Title)
	wantNorm := syNormalizeMediaTitle(baseTitle)
	origNorm := syNormalizeMediaTitle(item.OriginalTitle)
	if wantNorm == "" && origNorm == "" {
		return false
	}

	candVariants := syEmbyCandidateTitleVariants(item.Kind, cand.Name)
	candVariants = append(candVariants, syEmbyCandidateTitleVariants(item.Kind, cand.OriginalTitle)...)

	titleMatch := false
	for _, cv := range candVariants {
		if (wantNorm != "" && cv == wantNorm) || (origNorm != "" && cv == origNorm) {
			titleMatch = true
			break
		}
	}
	if !titleMatch {
		return false
	}

	itemYear := syExtractYear(item.Date)
	if itemYear > 0 && cand.ProductionYear > 0 {
		if item.Kind == "tv" && hadSeasonSuffix {
			// Season 2+ aired in a later year than the series' Season 1 ProductionYear.
			return cand.ProductionYear <= itemYear+1
		}
		diff := itemYear - cand.ProductionYear
		if diff < 0 {
			diff = -diff
		}
		return diff <= 1
	}
	return true
}

func (s *Server) syQueryEmbySearchTerm(ctx context.Context, baseURL, apiKey, includeType, term string) ([]syEmbySearchItem, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return nil, nil
	}
	q := url.Values{
		"Recursive":        {"true"},
		"IncludeItemTypes": {includeType},
		"Fields":           {"ProviderIds,OriginalTitle,ProductionYear"},
		"EnableImages":     {"false"},
		"EnableUserData":   {"false"},
		"Limit":            {"20"},
		"SearchTerm":       {term},
		"api_key":          {apiKey},
	}
	reqCtx, cancel := context.WithTimeout(ctx, syEmbyLibReqTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/Items?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.embyHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, http.ErrNotSupported
	}
	var payload struct {
		Items []syEmbySearchItem `json:"Items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (s *Server) syCheckEmbyLibraryItem(ctx context.Context, baseURL, apiKey string, item syCatalogItem) (bool, bool) {
	searchTitle, hadSeasonSuffix := syStripSeasonSuffix(item.Kind, item.Title)
	normTitle := syNormalizeMediaTitle(searchTitle)
	if normTitle == "" && item.OriginalTitle == "" {
		return false, true
	}
	year := syExtractYear(item.Date)
	cacheKey := baseURL + "|" + item.Kind + "|" + strconv.Itoa(item.ID) + "|" + normTitle + "|" + strconv.Itoa(year)
	if found, ok := s.embyLibCache.Get(cacheKey); ok {
		return found, true
	}

	includeType := "Movie"
	if item.Kind == "tv" {
		includeType = "Series"
	}

	candidates, err := s.syQueryEmbySearchTerm(ctx, baseURL, apiKey, includeType, searchTitle)
	if err != nil {
		return false, false
	}
	for _, cand := range candidates {
		if syEmbyItemMatches(item, cand, hadSeasonSuffix) {
			s.embyLibCache.Set(cacheKey, true, syEmbyLibCacheTTL)
			return true, true
		}
	}

	// Fallback to OriginalTitle when TMDB/Douban localized title differs from upstream Emby/Reel metadata.
	origSearch, _ := syStripSeasonSuffix(item.Kind, item.OriginalTitle)
	if origSearch != "" && !strings.EqualFold(origSearch, searchTitle) {
		origCands, oerr := s.syQueryEmbySearchTerm(ctx, baseURL, apiKey, includeType, origSearch)
		if oerr == nil {
			for _, cand := range origCands {
				if syEmbyItemMatches(item, cand, hadSeasonSuffix) {
					s.embyLibCache.Set(cacheKey, true, syEmbyLibCacheTTL)
					return true, true
				}
			}
		}
	}

	s.embyLibCache.Set(cacheKey, false, syEmbyLibCacheTTL)
	return false, true
}

// syCheckEmbyLibraryBatch checks missing catalog items against the configured upstream Emby/Reel server concurrently.
func (s *Server) syCheckEmbyLibraryBatch(ctx context.Context, items []syCatalogItem, skip []bool) []bool {
	results := make([]bool, len(items))
	if s.store == nil || len(items) == 0 {
		return results
	}
	pcfg, err := s.store.GetProxyConfig()
	if err != nil || pcfg == nil {
		return results
	}
	baseURL := strings.TrimRight(strings.TrimSpace(pcfg.UpstreamURL), "/")
	apiKey := strings.TrimSpace(pcfg.APIKey)
	if baseURL == "" || apiKey == "" {
		return results
	}

	var pending []int
	for i := range items {
		if i < len(skip) && skip[i] {
			continue
		}
		if strings.TrimSpace(items[i].Title) == "" && strings.TrimSpace(items[i].OriginalTitle) == "" {
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return results
	}

	workers := syEmbyLibConcurrency
	if len(pending) < workers {
		workers = len(pending)
	}
	jobs := make(chan int, len(pending))
	for _, idx := range pending {
		jobs <- idx
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				found, _ := s.syCheckEmbyLibraryItem(ctx, baseURL, apiKey, items[idx])
				results[idx] = found
			}
		}()
	}
	wg.Wait()
	return results
}
