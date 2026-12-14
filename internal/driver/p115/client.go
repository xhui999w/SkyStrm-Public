package p115

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"skystrm/internal/model"
)

const (
	openAPIBase  = "https://proapi.115.com"
	passportBase = "https://passportapi.115.com"
	webAPIBase   = "https://webapi.115.com"
	lifeAPIBase  = "https://life.115.com"
)

var (
	lifeBehaviorAppURL = openAPIBase + "/android/behavior/detail"
	lifeBehaviorWebURL = webAPIBase + "/behavior/detail"
	lixianBase         = "https://115.com"
)

type Client struct {
	mu      sync.Mutex
	acct    *model.Account
	store   AccountProvider
	http    *http.Client
	limiter *RateLimiter
}

func NewClient(acct *model.Account, store AccountProvider) *Client {
	return &Client{
		acct:    acct,
		store:   store,
		http:    &http.Client{Timeout: 30 * time.Second},
		limiter: NewRateLimiter(acct.RateLimitQPS),
	}
}

func (c *Client) canOpenAPI() bool {
	return (c.acct.Mode == model.DriverModeOpenAPI || c.acct.Mode == model.DriverModeHybrid) && c.acct.AccessToken != ""
}

func (c *Client) canCookie() bool {
	return (c.acct.Mode == model.DriverModeCookie || c.acct.Mode == model.DriverModeHybrid) && c.acct.Cookie != ""
}

func (c *Client) ensureOpenToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acct.AccessToken == "" {
		return "", errors.New("115 open api access_token not configured")
	}
	if c.acct.TokenExpireAt > 0 && time.Now().Unix() > c.acct.TokenExpireAt-300 && c.acct.RefreshToken != "" {
		form := url.Values{}
		form.Set("refresh_token", c.acct.RefreshToken)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, passportBase+"/open/refreshToken", strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if resp, err := c.http.Do(req); err == nil {
				defer resp.Body.Close()
				var res struct {
					State bool `json:"state"`
					Data  struct {
						AccessToken  string `json:"access_token"`
						RefreshToken string `json:"refresh_token"`
						ExpiresIn    int64  `json:"expires_in"`
					} `json:"data"`
				}
				if json.NewDecoder(resp.Body).Decode(&res) == nil && res.State && res.Data.AccessToken != "" {
					c.acct.AccessToken = res.Data.AccessToken
					if res.Data.RefreshToken != "" {
						c.acct.RefreshToken = res.Data.RefreshToken
					}
					if res.Data.ExpiresIn > 0 {
						c.acct.TokenExpireAt = time.Now().Unix() + res.Data.ExpiresIn
					}
					if c.store != nil {
						_ = c.store.SaveAccount(c.acct)
					}
				}
			}
		}
	}
	return c.acct.AccessToken, nil
}

func (c *Client) doRequest(ctx context.Context, req *http.Request) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.acct.UserAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 405 {
		c.limiter.Penalize(15 * time.Second)
		return nil, fmt.Errorf("115 rate limited (status %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("115 http %d: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

func (c *Client) ListFiles(ctx context.Context, cid string) ([]FileItem, error) {
	if cid == "" {
		cid = "0"
	}
	if c.canOpenAPI() {
		items, err := c.listFilesOpenAPI(ctx, cid)
		if err == nil || !c.canCookie() {
			return items, err
		}
	}
	if c.canCookie() {
		return c.listFilesCookie(ctx, cid)
	}
	return nil, errors.New("未配置有效的 115 凭据（AccessToken 或 Cookie）")
}

func (c *Client) listFilesOpenAPI(ctx context.Context, cid string) ([]FileItem, error) {
	token, err := c.ensureOpenToken(ctx)
	if err != nil {
		return nil, err
	}
	var all []FileItem
	offset := 0
	const limit = 1150
	for {
		u := fmt.Sprintf("%s/open/ufile/files?cid=%s&limit=%d&offset=%d&show_dir=1", openAPIBase, url.QueryEscape(cid), limit, offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		var res struct {
			State   bool   `json:"state"`
			Message string `json:"message"`
			Count   int    `json:"count"`
			Data    []struct {
				FID   string `json:"fid"`
				PID   string `json:"pid"`
				PC    string `json:"pc"`
				FN    string `json:"fn"`
				FC    string `json:"fc"` // "0"=dir, "1"=file
				FS    int64  `json:"fs"`
				SHA1  string `json:"sha1"`
				Thumb string `json:"thumb"`
				UO    string `json:"uo"`
				Upt   int64  `json:"upt"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return nil, err
		}
		if !res.State {
			return nil, fmt.Errorf("115 open api list failed: %s", res.Message)
		}
		for _, d := range res.Data {
			thumb := d.UO
			if thumb == "" {
				thumb = d.Thumb
			}
			all = append(all, FileItem{
				FileID:   d.FID,
				ParentID: d.PID,
				PickCode: d.PC,
				Name:     d.FN,
				Size:     d.FS,
				SHA1:     d.SHA1,
				ThumbURL: thumb,
				IsDir:    d.FC == "0",
				ModTime:  d.Upt,
			})
		}
		offset += len(res.Data)
		if len(res.Data) < limit || (res.Count > 0 && offset >= res.Count) {
			break
		}
	}
	return all, nil
}

func (c *Client) listFilesCookie(ctx context.Context, cid string) ([]FileItem, error) {
	var all []FileItem
	offset := 0
	const limit = 1150
	for {
		u := fmt.Sprintf("%s/files?aid=1&cid=%s&o=user_ptime&asc=0&offset=%d&show_dir=1&limit=%d&snap=0&record_open_time=1&format=json",
			webAPIBase, url.QueryEscape(cid), offset, limit)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		var res struct {
			State bool   `json:"state"`
			Error string `json:"error"`
			Count int    `json:"count"`
			Data  []struct {
				FID  string `json:"fid"`
				CID  string `json:"cid"`
				PID  string `json:"pid"`
				PC   string `json:"pc"`
				N    string `json:"n"`
				S    int64  `json:"s"`
				SHA1 string `json:"sha"`
				U    string `json:"u"`
				Te   string `json:"te"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return nil, err
		}
		if !res.State {
			return nil, fmt.Errorf("115 web api list failed: %s", res.Error)
		}
		for _, d := range res.Data {
			isDir := d.FID == ""
			id := d.FID
			parent := d.CID
			if isDir {
				id = d.CID
				parent = d.PID
			}
			mt, _ := strconv.ParseInt(d.Te, 10, 64)
			all = append(all, FileItem{
				FileID:   id,
				ParentID: parent,
				PickCode: d.PC,
				Name:     d.N,
				Size:     d.S,
				SHA1:     d.SHA1,
				ThumbURL: d.U,
				IsDir:    isDir,
				ModTime:  mt,
			})
		}
		offset += len(res.Data)
		if len(res.Data) < limit || (res.Count > 0 && offset >= res.Count) {
			break
		}
	}
	return all, nil
}

// ListShareFiles lists files inside a 115 share link using share/snap.
func (c *Client) ListShareFiles(ctx context.Context, shareCode, receiveCode, cid string) ([]FileItem, error) {
	if shareCode == "" {
		return nil, errors.New("分享码不能为空")
	}
	if cid == "" {
		cid = "0"
	}
	var all []FileItem
	offset := 0
	const limit = 200
	for {
		u := fmt.Sprintf("%s/share/snap?share_code=%s&receive_code=%s&cid=%s&offset=%d&limit=%d",
			webAPIBase, url.QueryEscape(shareCode), url.QueryEscape(receiveCode), url.QueryEscape(cid), offset, limit)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		if c.acct.Cookie != "" {
			req.Header.Set("Cookie", c.acct.Cookie)
		}
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		var res struct {
			State bool   `json:"state"`
			Error string `json:"error"`
			Data  struct {
				Count int `json:"count"`
				List  []struct {
					FID  string `json:"fid"`
					CID  string `json:"cid"`
					PID  string `json:"pid"`
					PC   string `json:"pc"`
					N    string `json:"n"`
					S    int64  `json:"s"`
					SHA1 string `json:"sha"`
					U    string `json:"u"`
					T    string `json:"t"`
				} `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return nil, err
		}
		if !res.State {
			return nil, fmt.Errorf("115 分享列表拉取失败: %s", res.Error)
		}
		for _, d := range res.Data.List {
			isDir := d.FID == ""
			id := d.FID
			parent := cid
			if isDir {
				id = d.CID
			}
			mt, _ := strconv.ParseInt(d.T, 10, 64)
			all = append(all, FileItem{
				FileID:   id,
				ParentID: parent,
				PickCode: d.PC,
				Name:     d.N,
				Size:     d.S,
				SHA1:     d.SHA1,
				ThumbURL: d.U,
				IsDir:    isDir,
				ModTime:  mt,
			})
		}
		offset += len(res.Data.List)
		if len(res.Data.List) < limit || (res.Data.Count > 0 && offset >= res.Data.Count) {
			break
		}
	}
	return all, nil
}

// ShareReceiveRejected means 115 explicitly refused a transfer request.
type ShareReceiveRejected struct{ Message string }

func (e *ShareReceiveRejected) Error() string { return "115 分享保存失败: " + e.Message }

// ReceiveSharedItem saves the selected item without inferring its identity from the target folder order.
func (c *Client) ReceiveSharedItem(ctx context.Context, shareCode, receiveCode, fileID, targetCID string) error {
	if !c.canCookie() {
		return errors.New("分享转存直连需要配置 115 Cookie")
	}
	if targetCID == "" {
		targetCID = "0"
	}
	form := url.Values{}
	form.Set("share_code", shareCode)
	form.Set("receive_code", receiveCode)
	form.Set("file_id", fileID)
	form.Set("cid", targetCID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/share/receive", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", c.acct.Cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return err
	}
	var res struct {
		State *bool  `json:"state"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return err
	}
	if res.State == nil {
		return errors.New("115 未返回转存结果")
	}
	if !*res.State {
		return &ShareReceiveRejected{Message: res.Error}
	}
	return nil
}

// ReceiveShareFile retains the existing return value for callers that expect a pickcode.
func (c *Client) ReceiveShareFile(ctx context.Context, shareCode, receiveCode, fileID, targetCID string) (string, error) {
	if err := c.ReceiveSharedItem(ctx, shareCode, receiveCode, fileID, targetCID); err != nil {
		return "", err
	}
	// Query targetCID newest files to locate pickcode of saved file
	items, err := c.ListFiles(ctx, targetCID)
	if err == nil && len(items) > 0 {
		for _, it := range items {
			if !it.IsDir && it.PickCode != "" {
				return it.PickCode, nil
			}
		}
	}
	return "", nil
}

// DirCrumb represents one level in a 115 folder breadcrumb trail.
type DirCrumb struct {
	CID  string `json:"cid"`
	Name string `json:"name"`
}

// BrowseDir represents a selectable subdirectory in the 115 folder picker.
type BrowseDir struct {
	CID  string `json:"cid"`
	Name string `json:"name"`
}

// BrowseResult holds directory breadcrumbs and immediate child folders for a 115 CID.
type BrowseResult struct {
	CID         string      `json:"cid"`
	Path        string      `json:"path"`
	ParentCID   string      `json:"parent_cid"`
	Breadcrumbs []DirCrumb  `json:"breadcrumbs"`
	Dirs        []BrowseDir `json:"dirs"`
}

// BrowseFolder fetches immediate subfolders and full ancestor breadcrumbs for a 115 directory
// in a single fast request when using Cookie/Web API (avoiding paginating thousands of video files).
func (c *Client) BrowseFolder(ctx context.Context, cid string) (*BrowseResult, error) {
	if strings.TrimSpace(cid) == "" {
		cid = "0"
	}
	res := &BrowseResult{
		CID:         cid,
		Path:        "/",
		Breadcrumbs: []DirCrumb{{CID: "0", Name: "根目录"}},
		Dirs:        []BrowseDir{},
	}

	if c.canCookie() {
		u := fmt.Sprintf("%s/files?aid=1&cid=%s&o=file_name&asc=1&offset=0&show_dir=1&limit=1150&snap=0&format=json",
			webAPIBase, url.QueryEscape(cid))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		body, err := c.doRequest(ctx, req)
		if err == nil {
			var parsed struct {
				State bool   `json:"state"`
				Error string `json:"error"`
				Path  []struct {
					Name string `json:"name"`
					CID  any    `json:"cid"`
				} `json:"path"`
				Data []struct {
					FID string `json:"fid"`
					CID string `json:"cid"`
					N   string `json:"n"`
				} `json:"data"`
			}
			if json.Unmarshal(body, &parsed) == nil && parsed.State {
				if len(parsed.Path) > 0 {
					crumbs := make([]DirCrumb, 0, len(parsed.Path))
					segs := make([]string, 0, len(parsed.Path))
					for _, p := range parsed.Path {
						cidStr := fmt.Sprintf("%v", p.CID)
						if cidStr == "" || cidStr == "<nil>" {
							cidStr = "0"
						}
						// Format float64 JSON numbers without scientific notation
						if f, ok := p.CID.(float64); ok {
							cidStr = strconv.FormatInt(int64(f), 10)
						}
						name := strings.TrimSpace(p.Name)
						if cidStr == "0" || name == "根目录" || name == "" {
							crumbs = append(crumbs, DirCrumb{CID: "0", Name: "根目录"})
							continue
						}
						crumbs = append(crumbs, DirCrumb{CID: cidStr, Name: name})
						segs = append(segs, name)
					}
					if len(crumbs) > 0 {
						res.Breadcrumbs = crumbs
					}
					if len(segs) > 0 {
						res.Path = "/" + strings.Join(segs, "/")
					}
					if len(crumbs) >= 2 {
						res.ParentCID = crumbs[len(crumbs)-2].CID
					}
				}
				for _, d := range parsed.Data {
					if d.FID == "" && d.CID != "" {
						res.Dirs = append(res.Dirs, BrowseDir{CID: d.CID, Name: d.N})
					}
				}
				return res, nil
			}
			if !c.canOpenAPI() {
				if parsed.Error != "" {
					return nil, fmt.Errorf("115 读取目录失败: %s", parsed.Error)
				}
				return nil, errors.New("115 Cookie 可能已失效，请重新扫码登录")
			}
		} else if !c.canOpenAPI() {
			return nil, err
		}
	}

	if c.canOpenAPI() {
		dirPath, _ := c.GetDirPath(ctx, cid)
		if dirPath != "" {
			res.Path = dirPath
		}
		items, err := c.listFilesOpenAPI(ctx, cid)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if it.IsDir {
				res.Dirs = append(res.Dirs, BrowseDir{CID: it.FileID, Name: it.Name})
			}
		}
		return res, nil
	}

	return nil, errors.New("未配置有效的 115 凭据（Cookie 或 OpenAPI Token）")
}

// GetDirPath resolves a 115 CID into its full path string like "/影视库".
func (c *Client) GetDirPath(ctx context.Context, cid string) (string, error) {
	if cid == "" || cid == "0" {
		return "/", nil
	}
	if c.canCookie() {
		u := fmt.Sprintf("%s/files?aid=1&cid=%s&limit=1&show_dir=1&format=json", webAPIBase, url.QueryEscape(cid))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err == nil {
			req.Header.Set("Cookie", c.acct.Cookie)
			if body, err := c.doRequest(ctx, req); err == nil {
				var res struct {
					State bool `json:"state"`
					Path  []struct {
						Name string `json:"name"`
						CID  any    `json:"cid"`
					} `json:"path"`
				}
				if json.Unmarshal(body, &res) == nil && res.State && len(res.Path) > 0 {
					var segs []string
					for _, p := range res.Path {
						if p.Name == "" || p.Name == "根目录" {
							continue
						}
						segs = append(segs, p.Name)
					}
					return "/" + strings.Join(segs, "/"), nil
				}
			}
		}
	}
	if c.canOpenAPI() {
		token, err := c.ensureOpenToken(ctx)
		if err == nil {
			u := fmt.Sprintf("%s/open/folder/get_info?file_id=%s", openAPIBase, url.QueryEscape(cid))
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			if body, err := c.doRequest(ctx, req); err == nil {
				var res struct {
					State bool `json:"state"`
					Data  struct {
						FileName string `json:"file_name"`
						Paths    []struct {
							FileName string `json:"file_name"`
						} `json:"paths"`
					} `json:"data"`
				}
				if json.Unmarshal(body, &res) == nil && res.State {
					var segs []string
					for _, p := range res.Data.Paths {
						if p.FileName != "" && p.FileName != "根目录" {
							segs = append(segs, p.FileName)
						}
					}
					if res.Data.FileName != "" {
						segs = append(segs, res.Data.FileName)
					}
					if len(segs) > 0 {
						return "/" + strings.Join(segs, "/"), nil
					}
				}
			}
		}
	}
	return "/" + cid, nil
}

// DownloadBytes fetches a CDN image or direct download URL without going through 115 API rate limiter for CDN links.
func (c *Client) DownloadBytes(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.acct.UserAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("download http %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) GetDownloadURL(ctx context.Context, pickcode string, userAgent string) (*DownloadInfo, error) {
	if pickcode == "" {
		return nil, errors.New("empty pickcode")
	}
	ua := userAgent
	if ua == "" {
		ua = c.acct.UserAgent
	}
	if c.canOpenAPI() {
		info, err := c.getDownloadURLOpenAPI(ctx, pickcode, ua)
		if err == nil || !c.canCookie() {
			return info, err
		}
	}
	if c.canCookie() {
		return c.getDownloadURLCookie(ctx, pickcode, ua)
	}
	return nil, errors.New("no valid 115 credentials for download url")
}

func (c *Client) getDownloadURLOpenAPI(ctx context.Context, pickcode, ua string) (*DownloadInfo, error) {
	token, err := c.ensureOpenToken(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("pick_code", pickcode)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/ufile/downurl", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", ua)
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	var res struct {
		State   bool                       `json:"state"`
		Message string                     `json:"message"`
		Data    map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	if !res.State {
		return nil, fmt.Errorf("115 open downurl failed: %s", res.Message)
	}
	for _, raw := range res.Data {
		var item struct {
			URL struct {
				URL string `json:"url"`
			} `json:"url"`
		}
		if json.Unmarshal(raw, &item) == nil && item.URL.URL != "" {
			return &DownloadInfo{
				URL:     item.URL.URL,
				Headers: map[string]string{"User-Agent": ua},
			}, nil
		}
	}
	return nil, errors.New("115 open downurl returned empty url")
}

func (c *Client) getDownloadURLCookie(ctx context.Context, pickcode, ua string) (*DownloadInfo, error) {
	// Primary: 115 Chrome ProAPI (m115 encrypted) via elevengo with exact client User-Agent passthrough.
	// This reliably serves large 4K video CDN links where legacy webapi.115.com/files/download often fails.
	if info, err := c.getDownloadURLCookieElevengo(ctx, pickcode, ua); err == nil && info != nil && info.URL != "" {
		return info, nil
	} else if err != nil && (IsRateLimitError(err) || IsAuthError(err)) {
		return nil, err
	}

	// Fallback: legacy webapi.115.com/files/download
	u := fmt.Sprintf("%s/files/download?pickcode=%s", webAPIBase, url.QueryEscape(pickcode))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", c.acct.Cookie)
	req.Header.Set("User-Agent", ua)
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	var res struct {
		State   bool   `json:"state"`
		FileURL string `json:"file_url"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	if !res.State || res.FileURL == "" {
		return nil, fmt.Errorf("115 web downurl failed: %s", res.Msg)
	}
	return &DownloadInfo{
		URL:     res.FileURL,
		Headers: map[string]string{"User-Agent": ua},
	}, nil
}

// ListLifeEvents polls 115 life-behavior detail API (requires Cookie channel).
// Uses proapi.115.com/android/behavior/detail first and falls back to webapi.115.com/behavior/detail.
// Returned events are ordered chronologically (oldest -> newest) so directory creations precede child files.
func (c *Client) ListLifeEvents(ctx context.Context, since int64) ([]LifeEvent, int64, error) {
	if !c.canCookie() {
		return nil, since, errors.New("115 生活事件增量同步需要启用 Cookie 通道")
	}

	endpoints := []string{lifeBehaviorAppURL, lifeBehaviorWebURL}
	var lastErr error
	for _, ep := range endpoints {
		if strings.TrimSpace(ep) == "" {
			continue
		}
		events, nextCursor, err := c.listLifeEventsFromEndpoint(ctx, ep, since)
		if err == nil {
			return events, nextCursor, nil
		}
		lastErr = err
		if IsRateLimitError(err) || IsAuthError(err) {
			return nil, since, err
		}
	}
	if lastErr != nil {
		return nil, since, lastErr
	}
	return nil, since, errors.New("115 生活事件接口不可用")
}

func (c *Client) listLifeEventsFromEndpoint(ctx context.Context, endpoint string, since int64) ([]LifeEvent, int64, error) {
	const (
		pageLimit = 200
		maxPages  = 5
	)

	maxCursor := since
	offset := 0
	var events []LifeEvent

	for page := 0; page < maxPages; page++ {
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}
		u := fmt.Sprintf("%s%slimit=%d&offset=%d", endpoint, sep, pageLimit, offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, since, err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return nil, since, err
		}

		items, nextOffset, err := parseLifeBehaviorResponse(body)
		if err != nil {
			return nil, since, err
		}
		if len(items) == 0 {
			break
		}

		reachedSince := false
		for _, it := range items {
			ts := it.UpdateTime
			if ts == 0 {
				ts = it.CreateTime
			}
			if ts > maxCursor {
				maxCursor = ts
			}
			if since > 0 && ts > 0 && ts <= since {
				reachedSince = true
				break
			}
			evType := mapLifeEventType(it.Type)
			if evType == "" {
				continue
			}
			events = append(events, LifeEvent{
				ID:         it.ID,
				Type:       evType,
				FileID:     it.FileID,
				ParentID:   it.ParentID,
				PickCode:   it.PickCode,
				FileName:   it.FileName,
				Size:       it.FileSize,
				SHA1:       it.SHA1,
				ThumbURL:   it.Thumb,
				IsDir:      it.FileCat == 0,
				UpdateTime: ts,
			})
		}

		if reachedSince || len(items) < pageLimit {
			break
		}
		if nextOffset > offset {
			offset = nextOffset
		} else {
			offset += len(items)
		}
	}

	// Reverse newest-first API results into chronological (oldest -> newest) order.
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, maxCursor, nil
}

type lifeBehaviorRawItem struct {
	ID         string
	Type       int
	FileID     string
	ParentID   string
	PickCode   string
	FileName   string
	FileSize   int64
	SHA1       string
	Thumb      string
	FileCat    int
	UpdateTime int64
	CreateTime int64
}

func parseLifeBehaviorResponse(body []byte) ([]lifeBehaviorRawItem, int, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		preview := string(trimmed)
		if len(preview) > 120 {
			preview = preview[:120] + "..."
		}
		return nil, 0, fmt.Errorf("115 生活事件接口返回非 JSON 内容: %s", preview)
	}

	var root map[string]any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, 0, fmt.Errorf("解析 115 生活事件响应失败: %w", err)
	}

	stateOK := false
	switch v := root["state"].(type) {
	case bool:
		stateOK = v
	case json.Number:
		if n, err := v.Int64(); err == nil && n != 0 {
			stateOK = true
		}
	}
	if !stateOK {
		msg := firstString(root, "error", "message", "msg", "errtype")
		if msg == "" {
			msg = "state=false（请确认 115 账号已开启「115 生活」操作记录且 Cookie 有效）"
		}
		return nil, 0, fmt.Errorf("115 生活事件拉取失败: %s", msg)
	}

	// 115 PHP APIs sometimes return "data": [] when there are no events.
	dataObj, ok := root["data"].(map[string]any)
	if !ok {
		return nil, 0, nil
	}

	nextOffset := int(anyToInt64(dataObj["next_offset"]))
	rawList, ok := dataObj["list"].([]any)
	if !ok || len(rawList) == 0 {
		return nil, nextOffset, nil
	}

	items := make([]lifeBehaviorRawItem, 0, len(rawList))
	for _, entry := range rawList {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		fileCat := 1
		if _, exists := m["file_category"]; exists {
			fileCat = int(anyToInt64(m["file_category"]))
		}
		items = append(items, lifeBehaviorRawItem{
			ID:         firstString(m, "id"),
			Type:       int(anyToInt64(m["type"])),
			FileID:     firstString(m, "file_id", "fid"),
			ParentID:   firstString(m, "parent_id", "pid"),
			PickCode:   firstString(m, "pick_code", "pc"),
			FileName:   firstString(m, "file_name", "name"),
			FileSize:   anyToInt64(m["file_size"]),
			SHA1:       firstString(m, "sha1", "sha"),
			Thumb:      firstString(m, "thumb"),
			FileCat:    fileCat,
			UpdateTime: anyToInt64(m["update_time"]),
			CreateTime: anyToInt64(m["create_time"]),
		})
	}
	return items, nextOffset, nil
}

func anyToInt64(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		if f, err := x.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func mapLifeEventType(code int) LifeEventType {
	switch code {
	case 1, 2, 14, 17, 18, 23:
		return EventAdd
	case 5, 6:
		return EventMove
	case 20, 24:
		return EventRename
	case 19, 22:
		return EventDelete
	default:
		return ""
	}
}

func (c *Client) Mkdir(ctx context.Context, parentCID, name string) (string, error) {
	if strings.TrimSpace(parentCID) == "" {
		parentCID = "0"
	}
	if c.canOpenAPI() {
		token, err := c.ensureOpenToken(ctx)
		if err == nil {
			form := url.Values{}
			form.Set("pid", parentCID)
			form.Set("file_name", name)
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/folder/add", strings.NewReader(form.Encode()))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if body, err := c.doRequest(ctx, req); err == nil {
				var raw map[string]any
				dec := json.NewDecoder(bytes.NewReader(body))
				dec.UseNumber()
				if dec.Decode(&raw) == nil {
					if ok, _ := raw["state"].(bool); ok {
						if data, ok := raw["data"].(map[string]any); ok {
							if id := firstString(data, "file_id", "cid", "id"); id != "" {
								return id, nil
							}
						}
						if id := firstString(raw, "file_id", "cid"); id != "" {
							return id, nil
						}
					}
				}
			}
		}
	}
	if c.canCookie() {
		form := url.Values{}
		form.Set("pid", parentCID)
		form.Set("cname", name)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/files/add", strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return "", err
		}
		var raw map[string]any
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&raw); err != nil {
			return "", err
		}
		ok, _ := raw["state"].(bool)
		if !ok {
			errMsg := firstString(raw, "error", "error_msg", "message")
			if errMsg == "" {
				errMsg = "unknown error"
			}
			return "", fmt.Errorf("115 mkdir failed: %s", errMsg)
		}
		if id := firstString(raw, "cid", "file_id", "id"); id != "" {
			return id, nil
		}
		if data, ok := raw["data"].(map[string]any); ok {
			if id := firstString(data, "cid", "file_id", "id"); id != "" {
				return id, nil
			}
		}
		return "", nil
	}
	return "", errors.New("no valid 115 credentials for mkdir")
}

func (c *Client) Move(ctx context.Context, fileIDs []string, targetCID string) error {
	if len(fileIDs) == 0 {
		return nil
	}
	if c.canOpenAPI() {
		token, err := c.ensureOpenToken(ctx)
		if err == nil {
			form := url.Values{}
			form.Set("file_ids", strings.Join(fileIDs, ","))
			form.Set("to_cid", targetCID)
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/ufile/move", strings.NewReader(form.Encode()))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if body, err := c.doRequest(ctx, req); err == nil {
				var res struct {
					State   bool   `json:"state"`
					Message string `json:"message"`
				}
				if json.Unmarshal(body, &res) == nil && res.State {
					return nil
				}
			}
		}
	}
	if c.canCookie() {
		form := url.Values{}
		form.Set("pid", targetCID)
		for i, id := range fileIDs {
			form.Set(fmt.Sprintf("fid[%d]", i), id)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/files/move", strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return err
		}
		var res struct {
			State bool   `json:"state"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return err
		}
		if !res.State {
			return fmt.Errorf("115 move failed: %s", res.Error)
		}
		return nil
	}
	return errors.New("no valid 115 credentials for move")
}

func (c *Client) Rename(ctx context.Context, fileID, newName string) error {
	if c.canOpenAPI() {
		token, err := c.ensureOpenToken(ctx)
		if err == nil {
			form := url.Values{}
			form.Set("file_id", fileID)
			form.Set("file_name", newName)
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/ufile/update", strings.NewReader(form.Encode()))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if body, err := c.doRequest(ctx, req); err == nil {
				var res struct {
					State bool `json:"state"`
				}
				if json.Unmarshal(body, &res) == nil && res.State {
					return nil
				}
			}
		}
	}
	if c.canCookie() {
		form := url.Values{}
		form.Set("fid", fileID)
		form.Set(fmt.Sprintf("files_new_name[%s]", fileID), newName)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/files/batch_rename", strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return err
		}
		var res struct {
			State bool   `json:"state"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return err
		}
		if !res.State {
			return fmt.Errorf("115 rename failed: %s", res.Error)
		}
		return nil
	}
	return errors.New("no valid 115 credentials for rename")
}

func (c *Client) DeleteFiles(ctx context.Context, fileIDs []string) error {
	if len(fileIDs) == 0 {
		return nil
	}
	if c.canOpenAPI() {
		token, err := c.ensureOpenToken(ctx)
		if err == nil {
			form := url.Values{}
			form.Set("file_ids", strings.Join(fileIDs, ","))
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/ufile/delete", strings.NewReader(form.Encode()))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if body, err := c.doRequest(ctx, req); err == nil {
				var res struct {
					State bool `json:"state"`
				}
				if json.Unmarshal(body, &res) == nil && res.State {
					return nil
				}
			}
		}
	}
	if c.canCookie() {
		form := url.Values{}
		for i, id := range fileIDs {
			form.Set(fmt.Sprintf("fid[%d]", i), id)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/rb/delete", strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return err
		}
		var res struct {
			State bool   `json:"state"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return err
		}
		if !res.State {
			return fmt.Errorf("115 delete failed: %s", res.Error)
		}
		return nil
	}
	return errors.New("no valid 115 credentials for delete")
}

func (c *Client) CleanRecycleBin(ctx context.Context, password string) error {
	if !c.canCookie() {
		return errors.New("清空 115 回收站需要配置 115 Cookie")
	}
	form := url.Values{}
	if strings.TrimSpace(password) != "" {
		form.Set("password", strings.TrimSpace(password))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/rb/clean", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", c.acct.Cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return err
	}
	var res struct {
		State bool   `json:"state"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return err
	}
	if !res.State {
		return fmt.Errorf("清空 115 回收站失败: %s", res.Error)
	}
	return nil
}

func (c *Client) UploadFile(ctx context.Context, parentCID, fileName string, r io.Reader, size int64, sha1Hex string) error {
	if !c.canOpenAPI() {
		return errors.New("metadata upload currently requires 115 open api access_token")
	}
	token, err := c.ensureOpenToken(ctx)
	if err != nil {
		return err
	}
	form := url.Values{}
	form.Set("file_name", fileName)
	form.Set("file_size", strconv.FormatInt(size, 10))
	form.Set("target", "U_1_"+parentCID)
	form.Set("fileid", strings.ToUpper(sha1Hex))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/upload/init", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return err
	}
	var res struct {
		State   bool   `json:"state"`
		Message string `json:"message"`
		Data    struct {
			Status int    `json:"status"`
			Bucket string `json:"bucket"`
			Object string `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return err
	}
	if !res.State {
		return fmt.Errorf("115 upload init failed: %s", res.Message)
	}
	if res.Data.Status == 2 {
		return nil
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", fileName)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, r); err != nil {
		return err
	}
	_ = mw.Close()
	return fmt.Errorf("115 upload requires OSS multipart upload (bucket=%s, object=%s)", res.Data.Bucket, res.Data.Object)
}

func (c *Client) AddOfflineTask(ctx context.Context, urls []string, saveCID string) error {
	cleaned := make([]string, 0, len(urls))
	for _, u := range urls {
		if s := strings.TrimSpace(u); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		return errors.New("no urls provided")
	}

	var openErr error
	if c.canOpenAPI() {
		token, err := c.ensureOpenToken(ctx)
		if err != nil {
			openErr = err
		} else {
			form := url.Values{}
			form.Set("urls", strings.Join(cleaned, "\n"))
			if saveCID != "" && saveCID != "0" {
				form.Set("wp_path_id", saveCID)
			}
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/offline/add_task_urls", strings.NewReader(form.Encode()))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			body, err := c.doRequest(ctx, req)
			if err != nil {
				openErr = err
			} else {
				var res struct {
					State   bool   `json:"state"`
					Message string `json:"message"`
					Code    int    `json:"code"`
				}
				if uerr := json.Unmarshal(body, &res); uerr != nil {
					openErr = uerr
				} else if res.State {
					return nil
				} else {
					openErr = fmt.Errorf("115 OpenAPI 离线失败: %s (code=%d)", strings.TrimSpace(res.Message), res.Code)
				}
			}
		}
	}

	if c.canCookie() {
		if err := c.addOfflineTaskViaCookie(ctx, cleaned, saveCID); err == nil {
			return nil
		} else {
			return err
		}
	}

	if openErr != nil {
		return openErr
	}
	return errors.New("未配置有效的 115 Cookie 或 OpenAPI 凭据，无法提交离线下载")
}

func (c *Client) fetchOfflineSign(ctx context.Context) (string, string, error) {
	u := fmt.Sprintf("%s/?ct=offline&ac=space&_=%d", lixianBase, time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Cookie", c.acct.Cookie)
	req.Header.Set("Referer", lixianBase+"/")
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return "", "", fmt.Errorf("获取 115 离线签名失败: %w", err)
	}
	var res struct {
		State    bool            `json:"state"`
		Sign     string          `json:"sign"`
		Time     json.RawMessage `json:"time"`
		ErrorMsg string          `json:"error_msg"`
		ErrNo    int             `json:"errno"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", "", fmt.Errorf("解析 115 离线签名响应失败: %w", err)
	}
	ts := strings.Trim(strings.TrimSpace(string(res.Time)), `"`)
	if !res.State || res.Sign == "" || ts == "" {
		msg := strings.TrimSpace(res.ErrorMsg)
		if msg == "" {
			msg = fmt.Sprintf("Cookie 可能已失效或未返回离线签名 (errno=%d)", res.ErrNo)
		}
		return "", "", fmt.Errorf("获取 115 离线签名失败: %s", msg)
	}
	return res.Sign, ts, nil
}

func (c *Client) addOfflineTaskViaCookie(ctx context.Context, urls []string, saveCID string) error {
	sign, ts, err := c.fetchOfflineSign(ctx)
	if err != nil {
		return err
	}
	uid := extractUIDFromCookie(c.acct.Cookie)
	form := url.Values{}
	form.Set("savepath", "")
	if saveCID != "" && saveCID != "0" {
		form.Set("wp_path_id", saveCID)
	}
	if uid != "" && uid != "unknown" {
		form.Set("uid", uid)
	}
	form.Set("sign", sign)
	form.Set("time", ts)

	endpoint := lixianBase + "/web/lixian/?ct=lixian&ac=add_task_url"
	if len(urls) == 1 {
		form.Set("url", urls[0])
	} else {
		endpoint = lixianBase + "/web/lixian/?ct=lixian&ac=add_task_urls"
		for i, item := range urls {
			form.Set(fmt.Sprintf("url[%d]", i), item)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", c.acct.Cookie)
	req.Header.Set("Referer", lixianBase+"/")
	req.Header.Set("Origin", lixianBase)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return fmt.Errorf("提交 115 Cookie 离线任务失败: %w", err)
	}
	var res struct {
		State    bool   `json:"state"`
		ErrCode  int    `json:"errcode"`
		ErrNo    int    `json:"errno"`
		ErrorMsg string `json:"error_msg"`
		ErrType  string `json:"errtype"`
		Message  string `json:"message"`
		Result   []struct {
			State    bool   `json:"state"`
			ErrCode  int    `json:"errcode"`
			ErrorMsg string `json:"error_msg"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return fmt.Errorf("解析 115 离线响应失败: %w", err)
	}
	// errcode 10008 means the offline task already exists in 115
	if res.ErrCode == 10008 || res.ErrNo == 10008 {
		return nil
	}
	if !res.State {
		msg := strings.TrimSpace(res.ErrorMsg)
		if msg == "" {
			msg = strings.TrimSpace(res.Message)
		}
		if msg == "" {
			msg = strings.TrimSpace(res.ErrType)
		}
		code := res.ErrCode
		if code == 0 {
			code = res.ErrNo
		}
		if msg == "" {
			msg = fmt.Sprintf("未知错误 (code=%d)", code)
		}
		return fmt.Errorf("115 离线提交被拒绝: %s", msg)
	}
	for _, item := range res.Result {
		if !item.State && item.ErrCode != 10008 {
			msg := strings.TrimSpace(item.ErrorMsg)
			if msg == "" {
				msg = fmt.Sprintf("errcode=%d", item.ErrCode)
			}
			return fmt.Errorf("115 离线提交失败: %s", msg)
		}
	}
	return nil
}

func (c *Client) TestAuth(ctx context.Context) (string, error) {
	items, err := c.ListFiles(ctx, "0")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("连接成功（模式: %s，根目录共 %d 项）", c.acct.Mode, len(items)), nil
}
