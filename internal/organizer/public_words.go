package organizer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultPublicWords provides a curated built-in starter recognition rule list
// in SkyStrm-compatible `source => target` / `source => tmdb=ID` format.
const DefaultPublicWords = `# SkyStrm 内置常用公共识别词（支持在上方填入 SkyStrm / GitHub 远端词库地址实时同步）
# 语法：原词 => 替换词  或  片名 => tmdb=ID
Iron Man => tmdb=1726
海贼王 => tmdb=37854
航海王 => tmdb=37854
One Piece => tmdb=37854
名侦探柯南 => tmdb=30983
Detective Conan => tmdb=30983
蜡笔小新 => tmdb=30984
哆啦A梦 => tmdb=57911
进击的巨人 => tmdb=1429
鬼灭之刃 => tmdb=85937
咒术回战 => tmdb=95479
间谍过家家 => tmdb=120089
葬送的芙莉莲 => tmdb=209867
药屋少女的呢喃 => tmdb=220542
我推的孩子 => tmdb=203737
凡人修仙传 => tmdb=106449
吞噬星空 => tmdb=113988
完美世界 => tmdb=124101
斗破苍穹 => tmdb=71819
遮天 => tmdb=225634
仙逆 => tmdb=235484
沧元图 => tmdb=228663
一人之下 => tmdb=67014
灵笼 => tmdb=91363
庆余年 => tmdb=95755
三体 => tmdb=209714
漫长的季节 => tmdb=224497
繁花 => tmdb=137269
流浪地球 => tmdb=535167
流浪地球2 => tmdb=842675
`

// NormalizePublicWordsURL converts standard GitHub blob links to raw download URLs.
func NormalizePublicWordsURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	// Convert https://github.com/{owner}/{repo}/blob/{branch}/{path}
	// ->      https://raw.githubusercontent.com/{owner}/{repo}/{branch}/{path}
	for _, prefix := range []string{"https://github.com/", "http://github.com/"} {
		if strings.HasPrefix(u, prefix) {
			rest := strings.TrimPrefix(u, prefix)
			parts := strings.Split(rest, "/")
			if len(parts) >= 5 && parts[2] == "blob" {
				return "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
			}
		}
	}
	return u
}

// CountPublicWords counts active (non-empty, non-comment) rule lines.
func CountPublicWords(content string) int {
	n := 0
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") {
			continue
		}
		n++
	}
	return n
}

// FetchPublicWords downloads remote public recognition words (compatible with plain text,
// GitHub blob/raw links, and SkyStrm JSON responses) or returns DefaultPublicWords when url is empty.
func FetchPublicWords(ctx context.Context, httpProxy, rawURL string) (content string, count int, source string, err error) {
	cli := &http.Client{Timeout: 20 * time.Second}
	if p := strings.TrimSpace(httpProxy); p != "" {
		if pu, perr := url.Parse(p); perr == nil {
			cli.Transport = &http.Transport{Proxy: http.ProxyURL(pu)}
		}
	}
	return fetchPublicWordsWithClient(ctx, cli, rawURL)
}

func fetchPublicWordsWithClient(ctx context.Context, cli *http.Client, rawURL string) (content string, count int, source string, err error) {
	u := NormalizePublicWordsURL(rawURL)
	if u == "" {
		return DefaultPublicWords, CountPublicWords(DefaultPublicWords), "内置词库", nil
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", 0, "", fmt.Errorf("公共识别词地址必须以 http:// 或 https:// 开头")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", 0, "", err
	}
	req.Header.Set("User-Agent", "SkyStrm/1.6 (SkyStrm)")
	req.Header.Set("Accept", "text/plain, application/json, */*")

	resp, err := cli.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("拉取远程识别词失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, "", fmt.Errorf("远程接口返回状态码 HTTP %d", resp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", 0, "", err
	}
	raw := strings.TrimSpace(strings.ReplaceAll(string(bodyBytes), "\r\n", "\n"))
	if raw == "" {
		return "", 0, "", fmt.Errorf("远程返回的识别词内容为空")
	}
	lowerHead := strings.ToLower(raw)
	if strings.HasPrefix(lowerHead, "<!doctype html") || strings.HasPrefix(lowerHead, "<html") {
		return "", 0, "", fmt.Errorf("返回内容为 HTML 网页而非纯文本/JSON 词库，请填写原始文件(raw)或接口地址")
	}

	parsed := extractWordsBody(raw)
	cnt := CountPublicWords(parsed)
	if cnt == 0 {
		return "", 0, "", fmt.Errorf("未解析到有效识别词条目")
	}
	return parsed, cnt, u, nil
}

// extractWordsBody supports plain text lines as well as common JSON response formats
// (e.g. `["a => b"]`, `{"data": "a => b\n..."}`, `{"data": ["a => b"]}`, `{"words": "..."}`).
func extractWordsBody(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return trimmed
	}
	var arr []string
	if err := json.Unmarshal([]byte(trimmed), &arr); err == nil && len(arr) > 0 {
		return strings.Join(arr, "\n")
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
		for _, k := range []string{"data", "words", "public_words", "content", "list", "items"} {
			v, ok := obj[k]
			if !ok || v == nil {
				continue
			}
			switch tv := v.(type) {
			case string:
				if strings.TrimSpace(tv) != "" {
					return strings.TrimSpace(tv)
				}
			case []any:
				lines := make([]string, 0, len(tv))
				for _, item := range tv {
					if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
						lines = append(lines, strings.TrimSpace(s))
					}
				}
				if len(lines) > 0 {
					return strings.Join(lines, "\n")
				}
			}
		}
	}
	return trimmed
}
