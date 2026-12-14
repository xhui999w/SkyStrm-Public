package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"skystrm/internal/store"
)

var (
	syValidSourcePriorities = map[string]bool{
		"": true, "cloud_first": true, "quality_first": true, "pt_first": true, "cloud_only": true, "pt_only": true,
	}
	syValidResolutions = map[string]bool{
		"2160p": true, "1080p": true, "720p": true,
	}
	syValidMinResolutions = map[string]bool{
		"": true, "2160p": true, "1080p": true, "720p": true,
	}
	syValidQualities = map[string]bool{
		"remux": true, "bluray": true, "webdl": true, "dolby": true, "hdr": true, "zhsub": true,
	}
	syValidCloudSources = map[string]bool{
		"pansou": true, "tg": true,
	}
	syValidSortKeys = map[string]bool{
		"source": true, "free": true, "quality": true, "seeders": true, "size": true,
	}

	syReRes2160 = regexp.MustCompile(`(?i)(?:\b2160[pi]\b|\b4k\b|\buhd\b)`)
	syReRes1080 = regexp.MustCompile(`(?i)\b1080[pi]\b`)
	syReRes720  = regexp.MustCompile(`(?i)\b720[pi]\b`)
	syReRes480  = regexp.MustCompile(`(?i)(?:\b480[pi]\b|\b576[pi]\b|\bdvdrip\b)`)
	syReQualMap = map[string]*regexp.Regexp{
		"remux":    regexp.MustCompile(`(?i)\bremux\b`),
		"blu":      regexp.MustCompile(`(?i)(?:\bbdmv\b|(?:^|[^a-z])iso(?:$|[^a-z])|原盘|蓝光原盘)`),
		"bluray":   regexp.MustCompile(`(?i)(?:\bblu[\s.-]?ray\b|\bbdmv\b|\bbdrip\b|原盘|蓝光)`),
		"uhd":      regexp.MustCompile(`(?i)(?:\buhd\b|4k原盘|2160p.*(?:bluray|bdmv|原盘))`),
		"webdl":    regexp.MustCompile(`(?i)(?:\bweb[\s.-]?dl\b|\bweb\b)`),
		"webrip":   regexp.MustCompile(`(?i)\bweb[\s.-]?rip\b`),
		"hdtv":     regexp.MustCompile(`(?i)\bhdtv\b`),
		"dolby":    regexp.MustCompile(`(?i)(?:dolby[\s.-]?vision|\bdovi\b|\bdv\b|杜比视界)`),
		"atmos":    regexp.MustCompile(`(?i)(?:dolby[\s.-]?atmos|\batmos\b|杜比全景声|全景声)`),
		"dtsx":     regexp.MustCompile(`(?i)(?:dts[\s.:-]?x\b)`),
		"truehd":   regexp.MustCompile(`(?i)(?:\btrue[\s.-]?hd\b)`),
		"dtshdma":  regexp.MustCompile(`(?i)(?:dts[\s.-]?hd(?:[\s.-]?ma)?\b)`),
		"lpcm":     regexp.MustCompile(`(?i)\bl?pcm\b`),
		"ddp":      regexp.MustCompile(`(?i)(?:\bddp\b|\bdd\+|e-?ac-?3\b)`),
		"dts":      regexp.MustCompile(`(?i)\bdts\b`),
		"ac3":      regexp.MustCompile(`(?i)(?:\bac-?3\b|\bdd5\.1\b|\bdd2\.0\b)`),
		"ch71":     regexp.MustCompile(`(?i)(?:^|[^0-9])7\.1(?:$|[^0-9])`),
		"ch51":     regexp.MustCompile(`(?i)(?:^|[^0-9])5\.1(?:$|[^0-9])`),
		"ch20":     regexp.MustCompile(`(?i)(?:^|[^0-9])2\.0(?:$|[^0-9])`),
		"hdr":      regexp.MustCompile(`(?i)(?:\bhdr10\+?\b|\bhdr\b|\bhlg\b)`),
		"hdr10p":   regexp.MustCompile(`(?i)(?:hdr10\+|hdr10[\s.-]?plus)`),
		"sdr":      regexp.MustCompile(`(?i)\bsdr\b`),
		"3d":       regexp.MustCompile(`(?i)(?:\b3d\b|\bhsbs\b|\bhou\b|\bmvc\b|左右3d|上下3d)`),
		"h265":     regexp.MustCompile(`(?i)(?:\bh\.?265\b|\bx265\b|\bhevc\b)`),
		"h264":     regexp.MustCompile(`(?i)(?:\bh\.?264\b|\bx264\b|\bavc\b)`),
		"12bit":    regexp.MustCompile(`(?i)\b12[\s.-]?bit\b`),
		"10bit":    regexp.MustCompile(`(?i)(?:\b10[\s.-]?bit\b|\bhi10p\b|\bmain10\b)`),
		"60fps":    regexp.MustCompile(`(?i)(?:60\s*fps|60帧|高帧)`),
		"proper":   regexp.MustCompile(`(?i)(?:\bproper\b|\brepack\b|修正版)`),
		"specsub":  regexp.MustCompile(`(?i)(?:特效字幕|特效|双语特效|\bass\b|\bssa\b)`),
		"zhsub":    regexp.MustCompile(`(?i)(?:中字|中英|双语|简繁|简体|繁体|特效字幕|\bchs\b|\bcht\b|\bzh-?cn\b)`),
		"engsub":   regexp.MustCompile(`(?i)(?:英字|英文字幕|\beng[\s.-]?sub\b)`),
		"cnvo":     regexp.MustCompile(`(?i)(?:国语|国配|国粤|中配|普通话|\bmandarin\b)`),
		"hkvo":     regexp.MustCompile(`(?i)(?:粤语|粤配|国粤|\bcantonese\b)`),
		"official": regexp.MustCompile(`(?i)(?:官种|官组|-(?:ourbits|hdhome|hdsky|chd|mteam|ttg|wiki|frds|ssd|cmct|pter|audiences|hhweb|pigoweb|ubits|ade|hdctv)\b)`),
		// File container / disc formats
		"mkv":  regexp.MustCompile(`(?i)(?:\.mkv\b|(?:^|[^a-z])mkv(?:$|[^a-z]))`),
		"mp4":  regexp.MustCompile(`(?i)(?:\.mp4\b|(?:^|[^a-z])mp4(?:$|[^a-z]))`),
		"iso":  regexp.MustCompile(`(?i)(?:\.iso\b|(?:^|[^a-z])iso(?:$|[^a-z]))`),
		"bdmv": regexp.MustCompile(`(?i)(?:^|[^a-z])bdmv(?:$|[^a-z])`),
		"m2ts": regexp.MustCompile(`(?i)(?:\.m2ts\b|(?:^|[^a-z])m2ts(?:$|[^a-z]))`),
		"ts":   regexp.MustCompile(`(?i)(?:\.ts\b|(?:^|[^a-z])(?:mpeg)?ts(?:$|[^a-z]))`),
		"avi":  regexp.MustCompile(`(?i)(?:\.avi\b|(?:^|[^a-z])avi(?:$|[^a-z]))`),
		// Reserved music tokens (backend standby)
		"hires":    regexp.MustCompile(`(?i)(?:hi[\s.-]?res|24\s*bit|96\s*khz|192\s*khz|\bdsd\b)`),
		"lossless": regexp.MustCompile(`(?i)(?:无损|lossless|\bflac\b|\balac\b|\bape\b|\bwav\b|\bdsd\b)`),
		"flac":     regexp.MustCompile(`(?i)\bflac\b`),
		"alac":     regexp.MustCompile(`(?i)\balac\b`),
		"ape":      regexp.MustCompile(`(?i)\bape\b`),
		"wav":      regexp.MustCompile(`(?i)\bwav\b`),
		"dsd":      regexp.MustCompile(`(?i)(?:\bdsd\b|\bdsf\b|\bdff\b)`),
		"mp3":      regexp.MustCompile(`(?i)\bmp3\b`),
		"aac":      regexp.MustCompile(`(?i)\baac\b`),
		"opus":     regexp.MustCompile(`(?i)\bopus\b`),
		"br320":    regexp.MustCompile(`(?i)(?:320\s*k|\bflac\b|\balac\b|\bape\b|\bwav\b|\bdsd\b)`),
		"br256":    regexp.MustCompile(`(?i)(?:(?:256|320)\s*k|\bflac\b|\balac\b|\bape\b|\bwav\b|\bdsd\b)`),
		"br192":    regexp.MustCompile(`(?i)(?:(?:192|256|320)\s*k|\bflac\b|\balac\b|\bape\b|\bwav\b|\bdsd\b)`),
	}
)

var syDefaultSortOrder = []string{"source", "free", "quality", "seeders", "size"}
var syAllCloudSources = []string{"pansou", "tg"}
var syDefaultCloudPriority = []string{"pansou", "tg"}

func sanitizeCloudPriority(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, 5)
	for _, grp := range in {
		parts := strings.Split(grp, "|")
		clean := make([]string, 0, len(parts))
		for _, p := range parts {
			k := strings.ToLower(strings.TrimSpace(p))
			if k == "" || !syValidCloudSources[k] || seen[k] {
				continue
			}
			seen[k] = true
			clean = append(clean, k)
		}
		if len(clean) > 0 {
			out = append(out, strings.Join(clean, "|"))
		}
	}
	return out
}

func syCloudSourceKey(source string) string {
	s := strings.ToLower(strings.TrimSpace(source))
	switch {
	case strings.HasPrefix(s, "pansou"):
		return "pansou"
	case strings.HasPrefix(s, "tg"):
		return "tg"
	default:
		return ""
	}
}

func syCloudSourceScore(source string, priority []string) int {
	key := syCloudSourceKey(source)
	if key == "" {
		return 0
	}
	if len(priority) == 0 {
		priority = syDefaultCloudPriority
	}
	n := len(priority)
	for i, grp := range priority {
		for _, p := range strings.Split(grp, "|") {
			if strings.TrimSpace(strings.ToLower(p)) == key {
				return n - i
			}
		}
	}
	return 0
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// syTermContains matches a keyword in a lowercased text. For short pure-ASCII-letter
// terms (length 2..4, e.g. "iso", "ts", "tc", "cam", "avi", "bdmv"), it enforces
// non-ASCII-letter boundaries so words like "Episode" or "DTS" do not falsely match.
func syTermContains(valueLower, termLower string) bool {
	if termLower == "" {
		return true
	}
	pureShortAlpha := len(termLower) >= 2 && len(termLower) <= 4
	if pureShortAlpha {
		for i := 0; i < len(termLower); i++ {
			if !isASCIILetter(termLower[i]) {
				pureShortAlpha = false
				break
			}
		}
	}
	if !pureShortAlpha {
		return strings.Contains(valueLower, termLower)
	}
	offset := 0
	for offset <= len(valueLower)-len(termLower) {
		idx := strings.Index(valueLower[offset:], termLower)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(termLower)
		leftOK := start == 0 || !isASCIILetter(valueLower[start-1])
		rightOK := end == len(valueLower) || !isASCIILetter(valueLower[end])
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
	return false
}

func sySplitKeywords(input string) []string {
	parts := strings.FieldsFunc(input, func(r rune) bool {
		return r == ';' || r == '；' || r == ',' || r == '，' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if w := strings.TrimSpace(p); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func syKeywordMatchExplain(value, include, exclude string) (bool, string) {
	lower := strings.ToLower(value)
	for _, word := range sySplitKeywords(include) {
		if !syTermContains(lower, strings.ToLower(word)) {
			return false, fmt.Sprintf("缺少必含词「%s」", word)
		}
	}
	for _, word := range sySplitKeywords(exclude) {
		if syTermContains(lower, strings.ToLower(word)) {
			return false, fmt.Sprintf("命中排除词「%s」", word)
		}
	}
	return true, ""
}

func sanitizeStringSlice(in []string, allowed map[string]bool) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		k := strings.ToLower(strings.TrimSpace(v))
		if k == "" || !allowed[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

func sanitizeInt64Slice(in []int64, maxLen int) []int64 {
	if len(in) == 0 {
		return nil
	}
	out := make([]int64, 0, len(in))
	seen := make(map[int64]bool, len(in))
	for _, id := range in {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if maxLen > 0 && len(out) >= maxLen {
			break
		}
	}
	return out
}

func syRuleEnabled(rule *store.SYRule) bool {
	return rule != nil && (rule.Enabled == nil || *rule.Enabled)
}

func syNormalizeMinResolution(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "4k" || s == "2160" {
		return "2160p"
	}
	if s == "1080" {
		return "1080p"
	}
	if s == "720" {
		return "720p"
	}
	return s
}

func validateAndNormalizeSYRule(rule *store.SYRule) error {
	rule.Name = strings.TrimSpace(rule.Name)
	rule.Description = strings.TrimSpace(rule.Description)
	if rule.Name == "" || utf8.RuneCountInString(rule.Name) > 120 || utf8.RuneCountInString(rule.Description) > 500 ||
		utf8.RuneCountInString(rule.Include) > 1000 || utf8.RuneCountInString(rule.Exclude) > 1000 {
		return errors.New("规则名称或关键词不合法")
	}
	rule.SourcePriority = strings.ToLower(strings.TrimSpace(rule.SourcePriority))
	if !syValidSourcePriorities[rule.SourcePriority] {
		return errors.New("规则来源优先级无效")
	}
	rule.MinResolution = syNormalizeMinResolution(rule.MinResolution)
	if !syValidMinResolutions[rule.MinResolution] {
		return errors.New("最低分辨率配置无效")
	}
	rule.Resolutions = sanitizeStringSlice(rule.Resolutions, syValidResolutions)
	rule.Qualities = sanitizeStringSlice(rule.Qualities, syValidQualities)
	rule.CloudSources = sanitizeStringSlice(rule.CloudSources, syValidCloudSources)
	rule.SortOrder = sanitizeStringSlice(rule.SortOrder, syValidSortKeys)
	rule.PTSiteIDs = sanitizeInt64Slice(rule.PTSiteIDs, 100)
	if rule.MinSeeders < 0 {
		rule.MinSeeders = 0
	}
	if rule.MinSizeGB < 0 {
		rule.MinSizeGB = 0
	}
	if rule.MaxSizeGB < 0 {
		rule.MaxSizeGB = 0
	}
	if rule.MaxSizeGB > 0 && rule.MinSizeGB > rule.MaxSizeGB {
		return errors.New("规则体积范围无效：最小体积不能大于最大体积")
	}
	rule.RuleMode = strings.ToLower(strings.TrimSpace(rule.RuleMode))
	if rule.RuleMode != "" && rule.RuleMode != "matrix" && rule.RuleMode != "tiers" {
		return errors.New("规则模式无效")
	}
	if len(rule.DimensionRanks) > 30 {
		return errors.New("维度排序表最多支持 30 个维度")
	}
	if len(rule.DimensionRanks) > 0 {
		cleanedDims := make([]store.SYDimensionRank, 0, len(rule.DimensionRanks))
		for _, d := range rule.DimensionRanks {
			key := strings.ToLower(strings.TrimSpace(d.Key))
			if key == "" {
				continue
			}
			name := strings.TrimSpace(d.Name)
			if utf8.RuneCountInString(name) > 40 {
				name = string([]rune(name)[:40])
			}
			order := make([]string, 0, len(d.Order))
			for _, g := range d.Order {
				parts := strings.Split(g, "|")
				cleanParts := make([]string, 0, len(parts))
				for _, p := range parts {
					if u := strings.ToUpper(strings.TrimSpace(p)); u != "" {
						cleanParts = append(cleanParts, u)
					}
				}
				if len(cleanParts) > 0 {
					order = append(order, strings.Join(cleanParts, "|"))
				}
			}
			excl := make([]string, 0, len(d.Excluded))
			seenExcl := make(map[string]bool, len(d.Excluded))
			for _, e := range d.Excluded {
				if u := strings.ToUpper(strings.TrimSpace(e)); u != "" && !seenExcl[u] {
					seenExcl[u] = true
					excl = append(excl, u)
				}
			}
			cleanedDims = append(cleanedDims, store.SYDimensionRank{
				Key:      key,
				Name:     name,
				Enabled:  d.Enabled,
				Order:    order,
				Excluded: excl,
			})
		}
		rule.DimensionRanks = cleanedDims
	}
	if len(rule.TierItems) > 120 || len(rule.PriorityTiers) > 120 {
		return errors.New("单个规则组最多支持 120 个优先级档位")
	}
	if len(rule.TierItems) > 0 {
		cleaned := make([]store.SYPriorityTier, 0, len(rule.TierItems))
		legacy := make([]string, 0, len(rule.TierItems))
		for _, item := range rule.TierItems {
			name := strings.TrimSpace(item.Name)
			if utf8.RuneCountInString(name) > 80 {
				name = string([]rune(name)[:80])
			}
			toks := make([]string, 0, len(item.Tokens))
			seenTok := make(map[string]bool, len(item.Tokens))
			for _, t := range item.Tokens {
				norm := strings.ToUpper(strings.TrimSpace(t))
				if norm == "" || seenTok[norm] {
					continue
				}
				seenTok[norm] = true
				toks = append(toks, norm)
			}
			cleaned = append(cleaned, store.SYPriorityTier{
				Name:    name,
				Enabled: item.Enabled,
				Tokens:  toks,
			})
			enabled := item.Enabled == nil || *item.Enabled
			if enabled && len(toks) > 0 {
				legacy = append(legacy, strings.Join(toks, " & "))
			}
		}
		rule.TierItems = cleaned
		rule.PriorityTiers = legacy
	}
	return nil
}

func validateAndNormalizeSYStrategy(settings *store.SYSettings) error {
	settings.DefaultRule = strings.TrimSpace(settings.DefaultRule)
	settings.MovieDefaultRule = strings.TrimSpace(settings.MovieDefaultRule)
	settings.TVDefaultRule = strings.TrimSpace(settings.TVDefaultRule)
	settings.SubSourcePriority = strings.ToLower(strings.TrimSpace(settings.SubSourcePriority))
	if !syValidSourcePriorities[settings.SubSourcePriority] {
		return errors.New("订阅来源优先级无效")
	}
	settings.SubCloudSources = sanitizeStringSlice(settings.SubCloudSources, syValidCloudSources)
	settings.SubCloudPriority = sanitizeCloudPriority(settings.SubCloudPriority)
	settings.SubSortOrder = sanitizeStringSlice(settings.SubSortOrder, syValidSortKeys)
	settings.SubPTSiteIDs = sanitizeInt64Slice(settings.SubPTSiteIDs, 100)
	settings.SubPTNonFreeSiteIDs = sanitizeInt64Slice(settings.SubPTNonFreeSiteIDs, 100)
	if settings.SubPTMinFreeHours < 0 {
		settings.SubPTMinFreeHours = 0
	}
	if settings.SubPTMinFreeHours > 168 {
		settings.SubPTMinFreeHours = 168
	}
	return nil
}

type syTierSpec struct {
	DisplayIndex int // 1-based position in rule list
	Name         string
	Tokens       []string
}

func syEffectiveTierSpecs(rule *store.SYRule) []syTierSpec {
	if rule == nil {
		return nil
	}
	if len(rule.TierItems) > 0 {
		out := make([]syTierSpec, 0, len(rule.TierItems))
		for i, item := range rule.TierItems {
			if item.Enabled != nil && !*item.Enabled {
				continue
			}
			toks := make([]string, 0, len(item.Tokens))
			for _, t := range item.Tokens {
				if s := strings.TrimSpace(t); s != "" {
					toks = append(toks, s)
				}
			}
			if len(toks) == 0 {
				continue
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = fmt.Sprintf("优先级 %02d", i+1)
			}
			out = append(out, syTierSpec{
				DisplayIndex: i + 1,
				Name:         name,
				Tokens:       toks,
			})
		}
		return out
	}
	if len(rule.PriorityTiers) == 0 {
		return nil
	}
	out := make([]syTierSpec, 0, len(rule.PriorityTiers))
	for i, raw := range rule.PriorityTiers {
		parts := strings.Split(raw, "&")
		toks := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				toks = append(toks, s)
			}
		}
		if len(toks) == 0 {
			continue
		}
		out = append(out, syTierSpec{
			DisplayIndex: i + 1,
			Name:         fmt.Sprintf("优先级 %02d", i+1),
			Tokens:       toks,
		})
	}
	return out
}

type syEffectiveStrategy struct {
	Rule             *store.SYRule
	HasRule          bool
	RuleDisabled     bool
	SourcePriority   string
	CloudSources     map[string]bool
	CloudPriority    []string
	PTSiteIDs        []int64
	PTEnabled        bool
	OnlyFree         bool
	PTMinFreeHours   int
	PTNonFreeSiteIDs []int64
	MinSeeders       int
	MinSizeGB        float64
	MaxSizeGB        float64
	MinResolution    string
	StrictTierMatch  bool
	Resolutions      []string
	Qualities        []string
	RequireQuality   bool
	SortOrder        []string
	SkipInLibrary    bool
	AutoPushQB       bool
}

func resolveSYEffectiveStrategy(settings store.SYSettings, details store.SYSubscriptionDetails, mediaKind ...string) syEffectiveStrategy {
	eff := syEffectiveStrategy{
		SourcePriority:   "cloud_first",
		CloudSources:     make(map[string]bool, 5),
		CloudPriority:    settings.SubCloudPriority,
		SortOrder:        syDefaultSortOrder,
		SkipInLibrary:    settings.SkipInLibrary == nil || *settings.SkipInLibrary,
		AutoPushQB:       settings.SubAutoPushQB,
		OnlyFree:         settings.SubPTOnlyFree,
		PTMinFreeHours:   settings.SubPTMinFreeHours,
		PTNonFreeSiteIDs: settings.SubPTNonFreeSiteIDs,
	}
	if len(eff.CloudPriority) == 0 {
		eff.CloudPriority = syDefaultCloudPriority
	}

	if settings.SubSourcePriority != "" {
		eff.SourcePriority = settings.SubSourcePriority
	}
	if len(settings.SubSortOrder) > 0 {
		eff.SortOrder = settings.SubSortOrder
	}

	kind := ""
	if len(mediaKind) > 0 {
		kind = strings.ToLower(strings.TrimSpace(mediaKind[0]))
	}
	ruleName := strings.TrimSpace(details.Rule)
	if ruleName == "" {
		if kind == "movie" && strings.TrimSpace(settings.MovieDefaultRule) != "" {
			ruleName = strings.TrimSpace(settings.MovieDefaultRule)
		} else if kind == "tv" && strings.TrimSpace(settings.TVDefaultRule) != "" {
			ruleName = strings.TrimSpace(settings.TVDefaultRule)
		} else {
			ruleName = strings.TrimSpace(settings.DefaultRule)
		}
	}
	if ruleName != "" {
		for i := range settings.Rules {
			if settings.Rules[i].Name == ruleName {
				r := settings.Rules[i]
				if syRuleEnabled(&r) {
					eff.Rule = &r
					eff.HasRule = true
				} else {
					eff.RuleDisabled = true
				}
				break
			}
		}
	}

	// Cloud sources: rule override -> global SubCloudSources -> all 5
	cloudList := settings.SubCloudSources
	if eff.HasRule && len(eff.Rule.CloudSources) > 0 {
		cloudList = eff.Rule.CloudSources
	}
	if len(cloudList) == 0 {
		cloudList = syAllCloudSources
	}
	for _, src := range cloudList {
		eff.CloudSources[src] = true
	}

	// PT site IDs: per-subscription -> rule -> global SubPTSiteIDs
	if len(details.PTSiteIDs) > 0 {
		eff.PTSiteIDs = details.PTSiteIDs
	} else if eff.HasRule && len(eff.Rule.PTSiteIDs) > 0 {
		eff.PTSiteIDs = eff.Rule.PTSiteIDs
	} else if len(settings.SubPTSiteIDs) > 0 {
		eff.PTSiteIDs = settings.SubPTSiteIDs
	}

	if eff.HasRule {
		if eff.Rule.SourcePriority != "" {
			eff.SourcePriority = eff.Rule.SourcePriority
		}
		if eff.Rule.OnlyFree {
			eff.OnlyFree = true
		}
		eff.MinSeeders = eff.Rule.MinSeeders
		eff.MinSizeGB = eff.Rule.MinSizeGB
		eff.MaxSizeGB = eff.Rule.MaxSizeGB
		eff.MinResolution = syNormalizeMinResolution(eff.Rule.MinResolution)
		eff.StrictTierMatch = eff.Rule.StrictTierMatch
		eff.Resolutions = eff.Rule.Resolutions
		eff.Qualities = eff.Rule.Qualities
		eff.RequireQuality = eff.Rule.RequireQuality
		if len(eff.Rule.SortOrder) > 0 {
			eff.SortOrder = eff.Rule.SortOrder
		}
	}

	eff.PTEnabled = eff.SourcePriority != "cloud_only" && (len(eff.PTSiteIDs) > 0 || eff.SourcePriority == "pt_only")
	return eff
}

func (e syEffectiveStrategy) allowCloudSource(src string) bool {
	if e.SourcePriority == "pt_only" {
		return false
	}
	return e.CloudSources[src]
}

func syIsPTFree(promo string) bool {
	p := strings.ToLower(strings.TrimSpace(promo))
	return p == "free" || p == "2xfree"
}

var (
	syReRemainDays  = regexp.MustCompile(`(?i)(\d+)\s*(?:天|日|d(?:ays?)?)`)
	syReRemainHours = regexp.MustCompile(`(?i)(\d+)\s*(?:小时|时|h(?:ours?|rs?)?)`)
	syReRemainMins  = regexp.MustCompile(`(?i)(\d+)\s*(?:分钟|分|m(?:ins?)?)`)
)

// syPTFreeRemainingHours parses remaining free duration from PromoRemain / PromoEndTime.
func syPTFreeRemainingHours(promo, remain, endTime string) (hours float64, permanent bool, known bool) {
	if !syIsPTFree(promo) {
		return 0, false, false
	}
	r := strings.ToLower(strings.TrimSpace(remain))
	if strings.Contains(r, "永久") || strings.Contains(r, "forever") || strings.Contains(r, "permanent") {
		return 999999, true, true
	}
	if end := strings.TrimSpace(endTime); end != "" {
		layouts := []string{
			time.RFC3339,
			"2006-01-02 15:04:05",
			"2006-01-02 15:04",
			"2006/01/02 15:04:05",
		}
		for _, layout := range layouts {
			if t, err := time.ParseInLocation(layout, end, time.Local); err == nil {
				return time.Until(t).Hours(), false, true
			}
		}
	}
	if r != "" {
		var total float64
		matched := false
		if m := syReRemainDays.FindStringSubmatch(r); len(m) == 2 {
			var d float64
			fmt.Sscanf(m[1], "%f", &d)
			total += d * 24
			matched = true
		}
		if m := syReRemainHours.FindStringSubmatch(r); len(m) == 2 {
			var h float64
			fmt.Sscanf(m[1], "%f", &h)
			total += h
			matched = true
		}
		if m := syReRemainMins.FindStringSubmatch(r); len(m) == 2 {
			var mins float64
			fmt.Sscanf(m[1], "%f", &mins)
			total += mins / 60.0
			matched = true
		}
		if matched {
			return total, false, true
		}
	}
	return 0, false, false
}

// syIsPTValidFree checks whether a PT torrent counts as Free under minHours.
// When minHours > 0, remaining free time MUST be strictly greater than minHours
// (equal to minHours or unknown does NOT qualify as free).
func syIsPTValidFree(promo, remain, endTime string, minHours int) bool {
	if !syIsPTFree(promo) {
		return false
	}
	if minHours <= 0 {
		return true
	}
	h, permanent, known := syPTFreeRemainingHours(promo, remain, endTime)
	if permanent {
		return true
	}
	return known && h > float64(minHours)
}

func syPromoScore(promo string) int {
	switch strings.ToLower(strings.TrimSpace(promo)) {
	case "2xfree":
		return 3
	case "free":
		return 2
	case "50%", "2x50%", "30%":
		return 1
	default:
		return 0
	}
}

func syDetectResolution(text string) string {
	if syReRes2160.MatchString(text) {
		return "2160p"
	}
	if syReRes1080.MatchString(text) {
		return "1080p"
	}
	if syReRes720.MatchString(text) {
		return "720p"
	}
	if syReRes480.MatchString(text) {
		return "480p"
	}
	return ""
}

func syResolutionWeight(res string) int {
	switch res {
	case "2160p":
		return 4
	case "1080p":
		return 3
	case "720p":
		return 2
	case "480p":
		return 1
	default:
		return 0
	}
}

func syMinResolutionCheck(text, minRes string) (bool, string) {
	minRes = syNormalizeMinResolution(minRes)
	reqWeight := syResolutionWeight(minRes)
	if reqWeight == 0 {
		return true, ""
	}
	detected := syDetectResolution(text)
	detWeight := syResolutionWeight(detected)
	// Keep resources whose title doesn't declare resolution unless explicitly lower
	if detWeight == 0 || detWeight >= reqWeight {
		return true, ""
	}
	return false, fmt.Sprintf("分辨率 %s 低于最低要求 %s", strings.ToUpper(detected), strings.ToUpper(minRes))
}

func syResolutionRank(text string, prefs []string) (rank int, explicitMismatch bool) {
	detected := syDetectResolution(text)
	if len(prefs) == 0 {
		switch detected {
		case "2160p":
			return 3, false
		case "1080p":
			return 2, false
		case "720p":
			return 1, false
		default:
			return 0, false
		}
	}
	for i, pref := range prefs {
		if detected == pref {
			return len(prefs) - i + 1, false
		}
	}
	if detected != "" {
		return 0, true
	}
	return 0, false
}

func syQualityTagCount(text string, prefs []string) int {
	if len(prefs) == 0 {
		score := 0
		for _, tag := range []string{"remux", "bluray", "dolby", "hdr", "zhsub"} {
			if re := syReQualMap[tag]; re != nil && re.MatchString(text) {
				score++
			}
		}
		return score
	}
	score := 0
	for _, tag := range prefs {
		if re := syReQualMap[tag]; re != nil && re.MatchString(text) {
			score++
		}
	}
	return score
}

// syFineQualityScore computes an intra-tier micro-score (0..~210) so that among
// resources matching the same priority tier & resolution, higher-craft releases
// automatically float to the top without ever overriding a 1000-point priority tier.
func syFineQualityScore(text string) int {
	score := 0
	// 1. Subtitle: 特效字幕 > 普通中文字幕 > 英文字幕
	if syReQualMap["specsub"].MatchString(text) {
		score += 30
	} else if syReQualMap["zhsub"].MatchString(text) {
		score += 22
	} else if syReQualMap["engsub"].MatchString(text) {
		score += 8
	}
	// 2. Source quality: REMUX > 蓝光原盘(ISO/BDMV) > BluRay 压制 > WEB-DL > WEBRip > HDTV
	switch {
	case syReQualMap["remux"].MatchString(text):
		score += 40
	case syReQualMap["blu"].MatchString(text):
		score += 34
	case syReQualMap["bluray"].MatchString(text):
		score += 28
	case syReQualMap["webdl"].MatchString(text):
		score += 20
	case syReQualMap["webrip"].MatchString(text):
		score += 12
	case syReQualMap["hdtv"].MatchString(text):
		score += 6
	}
	// 3. Visual/HDR: DV+HDR10 兼容层 > 纯 DV >= HDR10+ > HDR10 > SDR
	hasDV := syReQualMap["dolby"].MatchString(text)
	hasHDR10P := syReQualMap["hdr10p"].MatchString(text)
	hasHDR := syReQualMap["hdr"].MatchString(text)
	switch {
	case hasDV && (hasHDR || hasHDR10P):
		score += 30
	case hasDV:
		score += 24
	case hasHDR10P:
		score += 24
	case hasHDR:
		score += 16
	case syReQualMap["sdr"].MatchString(text):
		score += 4
	}
	// 4. Codec & bit depth (10bit > 8bit; do not reward 12bit for Apple TV HW decode)
	if syReQualMap["h265"].MatchString(text) {
		score += 14
	} else if syReQualMap["h264"].MatchString(text) {
		score += 6
	}
	if syReQualMap["10bit"].MatchString(text) {
		score += 8
	}
	// 5. Audio object: Atmos > DTS:X
	if syReQualMap["atmos"].MatchString(text) {
		score += 18
	} else if syReQualMap["dtsx"].MatchString(text) {
		score += 14
	}
	// 6. Audio codec: TrueHD = DTS-HD MA = LPCM > DD+ > DTS > AC3 > AAC
	switch {
	case syReQualMap["truehd"].MatchString(text) || syReQualMap["dtshdma"].MatchString(text) || syReQualMap["lpcm"].MatchString(text):
		score += 14
	case syReQualMap["ddp"].MatchString(text):
		score += 10
	case syReQualMap["dts"].MatchString(text):
		score += 7
	case syReQualMap["ac3"].MatchString(text):
		score += 4
	case syReQualMap["aac"].MatchString(text):
		score += 2
	}
	// 7. Channels: 7.1 > 5.1 > 2.0
	switch {
	case syReQualMap["ch71"].MatchString(text):
		score += 6
	case syReQualMap["ch51"].MatchString(text):
		score += 3
	case syReQualMap["ch20"].MatchString(text):
		score += 1
	}
	// 8. Container: MKV > MP4 > M2TS > ISO
	switch {
	case syReQualMap["mkv"].MatchString(text):
		score += 6
	case syReQualMap["mp4"].MatchString(text):
		score += 4
	case syReQualMap["m2ts"].MatchString(text):
		score += 3
	case syReQualMap["iso"].MatchString(text):
		score += 1
	}
	// 9. Release revision: PROPER / REPACK > normal
	if syReQualMap["proper"].MatchString(text) {
		score += 10
	}
	return score
}

type syRuleEvalTrace struct {
	Title            string  `json:"title"`
	Provider         string  `json:"provider"`
	Source           string  `json:"source,omitempty"`
	PTPromo          string  `json:"pt_promo,omitempty"`
	PTSeeders        int     `json:"pt_seeders,omitempty"`
	PTSizeGB         float64 `json:"pt_size_gb,omitempty"`
	Kept             bool    `json:"kept"`
	Rank             int     `json:"rank,omitempty"`
	RejectReason     string  `json:"reject_reason,omitempty"`
	MatchedTierIndex int     `json:"matched_tier_index,omitempty"`
	MatchedTierName  string  `json:"matched_tier_name,omitempty"`
	MatchedSummary   string  `json:"matched_summary,omitempty"`
	TierScore        int     `json:"tier_score,omitempty"`
	FineScore        int     `json:"fine_score,omitempty"`
	TotalScore       int     `json:"total_score,omitempty"`
}

var syTokenPrettyMap = map[string]string{
	"4K": "4K", "1080P": "1080P", "720P": "720P",
	"REMUX": "REMUX", "BLU": "蓝光原盘", "BLURAY": "BluRay", "WEBDL": "WEB-DL", "WEBRIP": "WEBRip", "HDTV": "HDTV", "UHD": "UHD",
	"SPECSUB": "特效字幕", "CNSUB": "普通中字", "ENGSUB": "英文字幕", "NOSUB": "无字幕",
	"ORIGINAL": "原声", "HKVO": "粤语", "CNVO": "国语",
	"DV_HDR10": "DV+HDR10", "DOLBY": "杜比视界", "HDR10P": "HDR10+", "HDR": "HDR10", "SDR": "SDR", "3D": "3D",
	"ATMOS": "杜比全景声", "DTSX": "DTS:X", "PLAIN_AUDIO": "普通音效",
	"TRUEHD": "TrueHD", "DTSHDMA": "DTS-HD MA", "LPCM": "LPCM", "DDP": "DD+", "DTS": "DTS", "AC3": "AC3", "AAC": "AAC",
	"CH71": "7.1", "CH51": "5.1", "CH20": "2.0",
	"H265": "H265", "H264": "H264",
	"NATIVE_FPS": "原生帧率", "60FPS": "60FPS",
	"12BIT": "12bit", "10BIT": "10bit", "8BIT": "8bit",
	"MKV": "MKV", "MP4": "MP4", "M2TS": "M2TS", "ISO": "ISO", "BDMV": "BDMV", "TS": "TS", "AVI": "AVI",
	"PROPER": "PROPER/REPACK", "NORMAL_VER": "普通版",
	"FREE": "免费", "OFFICIAL": "官种",
}

func syTokenPrettyName(tok string) string {
	u := strings.ToUpper(strings.TrimSpace(tok))
	if lbl, ok := syTokenPrettyMap[u]; ok {
		return lbl
	}
	return u
}

func syEvalDimensionMatrix(text string, isFree bool, ranks []store.SYDimensionRank) (vec []int, matched []string, rejectReason string) {
	vec = make([]int, 0, len(ranks))
	skipSummary := map[string]bool{
		"NOSUB": true, "PLAIN_AUDIO": true, "NORMAL_VER": true, "8BIT": true, "NATIVE_FPS": true, "ORIGINAL": true,
	}
	for _, dim := range ranks {
		if dim.Enabled != nil && !*dim.Enabled {
			continue
		}
		dimName := dim.Name
		if dimName == "" {
			dimName = dim.Key
		}
		for _, ex := range dim.Excluded {
			if syMatchMPToken(text, isFree, ex) {
				return nil, nil, fmt.Sprintf("维度「%s」已排除：%s", dimName, syTokenPrettyName(ex))
			}
		}
		m := len(dim.Order)
		dimScore := 0
		for gi, grp := range dim.Order {
			for _, tok := range strings.Split(grp, "|") {
				tok = strings.TrimSpace(tok)
				if tok == "" {
					continue
				}
				if syMatchMPToken(text, isFree, tok) {
					dimScore = m - gi
					if !skipSummary[strings.ToUpper(tok)] {
						matched = append(matched, syTokenPrettyName(tok))
					}
					break
				}
			}
			if dimScore > 0 {
				break
			}
		}
		vec = append(vec, dimScore)
	}
	return vec, matched, ""
}

func syCompareIntSlice(a, b []int) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			if a[i] > b[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func filterAndRankSYResources(items []syResource, eff syEffectiveStrategy, details store.SYSubscriptionDetails) []syResource {
	selected, _ := evaluateSYResources(items, eff, details)
	return selected
}

func evaluateSYResources(items []syResource, eff syEffectiveStrategy, details store.SYSubscriptionDetails) ([]syResource, []syRuleEvalTrace) {
	if len(items) == 0 {
		return items, nil
	}
	ptAllow := make(map[int64]bool, len(eff.PTSiteIDs))
	for _, id := range eff.PTSiteIDs {
		ptAllow[id] = true
	}
	nonFreeRankMap := make(map[int64]int, len(eff.PTNonFreeSiteIDs))
	for i, id := range eff.PTNonFreeSiteIDs {
		nonFreeRankMap[id] = len(eff.PTNonFreeSiteIDs) - i
	}

	useMatrix := eff.HasRule && len(eff.Rule.DimensionRanks) > 0 && eff.Rule.RuleMode != "tiers"
	var tierSpecs []syTierSpec
	if eff.HasRule && !useMatrix {
		tierSpecs = syEffectiveTierSpecs(eff.Rule)
	}

	type scored struct {
		item           syResource
		sourceScore    int
		cloudFreeBoost int
		cloudRank      int
		freeScore      int
		nonFreeRank    int
		qualScore      int
		dimVec         []int
		trace          syRuleEvalTrace
	}

	candidates := make([]scored, 0, len(items))
	rejected := make([]syRuleEvalTrace, 0)

	makeBaseTrace := func(item syResource) syRuleEvalTrace {
		var szGB float64
		if item.PTSizeBytes > 0 {
			szGB = float64(item.PTSizeBytes) / (1024 * 1024 * 1024)
		}
		return syRuleEvalTrace{
			Title:     item.Note,
			Provider:  item.Provider,
			Source:    item.Source,
			PTPromo:   item.PTPromo,
			PTSeeders: item.PTSeeders,
			PTSizeGB:  szGB,
		}
	}

	reject := func(item syResource, reason string) {
		tr := makeBaseTrace(item)
		tr.Kept = false
		tr.RejectReason = reason
		rejected = append(rejected, tr)
	}

	for _, item := range items {
		isPT := item.Provider == "pt"
		if details.SourceURL != "" {
			tr := makeBaseTrace(item)
			tr.Kept = true
			candidates = append(candidates, scored{item: item, trace: tr})
			continue
		}

		if eff.SourcePriority == "cloud_only" && isPT {
			reject(item, "来源限制为仅网盘，跳过 PT 资源")
			continue
		}
		if eff.SourcePriority == "pt_only" && !isPT {
			reject(item, "来源限制为仅 PT，跳过网盘资源")
			continue
		}

		note := item.Note
		if ok, reason := syKeywordMatchExplain(note, details.Include, details.Exclude); !ok {
			reject(item, "订阅过滤："+reason)
			continue
		}
		if eff.HasRule {
			if ok, reason := syKeywordMatchExplain(note, eff.Rule.Include, eff.Rule.Exclude); !ok {
				reject(item, "全局规则："+reason)
				continue
			}
		}
		// If subscription named a specific rule that doesn't exist (and wasn't simply toggled off), keep existing strict behavior
		if strings.TrimSpace(details.Rule) != "" && !eff.HasRule && !eff.RuleDisabled {
			reject(item, fmt.Sprintf("指定的规则组「%s」不存在", details.Rule))
			continue
		}

		ptValidFree := false
		ptNonFreeRank := 0
		if isPT {
			if len(ptAllow) > 0 && item.PTSiteID > 0 && !ptAllow[item.PTSiteID] {
				reject(item, "PT 站点不在允许列表中")
				continue
			}
			ptValidFree = syIsPTValidFree(item.PTPromo, item.PTPromoRemain, item.PTPromoEndTime, eff.PTMinFreeHours)
			if !ptValidFree {
				if rnk, ok := nonFreeRankMap[item.PTSiteID]; ok && rnk > 0 {
					ptNonFreeRank = rnk
				} else if eff.OnlyFree || len(nonFreeRankMap) > 0 {
					if syIsPTFree(item.PTPromo) && eff.PTMinFreeHours > 0 {
						reject(item, fmt.Sprintf("免费剩余时间不足或未知（需严格 > %d 小时）且不在非免费白名单", eff.PTMinFreeHours))
					} else if len(nonFreeRankMap) > 0 {
						reject(item, "非免费种子：站点不在非免费兜底白名单中")
					} else {
						reject(item, "仅允许免费种子（Free / 2xFree）")
					}
					continue
				}
			}
			if eff.MinSeeders > 0 && item.PTSeeders < eff.MinSeeders {
				reject(item, fmt.Sprintf("做种数 %d 低于最低要求 %d", item.PTSeeders, eff.MinSeeders))
				continue
			}
			if item.PTSizeBytes > 0 {
				gb := float64(item.PTSizeBytes) / (1024 * 1024 * 1024)
				if eff.MinSizeGB > 0 && gb < eff.MinSizeGB {
					reject(item, fmt.Sprintf("体积 %.1f GB 小于下限 %.1f GB", gb, eff.MinSizeGB))
					continue
				}
				if eff.MaxSizeGB > 0 && gb > eff.MaxSizeGB {
					reject(item, fmt.Sprintf("体积 %.1f GB 超过上限 %.1f GB", gb, eff.MaxSizeGB))
					continue
				}
			}
		}

		if eff.MinResolution != "" {
			if ok, reason := syMinResolutionCheck(note, eff.MinResolution); !ok {
				reject(item, "全局规则："+reason)
				continue
			}
		}

		resRank, mismatch := syResolutionRank(note, eff.Resolutions)
		if mismatch {
			reject(item, "分辨率不在规则允许列表中")
			continue
		}
		qCount := syQualityTagCount(note, eff.Qualities)
		if eff.RequireQuality && len(eff.Qualities) > 0 && qCount == 0 {
			reject(item, "未包含要求的画质/字幕标签")
			continue
		}

		tierBonus := 0
		matchedIdx := 0
		matchedName := ""
		matchedSummary := ""
		var dimVec []int
		if useMatrix {
			isFreeItem := !isPT || ptValidFree
			var dimRej string
			var matchedTags []string
			dimVec, matchedTags, dimRej = syEvalDimensionMatrix(note, isFreeItem, eff.Rule.DimensionRanks)
			if dimRej != "" {
				reject(item, dimRej)
				continue
			}
			if len(matchedTags) > 0 {
				matchedSummary = strings.Join(matchedTags, " · ")
			}
		} else if len(tierSpecs) > 0 {
			isFreeItem := !isPT || ptValidFree
			tierBonus, matchedIdx, matchedName = syMatchTierSpecs(note, isFreeItem, tierSpecs)
			if eff.StrictTierMatch && matchedIdx == 0 {
				reject(item, "严格模式：未命中任何已启用的优先级档位")
				continue
			}
		}

		srcScore := 1
		switch eff.SourcePriority {
		case "pt_first", "pt_only":
			if isPT {
				srcScore = 2
			}
		default: // cloud_first, quality_first, cloud_only
			if !isPT {
				srcScore = 2
			}
		}

		cloudFreeBoost := 1
		cloudRank := 0
		if !isPT {
			cloudRank = syCloudSourceScore(item.Source, eff.CloudPriority)
			if item.UnlockPoints > 0 && !item.Unlocked {
				cloudFreeBoost = 0
			}
		}

		freeScore := 2 // Cloud share links require no PT upload ratio
		if isPT {
			if ptValidFree {
				freeScore = syPromoScore(item.PTPromo)
			} else {
				freeScore = -1 // Non-free fallback strictly ranks below valid-free items
			}
		}

		fineScore := syFineQualityScore(note)
		totalQual := tierBonus + resRank*100 + fineScore + qCount*5
		tr := makeBaseTrace(item)
		tr.Kept = true
		tr.MatchedTierIndex = matchedIdx
		tr.MatchedTierName = matchedName
		tr.MatchedSummary = matchedSummary
		tr.TierScore = tierBonus
		tr.FineScore = fineScore
		tr.TotalScore = totalQual

		candidates = append(candidates, scored{
			item:           item,
			sourceScore:    srcScore,
			cloudFreeBoost: cloudFreeBoost,
			cloudRank:      cloudRank,
			freeScore:      freeScore,
			nonFreeRank:    ptNonFreeRank,
			qualScore:      totalQual,
			dimVec:         dimVec,
			trace:          tr,
		})
	}

	if details.SourceURL == "" && len(candidates) > 1 {
		order := eff.SortOrder
		if len(order) == 0 {
			order = syDefaultSortOrder
		}
		if eff.SourcePriority == "quality_first" {
			order = []string{"quality", "source", "free", "seeders", "size"}
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			for _, key := range order {
				switch key {
				case "source":
					if a.sourceScore != b.sourceScore {
						return a.sourceScore > b.sourceScore
					}
					// Tie-breaker among cloud items: free/unlocked first, then cloud source priority
					if a.item.Provider != "pt" && b.item.Provider != "pt" {
						if a.cloudFreeBoost != b.cloudFreeBoost {
							return a.cloudFreeBoost > b.cloudFreeBoost
						}
						if a.cloudRank != b.cloudRank {
							return a.cloudRank > b.cloudRank
						}
					}
				case "free":
					if a.freeScore != b.freeScore {
						return a.freeScore > b.freeScore
					}
					// Tie-breaker among PT non-free fallback sites (示例站点A > 馒头)
					if a.nonFreeRank != b.nonFreeRank {
						return a.nonFreeRank > b.nonFreeRank
					}
				case "quality":
					if len(a.dimVec) > 0 && len(b.dimVec) > 0 {
						if cmp := syCompareIntSlice(a.dimVec, b.dimVec); cmp != 0 {
							return cmp > 0
						}
					}
					if a.qualScore != b.qualScore {
						return a.qualScore > b.qualScore
					}
				case "seeders":
					if a.item.PTSeeders != b.item.PTSeeders {
						return a.item.PTSeeders > b.item.PTSeeders
					}
				case "size":
					if a.item.PTSizeBytes != b.item.PTSizeBytes {
						return a.item.PTSizeBytes > b.item.PTSizeBytes
					}
				}
			}
			return false
		})
	}

	out := make([]syResource, 0, len(candidates))
	traces := make([]syRuleEvalTrace, 0, len(candidates)+len(rejected))
	for i, c := range candidates {
		out = append(out, c.item)
		tr := c.trace
		tr.Rank = i + 1
		traces = append(traces, tr)
	}
	traces = append(traces, rejected...)
	return out, traces
}

func syMatchMPToken(text string, isFree bool, tok string) bool {
	tok = strings.ToUpper(strings.TrimSpace(tok))
	if tok == "" {
		return true
	}
	neg := false
	if strings.HasPrefix(tok, "!") {
		neg = true
		tok = strings.TrimPrefix(tok, "!")
	} else if strings.HasPrefix(tok, "NO_") {
		neg = true
		tok = strings.TrimPrefix(tok, "NO_")
	}
	var matched bool
	switch tok {
	case "FREE":
		matched = isFree
	case "4K", "2160P":
		matched = syReRes2160.MatchString(text)
	case "1080P":
		matched = syReRes1080.MatchString(text)
	case "720P":
		matched = syReRes720.MatchString(text)
	case "REMUX":
		matched = syReQualMap["remux"].MatchString(text)
	case "UHD":
		matched = syReQualMap["uhd"].MatchString(text)
	case "BLU":
		matched = syReQualMap["blu"].MatchString(text)
	case "BLURAY":
		matched = syReQualMap["bluray"].MatchString(text)
	case "WEBDL", "WEB-DL":
		matched = syReQualMap["webdl"].MatchString(text) || syReQualMap["webrip"].MatchString(text)
	case "WEBRIP":
		matched = syReQualMap["webrip"].MatchString(text)
	case "HDTV":
		matched = syReQualMap["hdtv"].MatchString(text)
	case "DV_HDR10":
		matched = syReQualMap["dolby"].MatchString(text) && (syReQualMap["hdr"].MatchString(text) || syReQualMap["hdr10p"].MatchString(text))
	case "DOLBY", "DV":
		matched = syReQualMap["dolby"].MatchString(text)
	case "ATMOS":
		matched = syReQualMap["atmos"].MatchString(text)
	case "DTSX", "DTS:X":
		matched = syReQualMap["dtsx"].MatchString(text)
	case "PLAIN_AUDIO":
		matched = !syReQualMap["atmos"].MatchString(text) && !syReQualMap["dtsx"].MatchString(text)
	case "TRUEHD":
		matched = syReQualMap["truehd"].MatchString(text)
	case "DTSHDMA", "DTS-HD", "DTS-HD MA":
		matched = syReQualMap["dtshdma"].MatchString(text)
	case "LPCM":
		matched = syReQualMap["lpcm"].MatchString(text)
	case "DDP", "DD+":
		matched = syReQualMap["ddp"].MatchString(text)
	case "DTS":
		matched = syReQualMap["dts"].MatchString(text)
	case "AC3":
		matched = syReQualMap["ac3"].MatchString(text)
	case "CH71", "7.1":
		matched = syReQualMap["ch71"].MatchString(text)
	case "CH51", "5.1":
		matched = syReQualMap["ch51"].MatchString(text)
	case "CH20", "2.0":
		matched = syReQualMap["ch20"].MatchString(text)
	case "HDR":
		matched = syReQualMap["hdr"].MatchString(text)
	case "HDR10P", "HDR10+":
		matched = syReQualMap["hdr10p"].MatchString(text)
	case "SDR":
		matched = syReQualMap["sdr"].MatchString(text) || (!syReQualMap["hdr"].MatchString(text) && !syReQualMap["dolby"].MatchString(text))
	case "3D":
		matched = syReQualMap["3d"].MatchString(text)
	case "H265", "HEVC":
		matched = syReQualMap["h265"].MatchString(text)
	case "H264", "AVC":
		matched = syReQualMap["h264"].MatchString(text)
	case "12BIT":
		matched = syReQualMap["12bit"].MatchString(text)
	case "10BIT":
		matched = syReQualMap["10bit"].MatchString(text)
	case "8BIT":
		matched = !syReQualMap["10bit"].MatchString(text) && !syReQualMap["12bit"].MatchString(text)
	case "60FPS":
		matched = syReQualMap["60fps"].MatchString(text)
	case "NATIVE_FPS":
		matched = !syReQualMap["60fps"].MatchString(text)
	case "PROPER", "REPACK":
		matched = syReQualMap["proper"].MatchString(text)
	case "NORMAL_VER":
		matched = !syReQualMap["proper"].MatchString(text)
	case "SPECSUB":
		matched = syReQualMap["specsub"].MatchString(text)
	case "CNSUB", "ZHSUB":
		matched = syReQualMap["zhsub"].MatchString(text)
	case "ENGSUB":
		matched = syReQualMap["engsub"].MatchString(text)
	case "NOSUB":
		matched = !syReQualMap["specsub"].MatchString(text) && !syReQualMap["zhsub"].MatchString(text) && !syReQualMap["engsub"].MatchString(text)
	case "ORIGINAL":
		matched = !syReQualMap["cnvo"].MatchString(text) && !syReQualMap["hkvo"].MatchString(text)
	case "CNVO":
		matched = syReQualMap["cnvo"].MatchString(text)
	case "HKVO":
		matched = syReQualMap["hkvo"].MatchString(text)
	case "OFFICIAL":
		matched = syReQualMap["official"].MatchString(text)
	// File container / disc formats
	case "MKV":
		matched = syReQualMap["mkv"].MatchString(text)
	case "MP4":
		matched = syReQualMap["mp4"].MatchString(text)
	case "ISO":
		matched = syReQualMap["iso"].MatchString(text)
	case "BDMV":
		matched = syReQualMap["bdmv"].MatchString(text)
	case "M2TS":
		matched = syReQualMap["m2ts"].MatchString(text)
	case "TS":
		matched = syReQualMap["ts"].MatchString(text)
	case "AVI":
		matched = syReQualMap["avi"].MatchString(text)
	// Reserved music tokens (backend standby)
	case "HIRES", "HI-RES":
		matched = syReQualMap["hires"].MatchString(text)
	case "LOSSLESS":
		matched = syReQualMap["lossless"].MatchString(text)
	case "FLAC":
		matched = syReQualMap["flac"].MatchString(text)
	case "ALAC":
		matched = syReQualMap["alac"].MatchString(text)
	case "APE":
		matched = syReQualMap["ape"].MatchString(text)
	case "WAV":
		matched = syReQualMap["wav"].MatchString(text)
	case "DSD":
		matched = syReQualMap["dsd"].MatchString(text)
	case "MP3":
		matched = syReQualMap["mp3"].MatchString(text)
	case "AAC":
		matched = syReQualMap["aac"].MatchString(text)
	case "OPUS":
		matched = syReQualMap["opus"].MatchString(text)
	case "BITRATE_320", "320K":
		matched = syReQualMap["br320"].MatchString(text)
	case "BITRATE_256", "256K":
		matched = syReQualMap["br256"].MatchString(text)
	case "BITRATE_192", "192K":
		matched = syReQualMap["br192"].MatchString(text)
	default:
		matched = syTermContains(strings.ToLower(text), strings.ToLower(tok))
	}
	if neg {
		return !matched
	}
	return matched
}

func syMatchTierSpecs(text string, isFree bool, specs []syTierSpec) (score int, matchedIdx int, matchedName string) {
	n := len(specs)
	for i, sp := range specs {
		ok := true
		for _, tok := range sp.Tokens {
			if !syMatchMPToken(text, isFree, tok) {
				ok = false
				break
			}
		}
		if ok {
			return (n - i) * 1000, sp.DisplayIndex, sp.Name
		}
	}
	return 0, 0, ""
}

func syPriorityTierScore(text string, isFree bool, tiers []string) int {
	specs := make([]syTierSpec, 0, len(tiers))
	for i, tier := range tiers {
		parts := strings.Split(tier, "&")
		toks := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				toks = append(toks, s)
			}
		}
		if len(toks) > 0 {
			specs = append(specs, syTierSpec{DisplayIndex: i + 1, Tokens: toks})
		}
	}
	score, _, _ := syMatchTierSpecs(text, isFree, specs)
	return score
}

func syPTDedupKey(siteID int64, downloadURL string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(downloadURL)))
	return "pt:" + hex.EncodeToString(sum[:8])
}

type syRuleTestSample struct {
	Title     string  `json:"title"`
	Provider  string  `json:"provider,omitempty"` // "115" (default) or "pt"
	Source    string  `json:"source,omitempty"`
	PTPromo   string  `json:"pt_promo,omitempty"`
	PTSeeders int     `json:"pt_seeders,omitempty"`
	PTSizeGB  float64 `json:"pt_size_gb,omitempty"`
}

type syRuleTestRequest struct {
	Rule     store.SYRule       `json:"rule"`
	Samples  []syRuleTestSample `json:"samples,omitempty"`
	Keyword  string             `json:"keyword,omitempty"`
	Kind     string             `json:"kind,omitempty"`
	Provider string             `json:"provider,omitempty"`
}

// handleSYRuleTest dry-runs a draft or saved rule against custom sample titles or live search results.
func (s *Server) handleSYRuleTest(w http.ResponseWriter, r *http.Request) {
	var req syRuleTestRequest
	if err := decodeSY(w, r, &req, 262144); err != nil {
		syProblem(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.Rule.Name) == "" {
		req.Rule.Name = "试算规则草稿"
	}
	// Always treat the tested rule as enabled during dry-run so user can preview disabled drafts
	en := true
	req.Rule.Enabled = &en
	if err := validateAndNormalizeSYRule(&req.Rule); err != nil {
		syProblem(w, http.StatusBadRequest, err)
		return
	}

	settings, err := s.store.GetSYSettings(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	// Inject the draft rule into settings for strategy resolution
	draftSettings := settings
	draftSettings.Rules = []store.SYRule{req.Rule}
	draftSettings.DefaultRule = req.Rule.Name

	provider := strings.TrimSpace(req.Provider)
	if provider == "" {
		provider = "115"
	}
	details := store.SYSubscriptionDetails{
		Provider: provider,
		Rule:     req.Rule.Name,
	}
	eff := resolveSYEffectiveStrategy(draftSettings, details)

	var candidates []syResource
	mode := "samples"

	if len(req.Samples) > 0 {
		candidates = make([]syResource, 0, len(req.Samples))
		for i, sm := range req.Samples {
			title := strings.TrimSpace(sm.Title)
			if title == "" {
				continue
			}
			p := strings.ToLower(strings.TrimSpace(sm.Provider))
			if p == "" {
				p = "115"
			}
			src := strings.TrimSpace(sm.Source)
			if src == "" {
				if p == "pt" {
					src = "PT 模拟"
				} else {
					src = "115 模拟"
				}
			}
			var sizeBytes int64
			if sm.PTSizeGB > 0 {
				sizeBytes = int64(sm.PTSizeGB * 1024 * 1024 * 1024)
			}
			candidates = append(candidates, syResource{
				URL:         fmt.Sprintf("sample://%d", i+1),
				Provider:    p,
				Source:      src,
				Note:        title,
				PTPromo:     sm.PTPromo,
				PTSeeders:   sm.PTSeeders,
				PTSizeBytes: sizeBytes,
			})
		}
	} else if kw := strings.TrimSpace(req.Keyword); kw != "" {
		mode = "live"
		kind := strings.TrimSpace(req.Kind)
		if kind != "movie" && kind != "tv" {
			kind = ""
		}
		searchCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()

		var mu sync.Mutex
		var wg sync.WaitGroup
		appendRes := func(list []syResource) {
			if len(list) == 0 {
				return
			}
			mu.Lock()
			candidates = append(candidates, list...)
			mu.Unlock()
		}

		if eff.allowCloudSource("tg") || eff.allowCloudSource("pansou") {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if res, e := s.searchSYResources(searchCtx, settings, kw, provider, nil, false); e == nil {
					appendRes(res)
				}
			}()
		}
		if eff.PTEnabled && s.ptSvc != nil {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ptRes, _ := s.ptSvc.SearchSelected(searchCtx, kw, eff.PTSiteIDs, false)
				conv := make([]syResource, 0, len(ptRes))
				for _, pr := range ptRes {
					note := pr.Title
					if pr.Subtitle != "" {
						note += " · " + pr.Subtitle
					}
					if pr.SizeText != "" {
						note += " [" + pr.SizeText + "]"
					}
					conv = append(conv, syResource{
						URL:         pr.DownloadURL,
						Source:      "pt:" + pr.SiteName,
						Note:        note,
						Provider:    "pt",
						PTSiteID:    pr.SiteID,
						PTSiteName:  pr.SiteName,
						PTSizeBytes:    pr.SizeBytes,
						PTSeeders:      pr.Seeders,
						PTPromo:        pr.Promo,
						PTPromoRemain:  pr.PromoRemain,
						PTPromoEndTime: pr.PromoEndTime,
					})
				}
				appendRes(conv)
			}()
		}
		wg.Wait()
		if len(candidates) > 60 {
			candidates = candidates[:60]
		}
	}

	kept, traces := evaluateSYResources(candidates, eff, details)
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":           mode,
		"total":          len(traces),
		"kept_count":     len(kept),
		"rejected_count": len(traces) - len(kept),
		"results":        traces,
	})
}
