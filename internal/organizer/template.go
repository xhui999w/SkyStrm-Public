package organizer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	reTernary = regexp.MustCompile(`^'([^']*)'\s+if\s+([a-zA-Z0-9_]+)\s*(==|!=)\s*'([^']*)'\s+else\s+(.+)$`)
	reReplace = regexp.MustCompile(`^([a-zA-Z0-9_]+)\.replace\(\s*['"]([^'"]*)['"]\s*,\s*['"]([^'"]*)['"]\s*\)$`)
	reLower   = regexp.MustCompile(`^([a-zA-Z0-9_]+)\.lower\(\s*\)$`)
	reUpper   = regexp.MustCompile(`^([a-zA-Z0-9_]+)\.upper\(\s*\)$`)
	reFormat  = regexp.MustCompile(`^([a-zA-Z0-9_]+):0(\d+)d$`)
	reNamed   = regexp.MustCompile(`^(\??)\{\{([a-zA-Z0-9_]+)\}\}(.*)$`)
)

// RenderAdvancedTemplate evaluates SkyStrm's rich rename syntax:
//   - {var}, {season_num:02d}
//   - <...> conditional blocks (omitted if any {expr} inside evaluates empty)
//   - <{{name}}...> named block, <?{{name}}...> silent named block
//   - {var.replace('a','b')}, {var.lower()}, {var.upper()}
//   - {'2160p' if resource_pix=='4k' else resource_pix}
//   - [[ and ]] escaped to literal { and }
func RenderAdvancedTemplate(tpl string, vars map[string]string) string {
	ctx := make(map[string]string, len(vars)+8)
	for k, v := range vars {
		ctx[k] = v
	}

	// Protect escaped [[ ]]
	const lEsc, rEsc = "\x00LBRACE\x00", "\x00RBRACE\x00"
	s := strings.ReplaceAll(tpl, "[[", lEsc)
	s = strings.ReplaceAll(s, "]]", rEsc)

	var out strings.Builder
	i := 0
	for i < len(s) {
		if s[i] == '<' {
			end := findClosingAngle(s, i+1)
			if end > i {
				inner := s[i+1 : end]
				silent := false
				blockName := ""
				if m := reNamed.FindStringSubmatch(inner); len(m) == 4 {
					silent = m[1] == "?"
					blockName = m[2]
					inner = m[3]
				}
				evaluated, allNonEmpty := evalExprSegment(inner, ctx)
				if allNonEmpty && evaluated != "" {
					if blockName != "" {
						ctx[blockName] = evaluated
					}
					if !silent {
						out.WriteString(evaluated)
					}
				}
				i = end + 1
				continue
			}
		}
		if s[i] == '{' {
			end := strings.IndexByte(s[i+1:], '}')
			if end >= 0 {
				expr := s[i+1 : i+1+end]
				out.WriteString(evalSingleExpr(expr, ctx))
				i = i + 2 + end
				continue
			}
		}
		out.WriteByte(s[i])
		i++
	}

	res := out.String()
	res = strings.ReplaceAll(res, lEsc, "{")
	res = strings.ReplaceAll(res, rEsc, "}")
	return sanitizeFilenameSegment(res)
}

func findClosingAngle(s string, start int) int {
	depth := 0
	for i := start; i < len(s); i++ {
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' && depth > 0 {
			depth--
		} else if s[i] == '>' && depth == 0 {
			return i
		}
	}
	return -1
}

// evalExprSegment evaluates all {expr} placeholders inside a <...> block.
// Returns (result, true) only if at least one variable exists and NO referenced variable is empty.
func evalExprSegment(seg string, ctx map[string]string) (string, bool) {
	var out strings.Builder
	hasVar := false
	i := 0
	for i < len(seg) {
		if seg[i] == '{' {
			end := strings.IndexByte(seg[i+1:], '}')
			if end >= 0 {
				hasVar = true
				val := evalSingleExpr(seg[i+1:i+1+end], ctx)
				if strings.TrimSpace(val) == "" {
					return "", false
				}
				out.WriteString(val)
				i = i + 2 + end
				continue
			}
		}
		out.WriteByte(seg[i])
		i++
	}
	if !hasVar {
		return out.String(), true
	}
	return out.String(), true
}

func evalSingleExpr(expr string, ctx map[string]string) string {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return ""
	}
	// Ternary: '2160p' if resource_pix=='4k' else resource_pix
	if m := reTernary.FindStringSubmatch(expr); len(m) == 6 {
		trueVal, varName, op, cmpVal, elseExpr := m[1], m[2], m[3], m[4], strings.TrimSpace(m[5])
		actual := ctx[varName]
		cond := strings.EqualFold(actual, cmpVal)
		if op == "!=" {
			cond = !cond
		}
		if cond {
			return trueVal
		}
		if len(elseExpr) >= 2 && ((elseExpr[0] == '\'' && elseExpr[len(elseExpr)-1] == '\'') || (elseExpr[0] == '"' && elseExpr[len(elseExpr)-1] == '"')) {
			return elseExpr[1 : len(elseExpr)-1]
		}
		return evalSingleExpr(elseExpr, ctx)
	}
	// var.replace('a', 'b')
	if m := reReplace.FindStringSubmatch(expr); len(m) == 4 {
		return strings.ReplaceAll(ctx[m[1]], m[2], m[3])
	}
	// var.lower()
	if m := reLower.FindStringSubmatch(expr); len(m) == 2 {
		return strings.ToLower(ctx[m[1]])
	}
	// var.upper()
	if m := reUpper.FindStringSubmatch(expr); len(m) == 2 {
		return strings.ToUpper(ctx[m[1]])
	}
	// var:02d
	if m := reFormat.FindStringSubmatch(expr); len(m) == 3 {
		raw := ctx[m[1]]
		if raw == "" {
			return ""
		}
		width, _ := strconv.Atoi(m[2])
		num, err := strconv.Atoi(raw)
		if err != nil {
			return raw
		}
		return fmt.Sprintf("%0*d", width, num)
	}
	return ctx[expr]
}

func sanitizeFilenameSegment(s string) string {
	s = reBadChars.ReplaceAllString(s, "")
	// Strip broken empty TMDB bracket tags when TMDB API is unconfigured or unreachable
	s = strings.ReplaceAll(s, "-[tmdb=]", "")
	s = strings.ReplaceAll(s, "[tmdb=]", "")
	s = strings.ReplaceAll(s, "-[tmdbid=]", "")
	s = strings.ReplaceAll(s, "[tmdbid=]", "")
	s = strings.TrimSpace(s)
	// Clean consecutive dots/dashes left by empty edge tokens
	for strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", ".")
	}
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.Trim(s, " .-")
	return s
}
