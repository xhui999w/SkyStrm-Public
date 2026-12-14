package pt

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// TRClient is a lightweight Transmission JSON-RPC client supporting automatic
// X-Transmission-Session-Id (HTTP 409) negotiation and HTTP Basic Auth.
type TRClient struct {
	rpcURL    string
	username  string
	password  string
	httpCli   *http.Client
	mu        sync.Mutex
	sessionID string
}

// TRSessionInfo summarizes Transmission daemon version and default download directory.
type TRSessionInfo struct {
	Version     string `json:"version"`
	RPCVersion  int    `json:"rpc-version"`
	DownloadDir string `json:"download-dir"`
}

// TRTorrentInfo represents core torrent metadata returned by Transmission torrent-get.
type TRTorrentInfo struct {
	ID              int64    `json:"id"`
	HashString      string   `json:"hashString"`
	Name            string   `json:"name"`
	TotalSize       int64    `json:"totalSize"`
	PercentDone     float64  `json:"percentDone"`
	RecheckProgress float64  `json:"recheckProgress"`
	LeftUntilDone   int64    `json:"leftUntilDone"`
	Status          int      `json:"status"` // 0:stopped, 1:check-wait, 2:checking, 4:downloading, 6:seeding
	DownloadDir     string   `json:"downloadDir"`
	SecondsSeeding  int64    `json:"secondsSeeding"`
	UploadRatio     float64  `json:"uploadRatio"`
	Labels          []string `json:"labels"`
	ErrorString     string   `json:"errorString"`
}

// NormalizeTRRPCURL converts either a bare base URL (http://host:9091) or full RPC path
// (http://host:9091/transmission/rpc) into a valid Transmission RPC endpoint.
func NormalizeTRRPCURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return ""
	}
	if !strings.Contains(u, "://") {
		u = "http://" + u
	}
	if strings.HasSuffix(strings.ToLower(u), "/rpc") {
		return u
	}
	if strings.HasSuffix(strings.ToLower(u), "/transmission") {
		return u + "/rpc"
	}
	return u + "/transmission/rpc"
}

func NewTRClient(baseURL, username, password string) *TRClient {
	return &TRClient{
		rpcURL:   NormalizeTRRPCURL(baseURL),
		username: strings.TrimSpace(username),
		password: password,
		httpCli:  &http.Client{Timeout: 25 * time.Second},
	}
}

type trRPCRequest struct {
	Method    string         `json:"method"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

type trRPCResponse struct {
	Result    string          `json:"result"`
	Arguments json.RawMessage `json:"arguments"`
}

func (t *TRClient) doRPC(ctx context.Context, method string, args map[string]any, out any) error {
	if t.rpcURL == "" {
		return errors.New("Transmission 地址未配置")
	}
	payload, err := json.Marshal(trRPCRequest{
		Method:    method,
		Arguments: args,
	})
	if err != nil {
		return err
	}

	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.rpcURL, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if t.username != "" || t.password != "" {
			req.SetBasicAuth(t.username, t.password)
		}
		t.mu.Lock()
		sid := t.sessionID
		t.mu.Unlock()
		if sid != "" {
			req.Header.Set("X-Transmission-Session-Id", sid)
		}

		resp, err := t.httpCli.Do(req)
		if err != nil {
			return fmt.Errorf("连接 Transmission 失败: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusConflict {
			newSID := strings.TrimSpace(resp.Header.Get("X-Transmission-Session-Id"))
			if newSID == "" {
				return errors.New("Transmission 返回 409 但缺少 X-Transmission-Session-Id")
			}
			t.mu.Lock()
			t.sessionID = newSID
			t.mu.Unlock()
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return errors.New("Transmission 认证失败，请检查用户名与密码")
		}
		if resp.StatusCode != http.StatusOK {
			txt := strings.TrimSpace(string(body))
			if len(txt) > 160 {
				txt = txt[:160]
			}
			return fmt.Errorf("Transmission RPC 返回 HTTP %d: %s", resp.StatusCode, txt)
		}

		var rpcResp trRPCResponse
		if err := json.Unmarshal(body, &rpcResp); err != nil {
			return fmt.Errorf("解析 Transmission RPC 响应失败: %w", err)
		}
		if !strings.EqualFold(strings.TrimSpace(rpcResp.Result), "success") {
			return fmt.Errorf("Transmission 返回错误: %s", rpcResp.Result)
		}
		if out != nil && len(rpcResp.Arguments) > 0 {
			if err := json.Unmarshal(rpcResp.Arguments, out); err != nil {
				return fmt.Errorf("解析 Transmission 结果字段失败: %w", err)
			}
		}
		return nil
	}
	return errors.New("Transmission Session 协商重试失败")
}

// SessionGet queries Transmission daemon version, RPC version, and default download directory.
func (t *TRClient) SessionGet(ctx context.Context) (*TRSessionInfo, error) {
	var info TRSessionInfo
	if err := t.doRPC(ctx, "session-get", map[string]any{
		"fields": []string{"version", "rpc-version", "download-dir"},
	}, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// AddTorrentBytes submits raw .torrent bytes to Transmission (for direct download or qB -> TR seeding handoff).
func (t *TRClient) AddTorrentBytes(ctx context.Context, torrentBytes []byte, downloadDir string, paused bool, labels []string) (string, error) {
	hash, _, err := t.AddTorrentBytesEx(ctx, torrentBytes, downloadDir, paused, labels)
	return hash, err
}

// AddTorrentBytesEx submits raw .torrent bytes to Transmission and reports whether the torrent already existed.
func (t *TRClient) AddTorrentBytesEx(ctx context.Context, torrentBytes []byte, downloadDir string, paused bool, labels []string) (hash string, duplicate bool, err error) {
	if len(torrentBytes) == 0 {
		return "", false, errors.New("种子内容为空")
	}
	args := map[string]any{
		"metainfo": base64.StdEncoding.EncodeToString(torrentBytes),
		"paused":   paused,
	}
	if strings.TrimSpace(downloadDir) != "" {
		args["download-dir"] = strings.TrimSpace(downloadDir)
	}
	cleanedLabels := cleanTRLabels(labels)
	if len(cleanedLabels) > 0 {
		args["labels"] = cleanedLabels
	}
	var res struct {
		TorrentAdded     *TRTorrentInfo `json:"torrent-added"`
		TorrentDuplicate *TRTorrentInfo `json:"torrent-duplicate"`
	}
	if err := t.doRPC(ctx, "torrent-add", args, &res); err != nil {
		return "", false, err
	}
	if res.TorrentAdded != nil {
		return strings.ToLower(strings.TrimSpace(res.TorrentAdded.HashString)), false, nil
	}
	if res.TorrentDuplicate != nil {
		return strings.ToLower(strings.TrimSpace(res.TorrentDuplicate.HashString)), true, nil
	}
	return "", false, nil
}

// AddTorrentURL submits a magnet or torrent URL to Transmission.
func (t *TRClient) AddTorrentURL(ctx context.Context, rawURL, downloadDir string, paused bool, labels []string) (string, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return "", errors.New("种子链接为空")
	}
	args := map[string]any{
		"filename": u,
		"paused":   paused,
	}
	if strings.TrimSpace(downloadDir) != "" {
		args["download-dir"] = strings.TrimSpace(downloadDir)
	}
	cleanedLabels := cleanTRLabels(labels)
	if len(cleanedLabels) > 0 {
		args["labels"] = cleanedLabels
	}
	var res struct {
		TorrentAdded     *TRTorrentInfo `json:"torrent-added"`
		TorrentDuplicate *TRTorrentInfo `json:"torrent-duplicate"`
	}
	if err := t.doRPC(ctx, "torrent-add", args, &res); err != nil {
		return "", err
	}
	if res.TorrentAdded != nil {
		return strings.ToLower(strings.TrimSpace(res.TorrentAdded.HashString)), nil
	}
	if res.TorrentDuplicate != nil {
		return strings.ToLower(strings.TrimSpace(res.TorrentDuplicate.HashString)), nil
	}
	return "", nil
}

// ListTorrents fetches torrents from Transmission (optionally filtered by hashes).
func (t *TRClient) ListTorrents(ctx context.Context, hashes []string) ([]TRTorrentInfo, error) {
	args := map[string]any{
		"fields": []string{
			"id", "hashString", "name", "totalSize", "percentDone", "recheckProgress", "leftUntilDone",
			"status", "downloadDir", "secondsSeeding", "uploadRatio", "labels", "errorString",
		},
	}
	if len(hashes) > 0 {
		args["ids"] = hashes
	}
	var res struct {
		Torrents []TRTorrentInfo `json:"torrents"`
	}
	if err := t.doRPC(ctx, "torrent-get", args, &res); err != nil {
		return nil, err
	}
	return res.Torrents, nil
}

// VerifyTorrent requests Transmission to verify local data for the given torrent IDs/hashes.
func (t *TRClient) VerifyTorrent(ctx context.Context, ids []any) error {
	if len(ids) == 0 {
		return nil
	}
	return t.doRPC(ctx, "torrent-verify", map[string]any{"ids": ids}, nil)
}

// SetLocation points Transmission torrents to an existing directory (with move=false, no files are moved).
// Calling this before torrent-verify ensures Transmission checks download-dir even when incomplete-dir-enabled is true.
func (t *TRClient) SetLocation(ctx context.Context, ids []any, location string, move bool) error {
	if len(ids) == 0 || strings.TrimSpace(location) == "" {
		return nil
	}
	return t.doRPC(ctx, "torrent-set-location", map[string]any{
		"ids":      ids,
		"location": strings.TrimSpace(location),
		"move":     move,
	}, nil)
}

// StartTorrent starts/resumes torrents in Transmission.
func (t *TRClient) StartTorrent(ctx context.Context, ids []any) error {
	if len(ids) == 0 {
		return nil
	}
	return t.doRPC(ctx, "torrent-start", map[string]any{"ids": ids}, nil)
}

// StopTorrent pauses/stops torrents in Transmission.
func (t *TRClient) StopTorrent(ctx context.Context, ids []any) error {
	if len(ids) == 0 {
		return nil
	}
	return t.doRPC(ctx, "torrent-stop", map[string]any{"ids": ids}, nil)
}

// RemoveTorrent removes one or more torrents (by hash or numeric ID) from Transmission.
func (t *TRClient) RemoveTorrent(ctx context.Context, ids []any, deleteLocalData bool) error {
	if len(ids) == 0 {
		return nil
	}
	return t.doRPC(ctx, "torrent-remove", map[string]any{
		"ids":               ids,
		"delete-local-data": deleteLocalData,
	}, nil)
}

func cleanTRLabels(raw []string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, s := range raw {
		for _, part := range strings.Split(s, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}
