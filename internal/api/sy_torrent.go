package api

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

type parsedTorrent struct {
	InfoHash string   `json:"info_hash"`
	Name     string   `json:"name"`
	Magnet   string   `json:"magnet"`
	Trackers []string `json:"trackers,omitempty"`
}

// parseTorrentToMagnet extracts the exact raw bencoded `info` dictionary from a .torrent file,
// computes its SHA-1 v1 info_hash, and builds a clean magnet:?xt=urn:btih:... URI.
func parseTorrentToMagnet(data []byte) (parsedTorrent, error) {
	if len(data) < 10 || data[0] != 'd' {
		return parsedTorrent{}, errors.New("无效的 .torrent 种子文件格式")
	}
	var infoStart, infoEnd int
	var announce string
	var trackers []string
	var name string

	pos := 1
	for pos < len(data) && data[pos] != 'e' {
		key, next, err := bencodeReadBytes(data, pos)
		if err != nil {
			return parsedTorrent{}, errors.New("种子文件编码解析失败")
		}
		pos = next
		valStart := pos
		valEnd, err := bencodeSkipValue(data, pos)
		if err != nil {
			return parsedTorrent{}, errors.New("种子文件结构损坏")
		}
		switch string(key) {
		case "info":
			if valStart >= valEnd || data[valStart] != 'd' {
				return parsedTorrent{}, errors.New("种子文件缺少有效的 info 字典")
			}
			infoStart, infoEnd = valStart, valEnd
			name = extractBencodeDictString(data[infoStart:infoEnd], "name.utf-8")
			if name == "" {
				name = extractBencodeDictString(data[infoStart:infoEnd], "name")
			}
		case "announce":
			if b, _, e := bencodeReadBytes(data, valStart); e == nil {
				announce = strings.TrimSpace(string(b))
			}
		case "announce-list":
			trackers = append(trackers, extractAnnounceList(data[valStart:valEnd])...)
		}
		pos = valEnd
	}
	if infoStart == 0 || infoEnd <= infoStart {
		return parsedTorrent{}, errors.New("种子文件缺少 info 元数据")
	}

	sum := sha1.Sum(data[infoStart:infoEnd])
	infoHash := hex.EncodeToString(sum[:])

	allTrackers := make([]string, 0, len(trackers)+1)
	seen := map[string]bool{}
	addTr := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] || len(allTrackers) >= 8 {
			return
		}
		if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") || strings.HasPrefix(t, "udp://") {
			seen[t] = true
			allTrackers = append(allTrackers, t)
		}
	}
	addTr(announce)
	for _, tr := range trackers {
		addTr(tr)
	}

	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(infoHash)
	if name != "" {
		b.WriteString("&dn=")
		b.WriteString(url.QueryEscape(name))
	}
	for _, tr := range allTrackers {
		b.WriteString("&tr=")
		b.WriteString(url.QueryEscape(tr))
	}

	return parsedTorrent{
		InfoHash: infoHash,
		Name:     name,
		Magnet:   b.String(),
		Trackers: allTrackers,
	}, nil
}

func bencodeReadBytes(data []byte, pos int) ([]byte, int, error) {
	if pos >= len(data) || data[pos] < '0' || data[pos] > '9' {
		return nil, pos, errors.New("expected byte string")
	}
	colon := pos
	for colon < len(data) && data[colon] != ':' {
		if data[colon] < '0' || data[colon] > '9' {
			return nil, pos, errors.New("invalid string length")
		}
		colon++
	}
	if colon >= len(data) {
		return nil, pos, errors.New("unterminated string length")
	}
	n, err := strconv.Atoi(string(data[pos:colon]))
	if err != nil || n < 0 || colon+1+n > len(data) {
		return nil, pos, errors.New("string length out of bounds")
	}
	return data[colon+1 : colon+1+n], colon + 1 + n, nil
}

func bencodeSkipValue(data []byte, pos int) (int, error) {
	if pos >= len(data) {
		return pos, errors.New("unexpected EOF")
	}
	switch data[pos] {
	case 'i':
		end := pos + 1
		for end < len(data) && data[end] != 'e' {
			end++
		}
		if end >= len(data) {
			return pos, errors.New("unterminated int")
		}
		return end + 1, nil
	case 'l':
		pos++
		for pos < len(data) && data[pos] != 'e' {
			var err error
			pos, err = bencodeSkipValue(data, pos)
			if err != nil {
				return pos, err
			}
		}
		if pos >= len(data) {
			return pos, errors.New("unterminated list")
		}
		return pos + 1, nil
	case 'd':
		pos++
		for pos < len(data) && data[pos] != 'e' {
			_, next, err := bencodeReadBytes(data, pos)
			if err != nil {
				return pos, err
			}
			pos, err = bencodeSkipValue(data, next)
			if err != nil {
				return pos, err
			}
		}
		if pos >= len(data) {
			return pos, errors.New("unterminated dict")
		}
		return pos + 1, nil
	default:
		_, next, err := bencodeReadBytes(data, pos)
		return next, err
	}
}

func extractBencodeDictString(dict []byte, targetKey string) string {
	if len(dict) < 2 || dict[0] != 'd' {
		return ""
	}
	pos := 1
	for pos < len(dict) && dict[pos] != 'e' {
		k, next, err := bencodeReadBytes(dict, pos)
		if err != nil {
			return ""
		}
		valEnd, err := bencodeSkipValue(dict, next)
		if err != nil {
			return ""
		}
		if string(k) == targetKey {
			if b, _, e := bencodeReadBytes(dict, next); e == nil {
				return strings.TrimSpace(string(b))
			}
		}
		pos = valEnd
	}
	return ""
}

func extractAnnounceList(list []byte) []string {
	if len(list) < 2 || list[0] != 'l' {
		return nil
	}
	var out []string
	pos := 1
	for pos < len(list) && list[pos] != 'e' {
		if list[pos] == 'l' {
			pos++
			for pos < len(list) && list[pos] != 'e' {
				b, next, err := bencodeReadBytes(list, pos)
				if err != nil {
					return out
				}
				out = append(out, string(b))
				pos = next
			}
			if pos < len(list) && list[pos] == 'e' {
				pos++
			}
		} else {
			next, err := bencodeSkipValue(list, pos)
			if err != nil {
				return out
			}
			pos = next
		}
	}
	return out
}

func (s *Server) handleSYParseTorrent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		syProblem(w, http.StatusBadRequest, errors.New("请上传不超过 10MB 的 .torrent 种子文件"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		syProblem(w, http.StatusBadRequest, errors.New("未选择 .torrent 种子文件"))
		return
	}
	defer file.Close()
	if header != nil && header.Filename != "" && !strings.EqualFold(filepath.Ext(header.Filename), ".torrent") {
		syProblem(w, http.StatusBadRequest, errors.New("仅支持 .torrent 种子文件"))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, (10<<20)+1))
	if err != nil || len(raw) == 0 || len(raw) > 10<<20 {
		syProblem(w, http.StatusBadRequest, errors.New("读取种子文件失败"))
		return
	}
	parsed, err := parseTorrentToMagnet(raw)
	if err != nil {
		syProblem(w, http.StatusBadRequest, err)
		return
	}
	if parsed.Name == "" && header != nil {
		parsed.Name = strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	}
	writeJSON(w, http.StatusOK, parsed)
}

func syOfflineDedupKey(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	lu := strings.ToLower(u)
	if strings.HasPrefix(lu, "magnet:?") {
		if idx := strings.Index(lu, "xt=urn:btih:"); idx >= 0 {
			rest := lu[idx+len("xt=urn:btih:"):]
			if amp := strings.IndexByte(rest, '&'); amp >= 0 {
				rest = rest[:amp]
			}
			if len(rest) >= 32 && len(rest) <= 40 {
				return "btih-" + rest
			}
		}
	}
	sum := sha1.Sum([]byte(u))
	return fmt.Sprintf("off-%x", sum[:10])
}
