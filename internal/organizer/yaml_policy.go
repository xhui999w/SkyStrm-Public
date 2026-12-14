package organizer

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type CategoryRule struct {
	Name            string   `json:"name"`
	CID             string   `json:"cid"`
	CID123          string   `json:"cid123"`
	GenreIDs        []string `json:"genre_ids"`
	OriginCountries []string `json:"origin_country"`
	OriginalLangs   []string `json:"original_language"`
}

type CategoryPolicy struct {
	Movie []CategoryRule `json:"movie"`
	TV    []CategoryRule `json:"tv"`
}

// ParseCategoryPolicy parses the YAML preserving exact top-to-bottom rule priority.
func ParseCategoryPolicy(yamlText string) (*CategoryPolicy, error) {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(yamlText), &root); err != nil {
		return nil, fmt.Errorf("二级分类策略 YAML 语法错误: %w", err)
	}
	pol := &CategoryPolicy{}
	if len(root.Content) == 0 {
		return pol, nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("二级分类策略根节点必须为 YAML 映射（movie / tv）")
	}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		key := strings.ToLower(strings.TrimSpace(doc.Content[i].Value))
		val := doc.Content[i+1]
		if val.Kind != yaml.MappingNode {
			continue
		}
		rules := parseCategoryGroup(val)
		switch key {
		case "movie":
			pol.Movie = rules
		case "tv":
			pol.TV = rules
		}
	}
	return pol, nil
}

func parseCategoryGroup(node *yaml.Node) []CategoryRule {
	var out []CategoryRule
	for i := 0; i+1 < len(node.Content); i += 2 {
		name := node.Content[i].Value
		body := node.Content[i+1]
		if body.Kind != yaml.MappingNode {
			continue
		}
		r := CategoryRule{Name: name}
		for j := 0; j+1 < len(body.Content); j += 2 {
			k := strings.ToLower(strings.TrimSpace(body.Content[j].Value))
			v := strings.TrimSpace(body.Content[j+1].Value)
			switch k {
			case "cid":
				r.CID = v
			case "cid123":
				r.CID123 = v
			case "genre_ids":
				r.GenreIDs = splitCSVUpper(v)
			case "origin_country":
				r.OriginCountries = splitCSVUpper(v)
			case "original_language":
				r.OriginalLangs = splitCSVUpper(v)
			}
		}
		out = append(out, r)
	}
	return out
}

func (p *CategoryPolicy) Match(mediaType string, genreIDs, originCountries []string, originalLang string) *CategoryRule {
	rules := p.Movie
	if mediaType == "tv" {
		rules = p.TV
	}
	gSet := sliceUpperSet(genreIDs)
	cSet := sliceUpperSet(originCountries)
	lang := strings.ToUpper(strings.TrimSpace(originalLang))

	for i := range rules {
		r := &rules[i]
		if len(r.GenreIDs) > 0 && !intersects(r.GenreIDs, gSet) {
			continue
		}
		if len(r.OriginCountries) > 0 && !intersects(r.OriginCountries, cSet) {
			continue
		}
		if len(r.OriginalLangs) > 0 && !containsUpper(r.OriginalLangs, lang) {
			continue
		}
		return r
	}
	return nil
}

type CategorySpec struct {
	Section          string `json:"section"`           // "movie" | "tv" | "extra"
	Name             string `json:"name"`              // Folder & category display name
	CID              string `json:"cid"`               // Bound 115 directory CID
	GenreIDs         string `json:"genre_ids"`         // Optional comma-separated TMDB genre_ids
	OriginCountry    string `json:"origin_country"`    // Optional comma-separated ISO country codes
	OriginalLanguage string `json:"original_language"` // Optional comma-separated ISO lang codes
}

type standardCatPreset struct {
	Section          string // "movie" | "tv"
	Name             string
	GenreIDs         string
	OriginCountry    string
	OriginalLanguage string
}

var standardCategoryPresets = []standardCatPreset{
	{Section: "movie", Name: "动画电影", GenreIDs: "16"},
	{Section: "movie", Name: "港台电影", OriginCountry: "TW, HK"},
	{Section: "movie", Name: "华语电影", OriginalLanguage: "zh, cn, bo, za"},
	{Section: "movie", Name: "外语电影"},
	{Section: "tv", Name: "儿童", GenreIDs: "10762"},
	{Section: "tv", Name: "国漫", GenreIDs: "16", OriginCountry: "CN, TW, HK"},
	{Section: "tv", Name: "日番", GenreIDs: "16", OriginCountry: "JP"},
	{Section: "tv", Name: "纪录片", GenreIDs: "99"},
	{Section: "tv", Name: "综艺", GenreIDs: "10764, 10767"},
	{Section: "tv", Name: "国产剧", OriginCountry: "CN, TW, HK"},
	{Section: "tv", Name: "欧美剧", OriginCountry: "US, FR, GB, DE, ES, IT, NL, PT, RU, UK"},
	{Section: "tv", Name: "日韩剧", OriginCountry: "JP, KP, KR, TH, IN, SG"},
	{Section: "tv", Name: "其他"},
}

func formatYAMLMapKey(name string) string {
	// Quote keys containing YAML-significant punctuation so user custom names never break parsing.
	if strings.ContainsAny(name, ":#{}[]&*!|>'\"%@`,?") || strings.HasPrefix(name, "-") || strings.HasPrefix(name, " ") || strings.HasSuffix(name, " ") {
		return fmt.Sprintf("%q", name)
	}
	return name
}

// BuildCategoryYAMLFromSpecs serializes custom user-defined category rules and real 115 CIDs
// into a valid CategoryYAML document while preserving exact rule order.
func BuildCategoryYAMLFromSpecs(specs []CategorySpec) string {
	var movieBuf, tvBuf strings.Builder
	var extras []string

	writeRule := func(buf *strings.Builder, s CategorySpec) {
		buf.WriteString("  " + formatYAMLMapKey(strings.TrimSpace(s.Name)) + ":\n")
		buf.WriteString(fmt.Sprintf("    cid: %q\n", strings.TrimSpace(s.CID)))
		if v := strings.TrimSpace(s.GenreIDs); v != "" {
			buf.WriteString(fmt.Sprintf("    genre_ids: %q\n", v))
		}
		if v := strings.TrimSpace(s.OriginCountry); v != "" {
			buf.WriteString(fmt.Sprintf("    origin_country: %q\n", v))
		}
		if v := strings.TrimSpace(s.OriginalLanguage); v != "" {
			buf.WriteString(fmt.Sprintf("    original_language: %q\n", v))
		}
	}

	for _, s := range specs {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		sec := strings.ToLower(strings.TrimSpace(s.Section))
		switch sec {
		case "movie":
			writeRule(&movieBuf, s)
		case "tv":
			writeRule(&tvBuf, s)
		default:
			extras = append(extras, fmt.Sprintf("%s(CID=%s)", name, strings.TrimSpace(s.CID)))
		}
	}

	var out strings.Builder
	if movieBuf.Len() > 0 {
		out.WriteString("movie:\n")
		out.WriteString(movieBuf.String())
	} else {
		out.WriteString("movie: {}\n")
	}
	if tvBuf.Len() > 0 {
		out.WriteString("tv:\n")
		out.WriteString(tvBuf.String())
	} else {
		out.WriteString("tv: {}\n")
	}
	if len(extras) > 0 {
		out.WriteString("# 其他已创建媒体子目录: " + strings.Join(extras, ", ") + "\n")
	}
	return out.String()
}

// ParseCategorySpecs converts saved CategoryYAML (including extra folder comments)
// back into an ordered slice of editable CategorySpec items for the visual UI builder.
func ParseCategorySpecs(yamlText string) ([]CategorySpec, error) {
	pol, err := ParseCategoryPolicy(yamlText)
	if err != nil {
		return nil, err
	}
	var specs []CategorySpec
	for _, r := range pol.Movie {
		specs = append(specs, CategorySpec{
			Section:          "movie",
			Name:             r.Name,
			CID:              r.CID,
			GenreIDs:         strings.Join(r.GenreIDs, ", "),
			OriginCountry:    strings.Join(r.OriginCountries, ", "),
			OriginalLanguage: strings.ToLower(strings.Join(r.OriginalLangs, ", ")),
		})
	}
	for _, r := range pol.TV {
		specs = append(specs, CategorySpec{
			Section:          "tv",
			Name:             r.Name,
			CID:              r.CID,
			GenreIDs:         strings.Join(r.GenreIDs, ", "),
			OriginCountry:    strings.Join(r.OriginCountries, ", "),
			OriginalLanguage: strings.ToLower(strings.Join(r.OriginalLangs, ", ")),
		})
	}
	// Restore pure extra directories recorded in comment line "# 其他已创建媒体子目录: 音乐(CID=123), 未分类(CID=456)"
	seenExtra := make(map[string]bool)
	for _, line := range strings.Split(yamlText, "\n") {
		t := strings.TrimSpace(line)
		const prefix = "# 其他已创建媒体子目录:"
		if !strings.HasPrefix(t, prefix) {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(t, prefix))
		for _, part := range strings.Split(rest, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name := part
			cid := ""
			if idx := strings.Index(part, "(CID="); idx > 0 && strings.HasSuffix(part, ")") {
				name = strings.TrimSpace(part[:idx])
				cid = strings.TrimSpace(part[idx+len("(CID=") : len(part)-1])
			}
			if name != "" && !seenExtra[strings.ToLower(name)] {
				seenExtra[strings.ToLower(name)] = true
				specs = append(specs, CategorySpec{
					Section: "extra",
					Name:    name,
					CID:     cid,
				})
			}
		}
	}
	return specs, nil
}

// BuildCategoryYAMLWithCIDs writes real 115 CIDs into the secondary category YAML policy.
// Selected standard movie/tv categories receive their exact TMDB matching rules + bound CID,
// preserving rule priority order; extra folders (e.g. 音乐 / 未分类) are recorded as comments.
func BuildCategoryYAMLWithCIDs(cidMap map[string]string) string {
	lookupCID := func(name string) string {
		if cid, ok := cidMap[name]; ok && strings.TrimSpace(cid) != "" {
			return strings.TrimSpace(cid)
		}
		if name == "其他" {
			if cid, ok := cidMap["其它"]; ok && strings.TrimSpace(cid) != "" {
				return strings.TrimSpace(cid)
			}
		}
		return ""
	}

	used := make(map[string]bool)
	var specs []CategorySpec

	// Default core movie & tv rules (always included if present in cidMap, or fallback baseline)
	coreDefaults := map[string]bool{
		"动画电影": true, "华语电影": true, "外语电影": true,
		"儿童": true, "国漫": true, "日番": true, "国产剧": true, "欧美剧": true, "日韩剧": true, "其他": true,
	}

	for _, p := range standardCategoryPresets {
		cid := lookupCID(p.Name)
		if cid == "" && !coreDefaults[p.Name] {
			continue
		}
		used[p.Name] = true
		if p.Name == "其他" {
			used["其它"] = true
		}
		specs = append(specs, CategorySpec{
			Section:          p.Section,
			Name:             p.Name,
			CID:              cid,
			GenreIDs:         p.GenreIDs,
			OriginCountry:    p.OriginCountry,
			OriginalLanguage: p.OriginalLanguage,
		})
	}

	for name, cid := range cidMap {
		if !used[name] && strings.TrimSpace(cid) != "" {
			specs = append(specs, CategorySpec{
				Section: "extra",
				Name:    name,
				CID:     strings.TrimSpace(cid),
			})
		}
	}
	return BuildCategoryYAMLFromSpecs(specs)
}

// --- Wash Strategy (洗版策略) ---

type WashStrategy struct {
	Name          string              `yaml:"-"`
	Mode          string              `yaml:"mode"`       // "replace" | "skip"
	MediaType     string              `yaml:"media_type"` // "movie" | "tv"
	PriorityLevel []map[string]string `yaml:"priority_level"`
}

type WashPolicy struct {
	Strategies []WashStrategy
}

func ParseWashPolicy(yamlText string) (*WashPolicy, error) {
	if strings.TrimSpace(yamlText) == "" {
		return &WashPolicy{}, nil
	}
	var raw map[string]WashStrategy
	if err := yaml.Unmarshal([]byte(yamlText), &raw); err != nil {
		return nil, fmt.Errorf("洗版策略 YAML 语法错误: %w", err)
	}
	wp := &WashPolicy{}
	for name, st := range raw {
		st.Name = name
		if st.Mode == "" {
			st.Mode = "replace"
		}
		wp.Strategies = append(wp.Strategies, st)
	}
	return wp, nil
}

// Evaluate compares incoming file vars vs existing file vars.
// Returns "replace" if incoming has strictly higher priority (lower rank index), "skip" otherwise.
func (w *WashPolicy) Evaluate(mediaType string, incomingVars, existingVars map[string]string) (action string, incomingRank, existingRank int) {
	var strat *WashStrategy
	for i := range w.Strategies {
		if strings.EqualFold(w.Strategies[i].MediaType, mediaType) {
			strat = &w.Strategies[i]
			break
		}
	}
	if strat == nil || len(strat.PriorityLevel) == 0 {
		return "skip", -1, -1
	}
	inRank := matchWashRank(strat.PriorityLevel, incomingVars)
	exRank := matchWashRank(strat.PriorityLevel, existingVars)

	if inRank >= 0 && (exRank < 0 || inRank < exRank) {
		if strings.EqualFold(strat.Mode, "replace") {
			return "replace", inRank, exRank
		}
	}
	return "skip", inRank, exRank
}

func matchWashRank(levels []map[string]string, vars map[string]string) int {
	for idx, cond := range levels {
		matched := true
		for k, want := range cond {
			actual := strings.TrimSpace(vars[k])
			want = strings.TrimSpace(want)
			if want == "" {
				continue
			}
			// Support substring match for multi-token effects like "DV.HDR" matching "DV"
			if k == "resource_effect" {
				if !strings.Contains(strings.ToUpper(actual), strings.ToUpper(want)) {
					matched = false
					break
				}
			} else if !strings.EqualFold(actual, want) {
				matched = false
				break
			}
		}
		if matched {
			return idx
		}
	}
	return -1
}

func splitCSVUpper(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sliceUpperSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" {
			m[s] = true
		}
	}
	return m
}

func intersects(list []string, set map[string]bool) bool {
	for _, item := range list {
		if set[item] {
			return true
		}
	}
	return false
}

func containsUpper(list []string, val string) bool {
	for _, item := range list {
		if item == val {
			return true
		}
	}
	return false
}
