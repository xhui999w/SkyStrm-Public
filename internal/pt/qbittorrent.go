package pt

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// QBClient is a lightweight qBittorrent WebAPI v2 client.
type QBClient struct {
	baseURL  string
	username string
	password string
	httpCli  *http.Client
	loggedIn bool
}

type QBTorrentInfo struct {
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	Size        int64   `json:"size"`
	Progress    float64 `json:"progress"` // 0.0 .. 1.0
	State       string  `json:"state"`
	Category    string  `json:"category"`
	Tags        string  `json:"tags"`
	Tracker     string  `json:"tracker"`
	SavePath    string  `json:"save_path"`
	ContentPath string  `json:"content_path"`
	SeedingTime int64   `json:"seeding_time"` // seconds
	Ratio       float64 `json:"ratio"`
	DlSpeed     int64   `json:"dlspeed"`
	UpSpeed     int64   `json:"upspeed"`
	AddedOn     int64   `json:"added_on"`
	Completion  int64   `json:"completion_on"`
}

func NewQBClient(baseURL, username, password string) *QBClient {
	jar, _ := cookiejar.New(nil)
	return &QBClient{
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		username: strings.TrimSpace(username),
		password: password,
		httpCli:  &http.Client{Timeout: 25 * time.Second, Jar: jar},
	}
}

func (q *QBClient) Login(ctx context.Context) error {
	if q.baseURL == "" {
		return errors.New("qBittorrent 地址未配置")
	}
	form := url.Values{}
	form.Set("username", q.username)
	form.Set("password", q.password)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.baseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", q.baseURL)
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return fmt.Errorf("连接 qBittorrent 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	txt := strings.TrimSpace(string(body))
	if resp.StatusCode != http.StatusOK || !strings.EqualFold(txt, "Ok.") {
		if txt == "" {
			txt = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return fmt.Errorf("qBittorrent 登录失败: %s", txt)
	}
	q.loggedIn = true
	return nil
}

func (q *QBClient) ensureLogin(ctx context.Context) error {
	if q.loggedIn {
		return nil
	}
	return q.Login(ctx)
}

func (q *QBClient) Version(ctx context.Context) (string, error) {
	if err := q.ensureLogin(ctx); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.baseURL+"/api/v2/app/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("qBittorrent HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return strings.TrimSpace(string(body)), nil
}

func (q *QBClient) AddTorrentBytes(ctx context.Context, fileName string, torrentBytes []byte, category, savePath, tags string) error {
	if err := q.ensureLogin(ctx); err != nil {
		return err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if fileName == "" {
		fileName = "skystrm.torrent"
	}
	part, err := mw.CreateFormFile("torrents", fileName)
	if err != nil {
		return err
	}
	if _, err := part.Write(torrentBytes); err != nil {
		return err
	}
	if strings.TrimSpace(category) != "" {
		_ = mw.WriteField("category", strings.TrimSpace(category))
	}
	if strings.TrimSpace(savePath) != "" {
		_ = mw.WriteField("savepath", strings.TrimSpace(savePath))
	}
	if strings.TrimSpace(tags) != "" {
		_ = mw.WriteField("tags", strings.TrimSpace(tags))
	}
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.baseURL+"/api/v2/torrents/add", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return fmt.Errorf("推送种子到 qBittorrent 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("qBittorrent 添加种子返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	txt := strings.TrimSpace(string(body))
	if strings.EqualFold(txt, "Fails.") {
		return errors.New("qBittorrent 拒绝了该种子文件 (Fails.)")
	}
	return nil
}

func (q *QBClient) AddTorrentURL(ctx context.Context, rawURL, category, savePath, tags string) error {
	if err := q.ensureLogin(ctx); err != nil {
		return err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("urls", strings.TrimSpace(rawURL))
	if strings.TrimSpace(category) != "" {
		_ = mw.WriteField("category", strings.TrimSpace(category))
	}
	if strings.TrimSpace(savePath) != "" {
		_ = mw.WriteField("savepath", strings.TrimSpace(savePath))
	}
	if strings.TrimSpace(tags) != "" {
		_ = mw.WriteField("tags", strings.TrimSpace(tags))
	}
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.baseURL+"/api/v2/torrents/add", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return fmt.Errorf("推送链接到 qBittorrent 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK || strings.EqualFold(strings.TrimSpace(string(body)), "Fails.") {
		return fmt.Errorf("qBittorrent 添加链接失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (q *QBClient) ListTorrents(ctx context.Context, category, hashes string) ([]QBTorrentInfo, error) {
	if err := q.ensureLogin(ctx); err != nil {
		return nil, err
	}
	u := q.baseURL + "/api/v2/torrents/info"
	params := url.Values{}
	if strings.TrimSpace(category) != "" {
		params.Set("category", strings.TrimSpace(category))
	}
	if strings.TrimSpace(hashes) != "" {
		params.Set("hashes", strings.TrimSpace(hashes))
	}
	if enc := params.Encode(); enc != "" {
		u += "?" + enc
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent 查询种子失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out []QBTorrentInfo
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (q *QBClient) DeleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error {
	if len(hashes) == 0 {
		return nil
	}
	if err := q.ensureLogin(ctx); err != nil {
		return err
	}
	form := url.Values{}
	form.Set("hashes", strings.Join(hashes, "|"))
	if deleteFiles {
		form.Set("deleteFiles", "true")
	} else {
		form.Set("deleteFiles", "false")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.baseURL+"/api/v2/torrents/delete", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("qBittorrent 删种失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

// ExportTorrent downloads the original .torrent bytes from qBittorrent (v4.5+ / v5.x).
func (q *QBClient) ExportTorrent(ctx context.Context, hash string) ([]byte, error) {
	h := strings.TrimSpace(hash)
	if h == "" {
		return nil, errors.New("种子 hash 为空")
	}
	if err := q.ensureLogin(ctx); err != nil {
		return nil, err
	}
	u := q.baseURL + "/api/v2/torrents/export?hash=" + url.QueryEscape(h)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := q.httpCli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("从 qBittorrent 导出种子失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent 导出种子返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if len(body) < 16 || body[0] != 'd' {
		return nil, errors.New("qBittorrent 返回的不是有效 .torrent 文件")
	}
	return body, nil
}

func (q *QBClient) postTorrentAction(ctx context.Context, primaryPath, fallbackPath string, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	if err := q.ensureLogin(ctx); err != nil {
		return err
	}
	doPost := func(ep string) (int, string, error) {
		form := url.Values{}
		form.Set("hashes", strings.Join(hashes, "|"))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.baseURL+ep, strings.NewReader(form.Encode()))
		if err != nil {
			return 0, "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := q.httpCli.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return resp.StatusCode, strings.TrimSpace(string(b)), nil
	}
	code, msg, err := doPost(primaryPath)
	if err != nil {
		return err
	}
	if code == http.StatusNotFound && fallbackPath != "" {
		code, msg, err = doPost(fallbackPath)
		if err != nil {
			return err
		}
	}
	if code != http.StatusOK {
		return fmt.Errorf("qBittorrent 操作 %s 失败 HTTP %d: %s", primaryPath, code, msg)
	}
	return nil
}

// StopTorrents pauses/stops torrents in qBittorrent (supports both v5 /stop and v4 /pause).
func (q *QBClient) StopTorrents(ctx context.Context, hashes []string) error {
	return q.postTorrentAction(ctx, "/api/v2/torrents/stop", "/api/v2/torrents/pause", hashes)
}

// StartTorrents starts/resumes torrents in qBittorrent (supports both v5 /start and v4 /resume).
func (q *QBClient) StartTorrents(ctx context.Context, hashes []string) error {
	return q.postTorrentAction(ctx, "/api/v2/torrents/start", "/api/v2/torrents/resume", hashes)
}

// ComputeTorrentInfoHash parses a bencoded .torrent file and returns the lowercase hex SHA-1 of the info dict.
func ComputeTorrentInfoHash(data []byte) (string, error) {
	if len(data) < 2 || data[0] != 'd' {
		return "", errors.New("not a valid bencoded torrent file")
	}
	pos := 1
	for pos < len(data) && data[pos] != 'e' {
		kStart, kEnd, next, err := bencodeReadBytes(data, pos)
		if err != nil {
			return "", err
		}
		key := string(data[kStart:kEnd])
		valStart := next
		valEnd, err := bencodeSkipValue(data, valStart)
		if err != nil {
			return "", err
		}
		if key == "info" {
			sum := sha1.Sum(data[valStart:valEnd])
			return hex.EncodeToString(sum[:]), nil
		}
		pos = valEnd
	}
	return "", errors.New("info dictionary not found in torrent")
}

func bencodeReadBytes(data []byte, pos int) (int, int, int, error) {
	colon := bytes.IndexByte(data[pos:], ':')
	if colon <= 0 {
		return 0, 0, 0, errors.New("invalid bencode string")
	}
	n := 0
	for i := 0; i < colon; i++ {
		c := data[pos+i]
		if c < '0' || c > '9' {
			return 0, 0, 0, errors.New("invalid bencode string length")
		}
		n = n*10 + int(c-'0')
	}
	start := pos + colon + 1
	end := start + n
	if end > len(data) {
		return 0, 0, 0, errors.New("truncated bencode string")
	}
	return start, end, end, nil
}

func bencodeSkipValue(data []byte, pos int) (int, error) {
	if pos >= len(data) {
		return 0, errors.New("unexpected EOF in bencode")
	}
	switch data[pos] {
	case 'i':
		end := bytes.IndexByte(data[pos+1:], 'e')
		if end < 0 {
			return 0, errors.New("unterminated bencode int")
		}
		return pos + 1 + end + 1, nil
	case 'l':
		p := pos + 1
		for p < len(data) && data[p] != 'e' {
			var err error
			p, err = bencodeSkipValue(data, p)
			if err != nil {
				return 0, err
			}
		}
		if p >= len(data) {
			return 0, errors.New("unterminated bencode list")
		}
		return p + 1, nil
	case 'd':
		p := pos + 1
		for p < len(data) && data[p] != 'e' {
			_, _, next, err := bencodeReadBytes(data, p)
			if err != nil {
				return 0, err
			}
			p, err = bencodeSkipValue(data, next)
			if err != nil {
				return 0, err
			}
		}
		if p >= len(data) {
			return 0, errors.New("unterminated bencode dict")
		}
		return p + 1, nil
	default:
		_, _, end, err := bencodeReadBytes(data, pos)
		return end, err
	}
}
