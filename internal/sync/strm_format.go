package syncengine

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"skystrm/internal/model"
)

// BuildCoreSTRMURL formats the STRM direct link according to CoreConfig.
// Filename is RFC 3986 percent-encoded (spaces -> %20, non-ASCII -> UTF-8 %XX) so strict native
// players (VidHub / SenPlayer / Infuse / Apple AVPlayer / Reel) never fail on raw spaces.
func BuildCoreSTRMURL(coreCfg *model.CoreConfig, fallbackBase, pickcode, fileName string) string {
	base := fallbackBase
	format := "pick_code_name"
	keepExt := true
	if coreCfg != nil {
		if strings.TrimSpace(coreCfg.STRMBaseURL) != "" {
			base = coreCfg.STRMBaseURL
		}
		if coreCfg.STRMFormat != "" {
			format = coreCfg.STRMFormat
		}
		keepExt = coreCfg.STRMKeepExt
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:9527"
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	pcSeg := pickcode
	if keepExt && ext != "" {
		pcSeg = pickcode + ext
	}

	if format == "pick_code" {
		return fmt.Sprintf("%s/d/%s", base, pcSeg)
	}
	return fmt.Sprintf("%s/d/%s?/%s", base, pcSeg, url.PathEscape(fileName))
}

// TransformEmbyPath applies "源路径#目标路径" conversion rules and Unix/Windows separator style.
func TransformEmbyPath(inputPath, rulesText, style string) string {
	out := strings.TrimSpace(inputPath)
	if out == "" {
		return ""
	}
	// Normalize input slashes for matching
	norm := strings.ReplaceAll(out, "\\", "/")
	for _, rawRule := range strings.FieldsFunc(rulesText, func(r rune) bool { return r == '\n' || r == ';' }) {
		rawRule = strings.TrimSpace(rawRule)
		if rawRule == "" || !strings.Contains(rawRule, "#") {
			continue
		}
		parts := strings.SplitN(rawRule, "#", 2)
		src := strings.ReplaceAll(strings.TrimSpace(parts[0]), "\\", "/")
		dst := strings.ReplaceAll(strings.TrimSpace(parts[1]), "\\", "/")
		if src == "" {
			continue
		}
		if strings.HasPrefix(norm, src) {
			norm = dst + strings.TrimPrefix(norm, src)
			break
		}
	}
	if strings.EqualFold(style, "windows") {
		return strings.ReplaceAll(norm, "/", "\\")
	}
	return norm
}
