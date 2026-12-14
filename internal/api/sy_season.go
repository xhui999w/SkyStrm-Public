package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

var (
	syReSkipExtra     = regexp.MustCompile(`(?i)(?:预告|花絮|彩蛋|特辑|片花|先导|番外|宣传|广告|推广|公众号|扫码|试看|trailer|teaser|sample|preview|bonus|promo|featurette|making[\s._-]?of)`)
	syReExplicitSNum  = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(（【])(?:S|Season[\s._-]?)0*([1-9][0-9]?)(?:$|[\s._\-\]\)）】E])`)
	syReExplicitSCh   = regexp.MustCompile(`第\s*([0-9]{1,2}|[一二三四五六七八九十]+)\s*季`)
	syReEpChinese     = regexp.MustCompile(`第\s*0*([1-9][0-9]{0,3})\s*[集话話期]`)
	syReEpChineseRng  = regexp.MustCompile(`第\s*0*[1-9][0-9]{0,3}\s*[-~–至到]\s*0*[1-9][0-9]{0,3}\s*[集话話期]`)
	syReEpEP          = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(（【\p{Han}])(?:EP|E)0*([1-9][0-9]{0,3})(?:$|[\s._\-\]\)）】\p{Han}])`)
	syReEpEPRng       = regexp.MustCompile(`(?i)(?:EP|E)0*[1-9][0-9]{0,3}\s*[-~–+]\s*(?:EP|E)?0*[1-9][0-9]{0,3}`)
	syReTotalEpCount  = regexp.MustCompile(`(?:全\s*[0-9]{1,4}\s*[集话話期]|[0-9]{1,4}\s*[集话話期]全|更[新至到]\s*[0-9]{1,4}\s*[集话話期]?)`)
	syReTechTokens    = regexp.MustCompile(`(?i)(?:\b(?:2160|1080|720|540|480)[pi]\b|\b[248]k\b|\b\d{2,3}\s*fps\b|\b(?:8|10|12)\s*bit\b|\b[hx]\.?26[45]\b|\bav1\b|\bhevc\b|\bavc\b|\b(?:ddp?|aac|ac3|dts|atmos|truehd|flac)[\s._-]?\d(?:\.\d)?\b|\b\d\.\d\b|\bhdr10\+?\b|\bdv\b|\b(?:19|20)\d{2}\b|\b115\b)`)
	syReEpBracket     = regexp.MustCompile(`[\[\(（【]\s*0*([1-9][0-9]{0,2})\s*[\]\)）】]`)
	syReEpTrailingSep = regexp.MustCompile(`(?:^|[\s._\-])0*([1-9][0-9]{0,2})(?:$|[\s._\-])`)
	syReEpAfterHan    = regexp.MustCompile(`[\p{Han}]0*([1-9][0-9]{0,2})(?:$|[\s._\-])`)
	syReBareRange     = regexp.MustCompile(`(?:^|[\s._\-\[\(（【\p{Han}])0*[1-9][0-9]{0,2}\s*[-~–]\s*0*[1-9][0-9]{0,2}(?:$|[\s._\-\]\)）】])`)
)

func syParseChineseSmallNum(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	table := map[string]int{
		"一": 1, "二": 2, "三": 3, "四": 4, "五": 5,
		"六": 6, "七": 7, "八": 8, "九": 9, "十": 10,
		"十一": 11, "十二": 12, "十三": 13, "十四": 14, "十五": 15,
	}
	return table[s]
}

func syExplicitSeason(base string) int {
	if m := syReExplicitSNum.FindStringSubmatch(base); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if m := syReExplicitSCh.FindStringSubmatch(base); len(m) == 2 {
		return syParseChineseSmallNum(m[1])
	}
	return 0
}

func syStripMediaExt(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".mkv", ".mp4", ".avi", ".ts", ".mov", ".iso", ".m2ts", ".rmvb", ".wmv", ".flv", ".webm", ".strm", ".srt", ".ass", ".ssa", ".vtt", ".sub", ".nfo":
		return strings.TrimSuffix(name, path.Ext(name))
	default:
		return name
	}
}

func syEpisodeNumber(name string, season int) int {
	base := strings.TrimSpace(syStripMediaExt(name))
	if base == "" {
		return 0
	}
	// 1. Standard S01E01 always wins
	if match := syEpisode.FindStringSubmatch(base); match != nil {
		foundSeason, _ := strconv.Atoi(match[1])
		if foundSeason != season {
			return 0
		}
		episode, _ := strconv.Atoi(match[2])
		return episode
	}
	if syReSkipExtra.MatchString(base) {
		return 0
	}
	// Guard against explicit season mismatch (e.g. "第2季 第01集" when looking for Season 1)
	expSeason := syExplicitSeason(base)
	if expSeason > 0 && expSeason != season {
		return 0
	}
	// Without an explicit season marker in filename, only apply season-less patterns for Season 1
	// (or when caller already matched a Season N folder via syPackEpisodeWithDir).
	if expSeason == 0 && season > 1 {
		return 0
	}

	// 2. Chinese "第01集" / "第1话" / "第01期"
	if syReEpChineseRng.MatchString(base) {
		return 0
	}
	if matches := syReEpChinese.FindAllStringSubmatch(base, 2); len(matches) == 1 {
		ep, _ := strconv.Atoi(matches[0][1])
		return ep
	}

	// 3. Standalone "EP01" / "E01"
	if syReEpEPRng.MatchString(base) {
		return 0
	}
	if matches := syReEpEP.FindAllStringSubmatch(base, 2); len(matches) == 1 {
		ep, _ := strconv.Atoi(matches[0][1])
		return ep
	}

	// 4. Bare episode number (e.g., "谷雨01.mp4", "小城良方 - 05.mkv", "[08].mp4", "01.mkv")
	cleaned := syReTotalEpCount.ReplaceAllString(base, " ")
	cleaned = syReExplicitSCh.ReplaceAllString(cleaned, " ")
	cleaned = syReExplicitSNum.ReplaceAllString(cleaned, " ")
	cleaned = syReTechTokens.ReplaceAllString(cleaned, " ")
	if syReBareRange.MatchString(cleaned) {
		return 0
	}
	if matches := syReEpBracket.FindAllStringSubmatch(cleaned, 2); len(matches) == 1 {
		ep, _ := strconv.Atoi(matches[0][1])
		return ep
	}
	if matches := syReEpTrailingSep.FindAllStringSubmatch(cleaned, 2); len(matches) == 1 {
		ep, _ := strconv.Atoi(matches[0][1])
		return ep
	}
	if matches := syReEpAfterHan.FindAllStringSubmatch(cleaned, 2); len(matches) == 1 {
		ep, _ := strconv.Atoi(matches[0][1])
		return ep
	}
	return 0
}

func (s *Server) sySeasonInLibrary(ctx context.Context, root string, item store.SYManagedSubscription) (map[int]bool, error) {
	result := make(map[int]bool)
	if root == "" {
		return result, nil
	}
	files, err := s.store.SkyMediaFiles(ctx, syncengine.FullSyncTaskID, item.Kind, item.Details.TMDBID, item.Title)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		episode := syEpisodeNumber(file.Name, item.Details.Season)
		if episode > 0 && sySTRMExists(root, file.LocalSTRM) {
			result[episode] = true
		}
	}
	return result, nil
}

func (s *Server) sySubscriptionInLibrary(ctx context.Context, root string, item store.SYManagedSubscription) (bool, error) {
	if item.Details.Season == 0 {
		return s.syInLibrary(ctx, root, item.Kind, item.Details.TMDBID, item.Title, item.Episode)
	}
	episodes, err := s.sySeasonInLibrary(ctx, root, item)
	return len(episodes) > 0, err
}

func (s *Server) refreshSYSeason(ctx context.Context, item store.SYManagedSubscription, now time.Time) ([]store.SYEpisodeAiring, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var result struct {
		Episodes []struct {
			Number  int    `json:"episode_number"`
			AirDate string `json:"air_date"`
		} `json:"episodes"`
	}
	endpoint := fmt.Sprintf("tv/%d/season/%d", item.Details.TMDBID, item.Details.Season)
	if err := s.orgSvc.ReadTMDB(ctx, endpoint, url.Values{}, &result); err != nil {
		return nil, err
	}
	if result.Episodes == nil {
		return nil, errors.New("TMDB 未返回分集排期")
	}
	airings := make([]store.SYEpisodeAiring, 0, len(result.Episodes))
	seen := make(map[int]bool)
	for _, episode := range result.Episodes {
		_, dateErr := time.Parse(syDayFormat, episode.AirDate)
		if dateErr == nil && episode.Number > 0 && episode.Number <= 9999 && !seen[episode.Number] {
			airings = append(airings, store.SYEpisodeAiring{Episode: episode.Number, Day: episode.AirDate})
			seen[episode.Number] = true
		}
	}
	sort.Slice(airings, func(i, j int) bool { return airings[i].Episode < airings[j].Episode })
	ok, err := s.store.SetSYSeasonSchedule(ctx, item, now.UnixMilli(), airings)
	if err == nil && !ok {
		err = errors.New("订阅已修改，请重新读取排期")
	}
	return airings, err
}

func (s *Server) handleRefreshSYSeason(w http.ResponseWriter, r *http.Request) {
	item, err := s.findSYSubscription(r.Context(), r.PathValue("id"))
	if err != nil {
		syProblem(w, http.StatusNotFound, err)
		return
	}
	if item.Kind != "tv" || item.Details.TMDBID <= 0 || item.Details.Season <= 0 {
		syProblem(w, http.StatusBadRequest, errors.New("请先为电视剧设置 TMDB ID 和追更季"))
		return
	}
	airings, err := s.refreshSYSeason(r.Context(), item, time.Now())
	if err != nil {
		syProblem(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"episodes": len(airings)})
}

func (s *Server) runSYSeasonCheck(ctx context.Context, settings store.SYSettings, item store.SYManagedSubscription, root string) {
	now := time.Now()
	if now.Sub(time.UnixMilli(item.ScheduleUpdatedAt)) >= 24*time.Hour {
		airings, err := s.refreshSYSeason(ctx, item, now)
		if err == nil {
			item.Airings = airings
		} else {
			s.log.Warn("skymedia", "订阅 #%d 刷新分集排期失败: %v", item.ID, err)
			// Leave the last successful schedule available for the calendar, but avoid transfers using stale dates.
			return
		}
	}
	if item.Details.Provider == "" || len(item.Airings) == 0 {
		return
	}
	available, err := s.sySeasonInLibrary(ctx, root, item)
	if err != nil {
		s.log.Warn("skymedia", "订阅 #%d 检查缺集失败: %v", item.ID, err)
		return
	}
	pending := missingSYAirings(item.Airings, available, now.Format(syDayFormat))
	if len(pending) > 0 {
		s.runSYAutomatedCheck(ctx, settings, item, pending)
	}
}

func missingSYAirings(airings []store.SYEpisodeAiring, available map[int]bool, today string) map[int]bool {
	pending := make(map[int]bool)
	for _, airing := range airings {
		if airing.Day <= today && !available[airing.Episode] {
			pending[airing.Episode] = true
		}
	}
	return pending
}
