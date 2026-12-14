package organizer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

type DriverGetter interface {
	Get(accountID int64) (p115.Driver, error)
}

type ParsedMedia struct {
	Title      string
	Year       string
	MediaType  string // "movie" | "tv"
	Season     int
	Episode    int
	Resolution string
	Ext        string
}

type DebugResult struct {
	OriginalName   string            `json:"original_name"`
	Blacklisted    bool              `json:"blacklisted"`
	MediaType      string            `json:"media_type"`
	RecognitionSrc string            `json:"recognition_source"`
	Vars           map[string]string `json:"vars"`
	CategoryName   string            `json:"category_name"`
	CategoryCID    string            `json:"category_cid"`
	RenderedDir    string            `json:"rendered_dir"`
	RenderedSeason string            `json:"rendered_season"`
	RenderedFile   string            `json:"rendered_file"`
	FullTargetPath string            `json:"full_target_path"`
	Warnings       []string          `json:"warnings,omitempty"`
}

type RunSummary struct {
	ScannedDirs int    `json:"scanned_dirs"`
	Scanned     int    `json:"scanned"`
	Organized   int    `json:"organized"`
	Washed      int    `json:"washed"`
	Existed     int    `json:"existed"`
	Redundant   int    `json:"redundant"`
	Skipped     int    `json:"skipped"`
	Failed      int    `json:"failed"`
	LastError   string `json:"last_error,omitempty"`
	DurationMs  int64  `json:"duration_ms"`
	ScrapeMs    int64  `json:"scrape_ms"`
}

var (
	reSeasonEp   = regexp.MustCompile(`(?i)[.\s_\-\[]*S(\d{1,2})E(\d{1,3})`)
	reChineseEp  = regexp.MustCompile(`第\s*(\d{1,3})\s*[集话話]`)
	reDisc       = regexp.MustCompile(`(?i)\b(?:Disc|CD|Part)[\s._-]*(\d{1,2})\b`)
	reYear       = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)
	reRes        = regexp.MustCompile(`(?i)\b(2160p|4K|1080p|1080i|720p|480p)\b`)
	reFPS        = regexp.MustCompile(`(?i)\b(\d{2,3}\s*FPS)\b`)
	reVersion    = regexp.MustCompile(`(?i)\b(IMAX|HQ|3D|CC|DC|Extended|Unrated|Remastered|Director'?s\.?Cut)\b`)
	reSource     = regexp.MustCompile(`(?i)\b(USA\.UHD|UHD|NF|Netflix|DSNP|ATVP|AMZN|HMAX|BGlobal|CR|KKTV|Baha)\b`)
	reType       = regexp.MustCompile(`(?i)\b(Remux|BluRay|Blu-Ray|WEB-DL|WEBRip|HDTV|BDRip|DVDRip|ISO)\b`)
	reEffect     = regexp.MustCompile(`(?i)\b(DoVi|DV|HDR10\+|HDR10|HDR|HLG|SDR)\b`)
	reVideoEnc   = regexp.MustCompile(`(?i)\b((?:H\.?265|HEVC|x265|H\.?264|AVC|x264|AV1|VP9)(?:[.\s]10bit)?|10bit|REMUX)\b`)
	reAudioEnc   = regexp.MustCompile(`(?i)\b(TrueHD(?:[.\s]Atmos)?(?:[.\s][57]\.1)?|DTS-HD[.\s]?MA(?:[.\s][57]\.1)?|DTS-X|DDP(?:[.\s]?5\.1)?(?:[.\s]?Atmos)?|AC3|AAC(?:[.\s]?2\.0)?|FLAC|Atmos)\b`)
	reTeam       = regexp.MustCompile(`-([A-Za-z0-9@._]+?)(?:\.[a-zA-Z0-9]{2,4})?$`)
	reNoise      = regexp.MustCompile(`(?i)\b(UHD|BluRay|Blu-Ray|WEB-DL|WEBRip|HDR10\+?|HDR|DV|DoVi|HEVC|x265|x264|H\.?265|H\.?264|10bit|TrueHD|DTS|DDP|Atmos|AAC|REMUX|Complete|BDRip|IMAX|60FPS|HDCAM|CAM|HDTS|TS|TC)\b.*$`)
	reBadChars   = regexp.MustCompile(`[<>:"/\\|?*]`)
	reTMDBAssign = regexp.MustCompile(`(?i)tmdb\s*=\s*(\d+)`)
)

func ParseMediaFilename(name string) ParsedMedia {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	pm := ParsedMedia{
		MediaType: "movie",
		Ext:       ext,
	}

	if m := reRes.FindStringSubmatch(base); len(m) >= 2 {
		pm.Resolution = strings.ToUpper(m[1])
	}
	if m := reSeasonEp.FindStringSubmatchIndex(base); len(m) >= 6 {
		pm.MediaType = "tv"
		pm.Season, _ = strconv.Atoi(base[m[2]:m[3]])
		pm.Episode, _ = strconv.Atoi(base[m[4]:m[5]])
		base = base[:m[0]]
	} else if m := reChineseEp.FindStringSubmatchIndex(base); len(m) >= 4 {
		pm.MediaType = "tv"
		pm.Season = 1
		pm.Episode, _ = strconv.Atoi(base[m[2]:m[3]])
		base = base[:m[0]]
	}

	for _, year := range reYear.FindAllStringSubmatchIndex(base, -1) {
		if strings.Trim(base[:year[0]], " ._-([") != "" {
			pm.Year = base[year[2]:year[3]]
			base = base[:year[0]]
			break
		}
	}

	base = reNoise.ReplaceAllString(base, "")
	base = strings.NewReplacer(".", " ", "_", " ", "[", " ", "]", " ", "(", " ", ")", " ").Replace(base)
	pm.Title = strings.TrimSpace(strings.Join(strings.Fields(base), " "))
	if pm.Title == "" {
		pm.Title = strings.TrimSuffix(name, ext)
	}
	return pm
}

// RenderTemplate preserves compatibility with simple templates.
func RenderTemplate(tpl string, pm ParsedMedia) string {
	title := sanitize(pm.Title)
	year := pm.Year
	if year == "" {
		year = "Unknown"
	}
	r := strings.NewReplacer(
		"{title}", title,
		"{year}", year,
		"{season}", strconv.Itoa(pm.Season),
		"{season2}", fmt.Sprintf("%02d", pm.Season),
		"{episode}", strconv.Itoa(pm.Episode),
		"{episode2}", fmt.Sprintf("%02d", pm.Episode),
		"{resolution}", pm.Resolution,
		"{ext}", pm.Ext,
	)
	out := r.Replace(tpl)
	out = strings.ReplaceAll(out, " - .", ".")
	return strings.TrimLeft(path.Clean("/"+out), "/")
}

func sanitize(s string) string {
	return strings.TrimSpace(reBadChars.ReplaceAllString(s, ""))
}

// ExtractRichVars extracts all 24 SkyStrm rename variables from a filename.
func ExtractRichVars(fileName, customWords, customRegex, extraTeams string) (map[string]string, int, string) {
	extWithDot := filepath.Ext(fileName)
	ext := strings.TrimPrefix(strings.ToLower(extWithDot), ".")
	base := strings.TrimSuffix(fileName, extWithDot)

	// Apply custom recognition words (supports `A => B` and `Iron Man => tmdb=1726`, matching across dots/underscores)
	forcedTMDB := 0
	workName := base
	normSep := strings.NewReplacer(".", " ", "_", " ")
	for _, line := range strings.Split(customWords, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=>", 2)
		if len(parts) != 2 {
			continue
		}
		src := strings.TrimSpace(parts[0])
		dst := strings.TrimSpace(parts[1])
		if src == "" {
			continue
		}
		if strings.Contains(strings.ToLower(workName), strings.ToLower(src)) ||
			strings.Contains(strings.ToLower(normSep.Replace(workName)), strings.ToLower(normSep.Replace(src))) {
			if m := reTMDBAssign.FindStringSubmatch(dst); len(m) == 2 {
				forcedTMDB, _ = strconv.Atoi(m[1])
			} else {
				re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(src))
				workName = re.ReplaceAllString(workName, dst)
			}
		}
	}

	pm := ParseMediaFilename(workName + extWithDot)
	vars := map[string]string{
		"original_name":      fileName,
		"ext":                ext,
		"title":              pm.Title,
		"en_title":           "",
		"first_letter":       computeFirstLetter(pm.Title),
		"year":               pm.Year,
		"tmdb_id":            "",
		"resource_pix":       "",
		"resource_version":   "",
		"resource_source":    "",
		"resource_type":      "",
		"resource_effect":    "",
		"video_encode":       "",
		"audio_encode":       "",
		"resource_team":      "",
		"fps":                "",
		"season_episode":     "",
		"season_num":         "",
		"episode_num":        "",
		"disc_num":           "",
		"season_name":        "",
		"season_year":        "",
		"episode_name":       "",
		"custom_regex_match": "",
	}
	if forcedTMDB > 0 {
		vars["tmdb_id"] = strconv.Itoa(forcedTMDB)
	}
	if pm.MediaType == "tv" {
		vars["season_num"] = strconv.Itoa(pm.Season)
		vars["episode_num"] = strconv.Itoa(pm.Episode)
		vars["season_episode"] = fmt.Sprintf("S%02dE%02d", pm.Season, pm.Episode)
	}
	if m := reDisc.FindStringSubmatch(base); len(m) == 2 {
		vars["disc_num"] = m[1]
	}
	if m := reRes.FindStringSubmatch(base); len(m) == 2 {
		vars["resource_pix"] = strings.ToLower(m[1])
	}
	if m := reFPS.FindStringSubmatch(base); len(m) == 2 {
		vars["fps"] = strings.ToUpper(strings.ReplaceAll(m[1], " ", ""))
	}
	if m := reVersion.FindStringSubmatch(base); len(m) == 2 {
		vars["resource_version"] = strings.ToUpper(m[1])
	}
	if m := reSource.FindStringSubmatch(base); len(m) == 2 {
		vars["resource_source"] = strings.ToUpper(m[1])
	}
	if m := reType.FindStringSubmatch(base); len(m) == 2 {
		vars["resource_type"] = normalizeResourceType(m[1])
	} else if ext == "iso" {
		vars["resource_type"] = "ISO"
	}

	// Collect all distinct effects (e.g., DV.HDR)
	effMatches := reEffect.FindAllString(base, -1)
	if len(effMatches) > 0 {
		seen := map[string]bool{}
		var effs []string
		for _, e := range effMatches {
			n := normalizeEffect(e)
			if !seen[n] {
				seen[n] = true
				effs = append(effs, n)
			}
		}
		vars["resource_effect"] = strings.Join(effs, ".")
	}

	// Video encode
	vidMatches := reVideoEnc.FindAllString(base, -1)
	if len(vidMatches) > 0 {
		seen := map[string]bool{}
		var vs []string
		for _, v := range vidMatches {
			v = strings.ReplaceAll(v, " ", ".")
			k := strings.ToLower(v)
			if !seen[k] {
				seen[k] = true
				vs = append(vs, v)
			}
		}
		vars["video_encode"] = strings.Join(vs, ".")
	}

	// Audio encode
	if m := reAudioEnc.FindStringSubmatch(base); len(m) == 2 {
		vars["audio_encode"] = strings.ReplaceAll(m[1], " ", ".")
	}

	// Release team (check extra_teams first, then trailing -Team)
	for _, t := range strings.FieldsFunc(extraTeams, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		t = strings.TrimSpace(t)
		if t != "" && strings.Contains(strings.ToLower(base), strings.ToLower(t)) {
			vars["resource_team"] = t
			break
		}
	}
	if vars["resource_team"] == "" {
		if m := reTeam.FindStringSubmatch(base); len(m) == 2 {
			cand := m[1]
			if !strings.EqualFold(cand, "DL") && !strings.EqualFold(cand, "Ray") && !strings.EqualFold(cand, "HD") {
				vars["resource_team"] = cand
			}
		}
	}

	// Custom regex match
	if strings.TrimSpace(customRegex) != "" {
		if re, err := regexp.Compile(strings.TrimSpace(customRegex)); err == nil {
			if m := re.FindStringSubmatch(fileName); len(m) > 0 {
				if len(m) > 1 {
					vars["custom_regex_match"] = m[1]
				} else {
					vars["custom_regex_match"] = m[0]
				}
			}
		}
	}

	return vars, forcedTMDB, pm.MediaType
}

func normalizeResourceType(t string) string {
	switch strings.ToLower(t) {
	case "remux":
		return "Remux"
	case "bluray", "blu-ray":
		return "BluRay"
	case "web-dl":
		return "WEB-DL"
	case "webrip":
		return "WEBRip"
	case "hdtv":
		return "HDTV"
	case "iso":
		return "ISO"
	default:
		return t
	}
}

func normalizeEffect(e string) string {
	switch strings.ToLower(e) {
	case "dovi", "dv":
		return "DV"
	case "hdr10+":
		return "HDR10+"
	case "hdr10":
		return "HDR10"
	case "hdr":
		return "HDR"
	case "sdr":
		return "SDR"
	default:
		return strings.ToUpper(e)
	}
}

// computeFirstLetter returns uppercase A-Z (ASCII or CJK common pinyin initial fallback) or '#'.
func computeFirstLetter(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "#"
	}
	for _, r := range title {
		if r >= 'a' && r <= 'z' {
			return string(unicode.ToUpper(r))
		}
		if r >= 'A' && r <= 'Z' {
			return string(r)
		}
		if r >= '0' && r <= '9' {
			return "#"
		}
		if unicode.Is(unicode.Han, r) {
			if ch := hanInitial(r); ch != "" {
				return ch
			}
			return "Z"
		}
	}
	return "#"
}

var commonHanInitials = map[rune]string{
	'钢': "G", '三': "S", '流': "L", '哪': "N", '黑': "H", '复': "F", '阿': "A", '盗': "D",
	'星': "X", '沙': "S", '狂': "K", '庆': "Q", '繁': "F", '漫': "M", '隐': "Y", '白': "B",
	'进': "J", '鬼': "G", '海': "H", '火': "H", '名': "M", '蜡': "L", '哆': "D", '小': "X",
	'大': "D", '中': "Z", '长': "C", '封': "F", '满': "M", '孤': "G", '消': "X", '热': "R",
	'飞': "F", '第': "D", '我': "W", '你': "N", '他': "T", '她': "T", '爱': "A", '生': "S",
	'死': "S", '天': "T", '地': "D", '人': "R", '神': "S", '魔': "M", '龙': "L", '凤': "F",
	'风': "F", '云': "Y", '雨': "Y", '雪': "X", '花': "H", '月': "Y", '红': "H", '蓝': "L",
	'绿': "L", '黄': "H", '金': "J", '银': "Y", '铁': "T", '超': "C", '蜘': "Z", '蝙': "B",
	'美': "M", '雷': "L", '奇': "Q", '毒': "D", '速': "S", '变': "B", '异': "Y", '战': "Z",
}

func hanInitial(r rune) string {
	if v, ok := commonHanInitials[r]; ok {
		return v
	}
	return ""
}

func isBlacklisted(name, blacklist string) bool {
	if strings.TrimSpace(blacklist) == "" {
		return false
	}
	lower := strings.ToLower(name)
	for _, line := range strings.Split(blacklist, "\n") {
		kw := strings.TrimSpace(line)
		if kw == "" || strings.HasPrefix(kw, "#") {
			continue
		}
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
		if re, err := regexp.Compile(kw); err == nil && re.MatchString(name) {
			return true
		}
	}
	return false
}

type Service struct {
	activeRuns atomic.Int32
	store      *store.Store
	drivers    DriverGetter
	log        *logger.Hub
	httpCli    *http.Client
}

func NewService(st *store.Store, drivers DriverGetter, log *logger.Hub) *Service {
	return &Service{
		store:   st,
		drivers: drivers,
		log:     log,
		httpCli: &http.Client{Timeout: 15 * time.Second},
	}
}

type tmdbDetails struct {
	ID               int
	Title            string
	EnTitle          string
	Year             string
	GenreIDs         []string
	OriginCountries  []string
	OriginalLanguage string
}

// DebugFilename simulates recognition, category matching, and rename rendering for any filename.
func (s *Service) DebugFilename(ctx context.Context, fileName string, cfg *model.OrganizeConfig) (*DebugResult, error) {
	return s.debugFilename(ctx, fileName, cfg, nil)
}

func (s *Service) debugFilename(ctx context.Context, fileName string, cfg *model.OrganizeConfig, tmdbRun *organizeTMDBRun) (*DebugResult, error) {
	if cfg == nil {
		var err error
		cfg, err = s.store.GetOrganizeConfig()
		if err != nil {
			return nil, err
		}
	}

	res := &DebugResult{
		OriginalName: fileName,
		Blacklisted:  isBlacklisted(fileName, cfg.Blacklist),
	}

	mergedWords := cfg.CustomWords
	if strings.TrimSpace(cfg.PublicWords) != "" {
		mergedWords = cfg.PublicWords + "\n" + cfg.CustomWords
	}
	vars, forcedTMDB, mediaType := ExtractRichVars(fileName, mergedWords, cfg.CustomRegex, cfg.ExtraTeams)
	res.MediaType = mediaType
	res.RecognitionSrc = "local"

	var genreIDs, countries []string
	origLang := ""

	// 1. GPT Recognition if force mode
	if cfg.GPTMode == "force" && cfg.OpenAIBaseURL != "" {
		if gr, err := s.recognizeWithGPT(ctx, cfg.OpenAIBaseURL, cfg.OpenAIModel, cfg.OpenAIAPIKey, fileName); err == nil {
			vars["title"] = gr.Title
			if gr.EnTitle != "" {
				vars["en_title"] = gr.EnTitle
			}
			if gr.Year != "" {
				vars["year"] = gr.Year
			}
			res.MediaType = gr.MediaType
			if gr.MediaType == "tv" && gr.Season > 0 {
				vars["season_num"] = strconv.Itoa(gr.Season)
				vars["episode_num"] = strconv.Itoa(gr.Episode)
				vars["season_episode"] = fmt.Sprintf("S%02dE%02d", gr.Season, gr.Episode)
			}
			res.RecognitionSrc = "gpt"
		} else {
			res.Warnings = append(res.Warnings, "GPT 识别失败: "+err.Error())
		}
	}

	// 2. Check Recognition Cache (exact key OR enabled TMDB ID / title override)
	cacheKey := strings.ToLower(fmt.Sprintf("%s|%s|%s", res.MediaType, vars["title"], vars["year"]))
	if forcedTMDB > 0 {
		cacheKey = fmt.Sprintf("tmdb:%s:%d", res.MediaType, forcedTMDB)
	}
	cached, err := s.store.GetOrganizeCache(cacheKey)
	if err != nil {
		cached, err = s.store.FindEnabledOrganizeCache(res.MediaType, forcedTMDB, vars["title"])
	}
	if err == nil && cached != nil && cached.Title != "" {
		vars["title"] = cached.Title
		vars["en_title"] = cached.EnTitle
		if cached.Year != "" {
			vars["year"] = cached.Year
		}
		if cached.TMDBID > 0 {
			vars["tmdb_id"] = strconv.Itoa(cached.TMDBID)
		}
		genreIDs = splitCSVUpper(cached.GenreIDs)
		countries = splitCSVUpper(cached.OriginCountry)
		origLang = cached.OriginalLanguage
		res.RecognitionSrc = "cache(" + cached.Source + ")"
	} else {
		// 3. Lookup TMDB (automatically inherits CoreConfig TMDB API Key & language)
		tmdbKey := strings.TrimSpace(cfg.TMDBAPIKey)
		tmdbLang := strings.TrimSpace(cfg.Language)
		if coreCfg, cerr := s.store.GetCoreConfig(); cerr == nil && coreCfg != nil {
			if tmdbKey == "" {
				tmdbKey = strings.TrimSpace(coreCfg.TMDBAPIKey)
			}
			if tmdbLang == "" {
				tmdbLang = strings.TrimSpace(coreCfg.TMDBLanguage)
			}
		}
		if tmdbKey != "" {
			det, lookupErr, fresh := s.organizeTMDBLookup(ctx, tmdbRun, cacheKey, tmdbKey, tmdbLang, res.MediaType, vars["title"], vars["year"], forcedTMDB)
			if lookupErr == nil {
				vars["title"] = det.Title
				vars["en_title"] = det.EnTitle
				if det.Year != "" {
					vars["year"] = det.Year
				}
				vars["tmdb_id"] = strconv.Itoa(det.ID)
				genreIDs = det.GenreIDs
				countries = det.OriginCountries
				origLang = det.OriginalLanguage
				res.RecognitionSrc = "tmdb"
				if fresh {
					_ = s.store.UpsertOrganizeCache(&model.OrganizeCache{
						CacheKey:         cacheKey,
						MediaType:        res.MediaType,
						TMDBID:           det.ID,
						Title:            det.Title,
						EnTitle:          det.EnTitle,
						Year:             det.Year,
						GenreIDs:         strings.Join(det.GenreIDs, ","),
						OriginCountry:    strings.Join(det.OriginCountries, ","),
						OriginalLanguage: det.OriginalLanguage,
						Source:           "tmdb",
					})
				}
			} else {
				res.Warnings = append(res.Warnings, "TMDB 查询失败: "+lookupErr.Error())
				if fresh && s.log != nil {
					s.log.Warn("organizer", "TMDB 查询失败 (%s): %v", vars["title"], lookupErr)
				}
				if cfg.GPTMode == "assist" && cfg.OpenAIBaseURL != "" {
					// Assist mode fallback to GPT
					if gr, gerr := s.recognizeWithGPT(ctx, cfg.OpenAIBaseURL, cfg.OpenAIModel, cfg.OpenAIAPIKey, fileName); gerr == nil {
						vars["title"] = gr.Title
						if gr.EnTitle != "" {
							vars["en_title"] = gr.EnTitle
						}
						if gr.Year != "" {
							vars["year"] = gr.Year
						}
						res.MediaType = gr.MediaType
						res.RecognitionSrc = "gpt-assist"
					}
				}
			}
		} else {
			res.Warnings = append(res.Warnings, "未配置 TMDB API Key，已跳过在线刮削与精准分类")
		}
	}

	vars["first_letter"] = computeFirstLetter(vars["title"])
	res.Vars = vars

	// 4. Match Secondary Category
	catPol, err := ParseCategoryPolicy(cfg.CategoryYAML)
	if err != nil {
		res.Warnings = append(res.Warnings, err.Error())
	} else if matched := catPol.Match(res.MediaType, genreIDs, countries, origLang); matched != nil {
		res.CategoryName = matched.Name
		res.CategoryCID = matched.CID
	}

	// 5. Render Rename Rules
	extSuffix := ""
	if vars["ext"] != "" {
		extSuffix = "." + vars["ext"]
	}
	if res.MediaType == "tv" {
		res.RenderedDir = RenderAdvancedTemplate(cfg.TVDirRule, vars)
		res.RenderedSeason = RenderAdvancedTemplate(cfg.SeasonDirRule, vars)
		res.RenderedFile = RenderAdvancedTemplate(cfg.EpisodeFileRule, vars) + extSuffix
		res.FullTargetPath = path.Join(res.CategoryName, res.RenderedDir, res.RenderedSeason, res.RenderedFile)
	} else {
		res.RenderedDir = RenderAdvancedTemplate(cfg.MovieDirRule, vars)
		res.RenderedFile = RenderAdvancedTemplate(cfg.MovieFileRule, vars) + extSuffix
		res.FullTargetPath = path.Join(res.CategoryName, res.RenderedDir, res.RenderedFile)
	}
	return res, nil
}

func (s *Service) IsRunning() bool { return s.activeRuns.Load() > 0 }

// RunConfiguredOrganize executes the full Auto-Organize pipeline from OrganizeConfig.
func (s *Service) RunConfiguredOrganize(ctx context.Context) (*RunSummary, error) {
	return s.runConfiguredOrganize(ctx, 0, "", "", "")
}

// RunConfiguredFileOrganize retries one file in the configured intake and media library.
func (s *Service) RunConfiguredFileOrganize(ctx context.Context, accountID int64, sourceCID, libraryCID, fileID string) (*RunSummary, error) {
	if accountID <= 0 || sourceCID == "" || libraryCID == "" || fileID == "" {
		return nil, fmt.Errorf("整理重试缺少文件或目录")
	}
	return s.runConfiguredOrganize(ctx, accountID, sourceCID, libraryCID, fileID)
}

func (s *Service) runConfiguredOrganize(ctx context.Context, accountID int64, sourceCID, libraryCID, fileID string) (*RunSummary, error) {
	if !s.activeRuns.CompareAndSwap(0, 1) {
		return nil, fmt.Errorf("自动整理正在运行，请稍后重试")
	}
	defer s.activeRuns.Store(0)
	start := time.Now()
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.SourceCID) == "" {
		return nil, fmt.Errorf("请先在「基础配置」中设置待整理文件夹 cid")
	}
	recogEnabled := true
	if p, perr := s.store.GetPlugin("org_recognition"); perr == nil && p != nil {
		recogEnabled = p.Enabled
	}
	renameEnabled := true
	if p, perr := s.store.GetPlugin("org_rename"); perr == nil && p != nil {
		renameEnabled = p.Enabled
	}
	if !recogEnabled {
		cfgCopy := *cfg
		cfgCopy.MinVideoMB = 0
		cfgCopy.Blacklist = ""
		cfgCopy.CustomWords = ""
		cfgCopy.PublicWords = ""
		cfgCopy.CustomRegex = ""
		cfgCopy.ExtraTeams = ""
		cfg = &cfgCopy
	}
	catEnabled := true
	if p, perr := s.store.GetPlugin("org_category"); perr == nil && p != nil {
		catEnabled = p.Enabled
	}
	washEnabled := true
	if p, perr := s.store.GetPlugin("org_wash"); perr == nil && p != nil {
		washEnabled = p.Enabled
	}

	var catPol *CategoryPolicy
	if catEnabled {
		catPol, err = ParseCategoryPolicy(cfg.CategoryYAML)
		if err != nil {
			return nil, err
		}
	}
	var washPol *WashPolicy
	if washEnabled {
		washPol, err = ParseWashPolicy(cfg.WashYAML)
		if err != nil {
			return nil, err
		}
	}
	mediaRootCID := ""
	if fcfg, ferr := s.store.GetFullSyncConfig(); ferr == nil && fcfg != nil {
		mediaRootCID = strings.TrimSpace(fcfg.RemoteCID)
	}
	if fileID != "" {
		if cfg.AccountID != accountID || cfg.SourceCID != sourceCID || mediaRootCID != libraryCID {
			return nil, fmt.Errorf("待整理或媒体库目录已变化，请核对配置")
		}
		copyCfg := *cfg
		copyCfg.ExistCID, copyCfg.RedundantCID = "", ""
		cfg = &copyCfg
		washEnabled = false
	}
	drv, err := s.drivers.Get(cfg.AccountID)
	if err != nil {
		_ = s.store.UpdateOrganizeRunState("failed", err.Error())
		return nil, err
	}
	return s.runOrganizeWithDriver(ctx, cfg, drv, catEnabled, renameEnabled, washEnabled, catPol, washPol, mediaRootCID, start, fileID)
}

var organizeVideoExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".ts": true, ".mov": true, ".iso": true, ".m2ts": true, ".rmvb": true, ".wmv": true,
}

const (
	organizeRedundantBatchSize      = 100
	organizeRedundantRetryBatchSize = 50
)

func IsVideoFile(name string) bool {
	return organizeVideoExtensions[strings.ToLower(filepath.Ext(name))]
}

func (s *Service) runOrganizeWithDriver(
	ctx context.Context,
	cfg *model.OrganizeConfig,
	drv p115.Driver,
	catEnabled, renameEnabled, washEnabled bool,
	catPol *CategoryPolicy,
	washPol *WashPolicy,
	mediaRootCID string,
	start time.Time,
	onlyFileID string,
) (*RunSummary, error) {
	_ = s.store.UpdateOrganizeRunState("running", "自动整理进行中...")
	sourcePath := strings.TrimSpace(cfg.SourcePath)
	if sourcePath == "" {
		sourcePath = "待整理"
	}
	s.log.Info("organizer", "开始自动整理：待整理根目录 %q (CID=%s)，媒体库 CID=%s", sourcePath, cfg.SourceCID, mediaRootCID)

	minBytes := int64(cfg.MinVideoMB) * 1024 * 1024
	sum := &RunSummary{}
	autoCatCache := make(map[string]string)
	tmdbClient, tmdbBase := s.tmdbClientAndBase()
	tmdbRun := &organizeTMDBRun{client: tmdbClient, base: tmdbBase, requests: make(map[string]*organizeTMDBLookup)}
	targetTree := organizeTargetTree{driver: drv, folders: make(map[string][]p115.FileItem)}

	// BFS collect all files under SourceCID
	type sourceFolder struct {
		cid string
		rel string
	}
	queue := []sourceFolder{{cid: cfg.SourceCID}}
	var visitedSubDirs []sourceFolder
	var redundantFiles []p115.FileItem
	skippedMetadata := 0
	for len(queue) > 0 {
		folder := queue[0]
		queue = queue[1:]
		if folder.rel == "" {
			s.log.Info("organizer", "正在扫描待整理根目录 %q (CID=%s)", sourcePath, folder.cid)
		} else {
			s.log.Info("organizer", "正在扫描待整理子目录 %q (CID=%s，已扫描 %d 个目录、%d 个文件)",
				folder.rel, folder.cid, sum.ScannedDirs, sum.Scanned)
		}
		items, err := drv.ListFiles(ctx, folder.cid)
		if err != nil {
			_ = s.store.UpdateOrganizeRunState("failed", err.Error())
			s.log.Error("organizer", "读取整理来源 %q 失败 (CID=%s): %v", path.Join(sourcePath, folder.rel), folder.cid, err)
			return nil, err
		}
		sum.ScannedDirs++
		var results []*DebugResult
		for index, it := range items {
			if err := ctx.Err(); err != nil {
				_ = s.store.UpdateOrganizeRunState("failed", err.Error())
				return nil, err
			}
			if index%organizeRecognitionBatchSize == 0 {
				batch := items[index:min(index+organizeRecognitionBatchSize, len(items))]
				scrapeStart := time.Now()
				results = s.recognizeOrganizeBatch(ctx, batch, cfg, tmdbRun, onlyFileID, minBytes, organizeRecognitionWorkers)
				sum.ScrapeMs += time.Since(scrapeStart).Milliseconds()
			}
			if onlyFileID != "" && (it.IsDir || it.FileID != onlyFileID) {
				continue
			}
			if it.IsDir {
				sub := sourceFolder{cid: it.FileID, rel: path.Join(folder.rel, it.Name)}
				queue = append(queue, sub)
				visitedSubDirs = append(visitedSubDirs, sub)
				continue
			}
			sum.Scanned++
			if cfg.SkipMetadataFiles {
				switch strings.ToLower(filepath.Ext(it.Name)) {
				case ".jpg", ".jpeg", ".png", ".nfo":
					skippedMetadata++
					sum.Skipped++
					continue
				}
			}
			if !organizeVideoCandidate(it, minBytes) {
				if cfg.RedundantCID != "" {
					redundantFiles = append(redundantFiles, it)
					if len(redundantFiles) == organizeRedundantBatchSize {
						s.moveOrganizeRedundantFiles(ctx, drv, cfg.RedundantCID, redundantFiles, sum)
						redundantFiles = redundantFiles[:0]
					}
				} else {
					sum.Skipped++
				}
				continue
			}

			dbg := results[index%organizeRecognitionBatchSize]
			if dbg == nil || dbg.Blacklisted {
				sum.Skipped++
				continue
			}

			targetRootCID := ""
			if catEnabled {
				targetRootCID = strings.TrimSpace(dbg.CategoryCID)
				if targetRootCID == "" && mediaRootCID != "" {
					// Zero-config fallback: auto-create/reuse category folder (e.g. 外语电影 / 国产剧) inside 115 媒体库
					catFolder := strings.TrimSpace(dbg.CategoryName)
					if catFolder != "" {
						if cachedCID, ok := autoCatCache[catFolder]; ok && cachedCID != "" {
							targetRootCID = cachedCID
						} else if createdCID, cerr := targetTree.ensureDir(ctx, mediaRootCID, catFolder); cerr == nil && createdCID != "" {
							autoCatCache[catFolder] = createdCID
							targetRootCID = createdCID
							s.log.Info("organizer", "已在 115 媒体库下自动关联二级分类目录: %s (CID=%s)", catFolder, createdCID)
						} else if cerr != nil {
							sum.Failed++
							sum.LastError = fmt.Sprintf("创建分类目录「%s」失败: %v", catFolder, cerr)
							s.log.Warn("organizer", "整理失败 [%s]: %s", it.Name, sum.LastError)
							_ = s.store.AddOrganizeRecord(&model.OrganizeRecord{
								RuleID: 1, FileID: it.FileID, SourceName: it.Name, TargetPath: dbg.FullTargetPath,
								MediaType: dbg.MediaType, Title: dbg.Vars["title"], Year: dbg.Vars["year"],
								Status: "failed", ErrorMsg: sum.LastError,
							})
							continue
						}
					} else {
						targetRootCID = mediaRootCID
					}
				}
				if targetRootCID == "" && catPol != nil {
					if cat := catPol.Match(dbg.MediaType, nil, nil, ""); cat != nil && cat.CID != "" {
						targetRootCID = cat.CID
					}
				}
			} else {
				targetRootCID = mediaRootCID
			}
			if targetRootCID == "" {
				sum.Failed++
				errMsg := "未配置 115 媒体库目录或二级分类目标 CID"
				sum.LastError = errMsg
				s.log.Warn("organizer", "整理失败 [%s]: %s", it.Name, errMsg)
				_ = s.store.AddOrganizeRecord(&model.OrganizeRecord{
					RuleID: 1, FileID: it.FileID, SourceName: it.Name, TargetPath: dbg.FullTargetPath,
					MediaType: dbg.MediaType, Title: dbg.Vars["title"], Year: dbg.Vars["year"],
					Status: "failed", ErrorMsg: errMsg,
				})
				continue
			}
			if onlyFileID != "" && targetRootCID != mediaRootCID {
				libraryPath, libErr := drv.GetDirPath(ctx, mediaRootCID)
				targetPath, targetErr := drv.GetDirPath(ctx, targetRootCID)
				root := path.Clean(libraryPath)
				target := path.Clean(targetPath)
				if libErr != nil || targetErr != nil || root == "." || root == "/" || !strings.HasPrefix(target, root+"/") {
					message := "分类目标未确认在当前 115 媒体库内，整理已停止"
					_ = s.store.UpdateOrganizeRunState("failed", message)
					return nil, fmt.Errorf("%s", message)
				}
			}

			// Ensure nested folders (movie dir / tv dir + season dir)
			targetFolderCID := targetRootCID
			if renameEnabled {
				targetFolderCID, err = targetTree.ensureNestedDirs(ctx, targetRootCID, dbg.RenderedDir, dbg.RenderedSeason)
				if err != nil {
					sum.Failed++
					sum.LastError = "创建影片目录失败: " + err.Error()
					s.log.Warn("organizer", "整理失败 [%s]: %s", it.Name, sum.LastError)
					_ = s.store.AddOrganizeRecord(&model.OrganizeRecord{
						RuleID: 1, FileID: it.FileID, SourceName: it.Name, TargetPath: dbg.FullTargetPath,
						MediaType: dbg.MediaType, Title: dbg.Vars["title"], Year: dbg.Vars["year"],
						Status: "failed", ErrorMsg: sum.LastError,
					})
					continue
				}
			}

			// Check for duplicates in target folder -> apply Wash Policy
			existingItems, _ := targetTree.list(ctx, targetFolderCID)
			var dup *p115.FileItem
			for i := range existingItems {
				ex := &existingItems[i]
				if ex.IsDir || !IsVideoFile(ex.Name) {
					continue
				}
				if dbg.MediaType == "movie" || (dbg.Vars["season_episode"] != "" && strings.Contains(strings.ToUpper(ex.Name), strings.ToUpper(dbg.Vars["season_episode"]))) {
					dup = ex
					break
				}
			}

			if dup != nil {
				action := "skip"
				if washEnabled && washPol != nil {
					exVars, _, _ := ExtractRichVars(dup.Name, cfg.CustomWords, cfg.CustomRegex, cfg.ExtraTeams)
					action, _, _ = washPol.Evaluate(dbg.MediaType, dbg.Vars, exVars)
				}
				if action == "replace" {
					if cfg.ExistCID != "" {
						if drv.Move(ctx, []string{dup.FileID}, cfg.ExistCID) == nil {
							targetTree.remove(targetFolderCID, dup.FileID)
						}
					}
					sum.Washed++
				} else {
					if cfg.ExistCID != "" {
						_ = drv.Move(ctx, []string{it.FileID}, cfg.ExistCID)
					}
					sum.Existed++
					_ = s.store.AddOrganizeRecord(&model.OrganizeRecord{
						RuleID: 1, FileID: it.FileID, SourceName: it.Name, TargetPath: dbg.FullTargetPath,
						MediaType: dbg.MediaType, Title: dbg.Vars["title"], Year: dbg.Vars["year"],
						Status: "existed", ErrorMsg: "已存在更高或同级画质",
					})
					s.log.Info("organizer", "已有同级或更高画质，跳过入库 [%s]", it.Name)
					continue
				}
			}

			if err := drv.Move(ctx, []string{it.FileID}, targetFolderCID); err != nil {
				sum.Failed++
				sum.LastError = "移动文件失败: " + err.Error()
				s.log.Warn("organizer", "整理失败 [%s]: %s", it.Name, sum.LastError)
				_ = s.store.AddOrganizeRecord(&model.OrganizeRecord{
					RuleID: 1, FileID: it.FileID, SourceName: it.Name, TargetPath: dbg.FullTargetPath,
					MediaType: dbg.MediaType, Title: dbg.Vars["title"], Year: dbg.Vars["year"],
					Status: "failed", ErrorMsg: sum.LastError,
				})
				continue
			}
			targetFile := it
			if renameEnabled && dbg.RenderedFile != "" && dbg.RenderedFile != it.Name {
				if err := drv.Rename(ctx, it.FileID, dbg.RenderedFile); err != nil {
					s.log.Warn("organizer", "文件已移动，重命名失败 [%s]: %v", it.Name, err)
				} else {
					targetFile.Name = dbg.RenderedFile
				}
			}
			targetTree.add(targetFolderCID, targetFile)
			sum.Organized++
			tmdbID, _ := strconv.Atoi(dbg.Vars["tmdb_id"])
			recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			recordErr := s.store.AddOrganizedMediaRecord(recordCtx, &model.OrganizeRecord{
				RuleID: 1, FileID: it.FileID, SourceName: it.Name, TargetPath: dbg.FullTargetPath,
				MediaType: dbg.MediaType, TMDBID: tmdbID, Title: dbg.Vars["title"], Year: dbg.Vars["year"],
				Status: "done",
			}, cfg.AccountID, mediaRootCID, targetFolderCID)
			cancelRecord()
			if recordErr != nil {
				s.log.Warn("organizer", "已入库，但保存增量同步记录失败 [%s]: %v", it.Name, recordErr)
			}
			s.log.Info("organizer", "已入库 [%s]（本次累计入库 %d 个文件）", it.Name, sum.Organized)
		}
	}

	if len(redundantFiles) > 0 && ctx.Err() == nil {
		s.moveOrganizeRedundantFiles(ctx, drv, cfg.RedundantCID, redundantFiles, sum)
	}
	cleanedEmptyDirs := 0
	if onlyFileID == "" && cfg.CleanEmptyDirs && len(visitedSubDirs) > 0 && ctx.Err() == nil {
		for i := len(visitedSubDirs) - 1; i >= 0; i-- {
			if ctx.Err() != nil {
				break
			}
			sub := visitedSubDirs[i]
			if sub.cid == "" || sub.cid == cfg.SourceCID {
				continue
			}
			children, lerr := drv.ListFiles(ctx, sub.cid)
			if lerr == nil && len(children) == 0 {
				if derr := drv.DeleteFiles(ctx, []string{sub.cid}); derr == nil {
					cleanedEmptyDirs++
				}
			}
		}
		if cleanedEmptyDirs > 0 {
			s.log.Info("organizer", "已自动清理待整理目录中的 %d 个空文件夹", cleanedEmptyDirs)
		}
	}
	if err := ctx.Err(); err != nil {
		_ = s.store.UpdateOrganizeRunState("failed", err.Error())
		return nil, err
	}
	if onlyFileID != "" && sum.Scanned == 0 {
		_ = s.store.UpdateOrganizeRunState("failed", "该文件已不在待整理目录")
		return nil, fmt.Errorf("该文件已不在待整理目录，请刷新进度")
	}
	if skippedMetadata > 0 {
		s.log.Info("organizer", "按文件类型跳过 %d 个 JPG、PNG 或 NFO 附件，文件保留在待整理目录", skippedMetadata)
	}
	sum.DurationMs = time.Since(start).Milliseconds()
	summaryStr := fmt.Sprintf("整理完成: 扫描 %d 个目录、%d 个文件，入库 %d，洗版 %d，已存在 %d，冗余 %d，跳过 %d，失败 %d（识别刮削 %dms，总计 %dms）",
		sum.ScannedDirs, sum.Scanned, sum.Organized, sum.Washed, sum.Existed, sum.Redundant, sum.Skipped, sum.Failed, sum.ScrapeMs, sum.DurationMs)
	_ = s.store.UpdateOrganizeRunState("success", summaryStr)
	s.log.Info("organizer", "%s", summaryStr)
	return sum, nil
}

func (s *Service) moveOrganizeRedundantFiles(ctx context.Context, drv p115.Driver, targetCID string, files []p115.FileItem, sum *RunSummary) {
	if ctx.Err() != nil {
		return
	}
	ids := make([]string, 0, len(files))
	for _, file := range files {
		ids = append(ids, file.FileID)
	}
	start := time.Now()
	moveErr := drv.Move(ctx, ids, targetCID)
	if moveErr == nil {
		sum.Redundant += len(files)
		s.log.Info("organizer", "冗余文件批量移动完成（%d 个，%dms）", len(files), time.Since(start).Milliseconds())
		return
	}
	if ctx.Err() != nil {
		return
	}

	// A failed response can still leave some files at the destination.
	existing, err := drv.ListFiles(ctx, targetCID)
	if err != nil {
		sum.Failed += len(files)
		sum.LastError = fmt.Sprintf("冗余文件批量移动失败，无法核对目标目录: %v（移动错误: %v）", err, moveErr)
		s.log.Warn("organizer", "%s", sum.LastError)
		return
	}
	moved := make(map[string]bool, len(existing))
	for _, file := range existing {
		moved[file.FileID] = true
	}
	pending := make([]p115.FileItem, 0, len(files))
	for _, file := range files {
		if moved[file.FileID] {
			sum.Redundant++
		} else {
			pending = append(pending, file)
		}
	}
	if len(pending) == 0 {
		s.log.Info("organizer", "批量移动返回错误，经核对本批 %d 个冗余文件均已到达目标目录", len(files))
		return
	}
	if len(files) > organizeRedundantRetryBatchSize {
		s.log.Warn("organizer", "冗余文件批量移动返回错误，剩余 %d 个按每批最多 %d 个重试: %v",
			len(pending), organizeRedundantRetryBatchSize, moveErr)
		for batch := range slices.Chunk(pending, organizeRedundantRetryBatchSize) {
			s.moveOrganizeRedundantFiles(ctx, drv, targetCID, batch, sum)
		}
		return
	}
	s.log.Warn("organizer", "冗余文件批量移动返回错误，逐个重试剩余 %d 个文件: %v", len(pending), moveErr)
	for _, file := range pending {
		if ctx.Err() != nil {
			return
		}
		if err := drv.Move(ctx, []string{file.FileID}, targetCID); err != nil {
			sum.Failed++
			sum.LastError = fmt.Sprintf("冗余文件移动失败 [%s]: %v", file.Name, err)
			s.log.Warn("organizer", "%s", sum.LastError)
			continue
		}
		sum.Redundant++
	}
}

type organizeTargetTree struct {
	driver  p115.Driver
	folders map[string][]p115.FileItem
}

func (tree *organizeTargetTree) list(ctx context.Context, cid string) ([]p115.FileItem, error) {
	if items, ok := tree.folders[cid]; ok {
		return items, nil
	}
	items, err := tree.driver.ListFiles(ctx, cid)
	if err == nil {
		tree.folders[cid] = items
	}
	return items, err
}

func (tree *organizeTargetTree) add(cid string, item p115.FileItem) {
	if items, ok := tree.folders[cid]; ok {
		tree.folders[cid] = append(items, item)
	}
}

func (tree *organizeTargetTree) remove(cid, fileID string) {
	items := tree.folders[cid]
	for i, item := range items {
		if item.FileID == fileID {
			tree.folders[cid] = append(items[:i], items[i+1:]...)
			return
		}
	}
}

func (tree *organizeTargetTree) ensureNestedDirs(ctx context.Context, rootCID string, segs ...string) (string, error) {
	cur := rootCID
	for _, seg := range segs {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		next, err := tree.ensureDir(ctx, cur, seg)
		if err != nil {
			return "", err
		}
		cur = next
	}
	return cur, nil
}

func (tree *organizeTargetTree) ensureDir(ctx context.Context, parentCID, name string) (string, error) {
	items, err := tree.list(ctx, parentCID)
	if err == nil {
		for _, it := range items {
			if it.IsDir && strings.EqualFold(it.Name, name) {
				return it.FileID, nil
			}
		}
	}
	cid, err := tree.driver.Mkdir(ctx, parentCID, name)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(cid) == "" {
		delete(tree.folders, parentCID)
		if items2, lerr := tree.list(ctx, parentCID); lerr == nil {
			for _, it := range items2 {
				if it.IsDir && strings.EqualFold(it.Name, name) {
					return it.FileID, nil
				}
			}
		}
	}
	tree.add(parentCID, p115.FileItem{IsDir: true, FileID: cid, Name: name})
	return cid, nil
}

func (s *Service) tmdbClientAndBase() (*http.Client, string) {
	base := "https://api.themoviedb.org"
	cli := s.httpCli
	if coreCfg, err := s.store.GetCoreConfig(); err == nil {
		if strings.TrimSpace(coreCfg.TMDBAPIDomain) != "" {
			base = strings.TrimRight(strings.TrimSpace(coreCfg.TMDBAPIDomain), "/")
		}
		if strings.TrimSpace(coreCfg.HTTPProxy) != "" {
			if pu, err := url.Parse(strings.TrimSpace(coreCfg.HTTPProxy)); err == nil {
				cli = &http.Client{
					Transport: &http.Transport{Proxy: http.ProxyURL(pu)},
					Timeout:   15 * time.Second,
				}
			}
		}
	}
	return cli, base
}

func isTMDBBearerToken(apiKey string) bool {
	k := strings.TrimSpace(apiKey)
	return strings.HasPrefix(k, "eyJ") || strings.Count(k, ".") == 2 || len(k) > 64
}

func newTMDBGetRequest(ctx context.Context, rawURL, apiKey string) (*http.Request, error) {
	k := strings.TrimSpace(apiKey)
	k = strings.TrimPrefix(k, "Bearer ")
	k = strings.TrimSpace(k)
	u := rawURL
	if !isTMDBBearerToken(k) {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + "api_key=" + url.QueryEscape(k)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if isTMDBBearerToken(k) {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	req.Header.Set("Accept", "application/json")
	return req, nil
}

var errTMDBNoMatch = fmt.Errorf("TMDB 未匹配到结果")

func lookupTMDBDetailed(ctx context.Context, cli *http.Client, base, apiKey, lang, mediaType, title, year string, forcedID int) (*tmdbDetails, error) {
	endpoint := "movie"
	if mediaType == "tv" {
		endpoint = "tv"
	}

	if forcedID > 0 {
		return fetchTMDBByID(ctx, cli, base, apiKey, lang, endpoint, forcedID)
	}

	u := fmt.Sprintf("%s/3/search/%s?language=%s&query=%s",
		base, endpoint, url.QueryEscape(lang), url.QueryEscape(title))
	if year != "" {
		if endpoint == "movie" {
			u += "&year=" + url.QueryEscape(year)
		} else {
			u += "&first_air_date_year=" + url.QueryEscape(year)
		}
	}
	req, err := newTMDBGetRequest(ctx, u, apiKey)
	if err != nil {
		return nil, err
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("TMDB HTTP %d（请检查 API Key 或代理设置）", resp.StatusCode)
	}

	var res struct {
		Results []struct {
			ID               int      `json:"id"`
			Title            string   `json:"title"`
			Name             string   `json:"name"`
			OriginalTitle    string   `json:"original_title"`
			OriginalName     string   `json:"original_name"`
			ReleaseDate      string   `json:"release_date"`
			FirstAirDate     string   `json:"first_air_date"`
			GenreIDs         []int    `json:"genre_ids"`
			OriginCountry    []string `json:"origin_country"`
			OriginalLanguage string   `json:"original_language"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if len(res.Results) == 0 {
		return nil, errTMDBNoMatch
	}
	top := res.Results[0]
	out := &tmdbDetails{
		ID:               top.ID,
		Title:            top.Title,
		EnTitle:          top.OriginalTitle,
		OriginCountries:  top.OriginCountry,
		OriginalLanguage: top.OriginalLanguage,
	}
	date := top.ReleaseDate
	if out.Title == "" {
		out.Title = top.Name
		out.EnTitle = top.OriginalName
		date = top.FirstAirDate
	}
	if len(date) >= 4 {
		out.Year = date[:4]
	}
	for _, gid := range top.GenreIDs {
		out.GenreIDs = append(out.GenreIDs, strconv.Itoa(gid))
	}
	return out, nil
}

func fetchTMDBByID(ctx context.Context, cli *http.Client, base, apiKey, lang, endpoint string, id int) (*tmdbDetails, error) {
	u := fmt.Sprintf("%s/3/%s/%d?language=%s",
		base, endpoint, id, url.QueryEscape(lang))
	req, err := newTMDBGetRequest(ctx, u, apiKey)
	if err != nil {
		return nil, err
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("TMDB HTTP %d（请检查 API Key 或代理设置）", resp.StatusCode)
	}
	var d struct {
		ID               int      `json:"id"`
		Title            string   `json:"title"`
		Name             string   `json:"name"`
		OriginalTitle    string   `json:"original_title"`
		OriginalName     string   `json:"original_name"`
		ReleaseDate      string   `json:"release_date"`
		FirstAirDate     string   `json:"first_air_date"`
		OriginalLanguage string   `json:"original_language"`
		OriginCountry    []string `json:"origin_country"`
		Genres           []struct {
			ID int `json:"id"`
		} `json:"genres"`
		ProductionCountries []struct {
			ISO string `json:"iso_3166_1"`
		} `json:"production_countries"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		return nil, err
	}
	if d.ID == 0 {
		return nil, fmt.Errorf("TMDB ID=%d 未找到", id)
	}
	out := &tmdbDetails{
		ID:               d.ID,
		Title:            d.Title,
		EnTitle:          d.OriginalTitle,
		OriginCountries:  d.OriginCountry,
		OriginalLanguage: d.OriginalLanguage,
	}
	date := d.ReleaseDate
	if out.Title == "" {
		out.Title = d.Name
		out.EnTitle = d.OriginalName
		date = d.FirstAirDate
	}
	if len(date) >= 4 {
		out.Year = date[:4]
	}
	for _, g := range d.Genres {
		out.GenreIDs = append(out.GenreIDs, strconv.Itoa(g.ID))
	}
	if len(out.OriginCountries) == 0 {
		for _, pc := range d.ProductionCountries {
			out.OriginCountries = append(out.OriginCountries, pc.ISO)
		}
	}
	return out, nil
}

// Legacy RunRule kept for backward compatibility.
func (s *Service) RunRule(ctx context.Context, ruleID int64, dryRun bool) ([]model.OrganizeRecord, error) {
	if _, err := s.RunConfiguredOrganize(ctx); err != nil {
		return nil, err
	}
	return s.store.ListOrganizeRecords(50)
}
