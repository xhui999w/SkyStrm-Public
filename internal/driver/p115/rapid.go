package p115

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/deadblue/elevengo"
	"github.com/deadblue/elevengo/option"
)

// IsRateLimitError reports whether an error indicates 115 rate-limiting / risk control (429/405/frequency cap).
func IsRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "429") ||
		strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "too many") ||
		strings.Contains(msg, "频繁") ||
		strings.Contains(msg, "风控") ||
		strings.Contains(msg, "status 405") ||
		strings.Contains(msg, "990001")
}

// IsAuthError reports whether an error indicates expired or invalid 115 credentials.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not login") ||
		strings.Contains(msg, "重新登录") ||
		strings.Contains(msg, "未登录") ||
		strings.Contains(msg, "cookie 无效") ||
		strings.Contains(msg, "cookie已失效") ||
		strings.Contains(msg, "invalid token") ||
		strings.Contains(msg, "access_token") ||
		strings.Contains(msg, "401") ||
		strings.Contains(msg, "990002") ||
		strings.Contains(msg, "credential")
}

// ParseCookieCredential extracts elevengo.Credential fields from a raw 115 Cookie header string.
func ParseCookieCredential(cookieStr string) (*elevengo.Credential, error) {
	cr := &elevengo.Credential{}
	for _, seg := range strings.Split(cookieStr, ";") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		k, v, ok := strings.Cut(seg, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch strings.ToUpper(k) {
		case "UID":
			cr.UID = v
		case "CID":
			cr.CID = v
		case "SEID":
			cr.SEID = v
		case "KID":
			cr.KID = v
		}
	}
	if cr.UID == "" || cr.CID == "" || cr.SEID == "" {
		return nil, errors.New("115 Cookie 缺少必需字段 (UID/CID/SEID)")
	}
	return cr, nil
}

// uaAwareHTTPClient adapts *http.Client for elevengo while enforcing per-account rate limiting
// and injecting an exact custom User-Agent (critical for 115 downurl UA binding).
type uaAwareHTTPClient struct {
	cli     *http.Client
	limiter *RateLimiter
	ctx     context.Context
	ua      string
}

func (u *uaAwareHTTPClient) Do(req *http.Request) (*http.Response, error) {
	if u.ctx != nil {
		req = req.WithContext(u.ctx)
	}
	if u.limiter != nil {
		if err := u.limiter.Wait(req.Context()); err != nil {
			return nil, err
		}
	}
	if u.ua != "" {
		req.Header.Set("User-Agent", u.ua)
	}
	resp, err := u.cli.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusMethodNotAllowed {
		if u.limiter != nil {
			u.limiter.Penalize(15 * time.Second)
		}
	}
	return resp, nil
}

func (c *Client) newElevengoAgent(ctx context.Context, ua string) (*elevengo.Agent, error) {
	cr, err := ParseCookieCredential(c.acct.Cookie)
	if err != nil {
		return nil, err
	}
	hc := &uaAwareHTTPClient{
		cli:     c.http,
		limiter: c.limiter,
		ctx:     ctx,
		ua:      ua,
	}
	opts := option.Agent().WithHttpClient(hc).WithCooldown(0, 0)
	agent := elevengo.New(opts)
	if err := agent.CredentialImport(cr); err != nil {
		return nil, err
	}
	return agent, nil
}

func (c *Client) getDownloadURLCookieElevengo(ctx context.Context, pickcode, ua string) (*DownloadInfo, error) {
	agent, err := c.newElevengoAgent(ctx, ua)
	if err != nil {
		return nil, err
	}
	var ticket elevengo.DownloadTicket
	if err := agent.DownloadCreateTicket(pickcode, &ticket); err != nil {
		return nil, err
	}
	if ticket.Url == "" {
		return nil, errors.New("elevengo returned empty download url")
	}
	headers := map[string]string{}
	for k, v := range ticket.Headers {
		headers[k] = v
	}
	if ua != "" {
		headers["User-Agent"] = ua
	}
	return &DownloadInfo{
		URL:     ticket.Url,
		Headers: headers,
	}, nil
}

// GetFileInfoByPickCode resolves file metadata (file_id, name, size, sha1) directly from a 115 pickcode.
// This powers zero-config SkyStrm STRM (/d/{pickcode}.mkv) resolution into the local SkyFind SHA1 pool.
func (c *Client) GetFileInfoByPickCode(ctx context.Context, pickcode string) (*FileItem, error) {
	pickcode = strings.TrimSpace(pickcode)
	if pickcode == "" {
		return nil, errors.New("empty pickcode")
	}
	if c.canCookie() {
		if item, err := c.getFileInfoCookie(ctx, pickcode); err == nil && item != nil && item.SHA1 != "" {
			return item, nil
		}
	}
	if c.canOpenAPI() {
		if item, err := c.getFileInfoOpenAPI(ctx, pickcode); err == nil && item != nil && (item.SHA1 != "" || item.FileID != "") {
			return item, nil
		}
	}
	return nil, fmt.Errorf("无法通过 pickcode=%s 获取 115 文件元数据 (SHA1)", pickcode)
}

func (c *Client) getFileInfoCookie(ctx context.Context, pickcode string) (*FileItem, error) {
	u := fmt.Sprintf("%s/files/get_info?pick_code=%s", webAPIBase, url.QueryEscape(pickcode))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", c.acct.Cookie)
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	state, _ := raw["state"].(bool)
	if !state {
		return nil, fmt.Errorf("115 files/get_info failed: %v", raw["error"])
	}
	// 115 returns data either as an object or as a 1-element array depending on endpoint version.
	var obj map[string]any
	switch d := raw["data"].(type) {
	case map[string]any:
		obj = d
	case []any:
		if len(d) > 0 {
			obj, _ = d[0].(map[string]any)
		}
	}
	if obj == nil {
		return nil, errors.New("115 files/get_info returned empty data")
	}
	item := &FileItem{
		FileID:   firstString(obj, "file_id", "fid"),
		ParentID: firstString(obj, "parent_id", "cid", "pid"),
		PickCode: firstString(obj, "pick_code", "pc"),
		Name:     firstString(obj, "file_name", "n"),
		Size:     firstInt64(obj, "size_byte", "file_size", "size", "s"),
		SHA1:     strings.ToUpper(firstString(obj, "sha1", "sha")),
	}
	if item.PickCode == "" {
		item.PickCode = pickcode
	}
	return item, nil
}

func (c *Client) getFileInfoOpenAPI(ctx context.Context, pickcode string) (*FileItem, error) {
	token, err := c.ensureOpenToken(ctx)
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/open/folder/get_info?pick_code=%s", openAPIBase, url.QueryEscape(pickcode))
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
		State   bool           `json:"state"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	if !res.State || res.Data == nil {
		return nil, fmt.Errorf("115 open get_info failed: %s", res.Message)
	}
	item := &FileItem{
		FileID:   firstString(res.Data, "file_id", "fid"),
		ParentID: firstString(res.Data, "parent_id", "pid"),
		PickCode: firstString(res.Data, "pick_code", "pc"),
		Name:     firstString(res.Data, "file_name", "fn"),
		Size:     firstInt64(res.Data, "file_size", "size_byte", "size", "fs"),
		SHA1:     strings.ToUpper(firstString(res.Data, "sha1")),
	}
	if item.PickCode == "" {
		item.PickCode = pickcode
	}
	return item, nil
}

// EnsureDir finds a child directory named dirName under parentCID, or creates it if absent.
func (c *Client) EnsureDir(ctx context.Context, parentCID, dirName string) (string, error) {
	if parentCID == "" {
		parentCID = "0"
	}
	dirName = strings.TrimSpace(dirName)
	if dirName == "" {
		dirName = "SkyStrm_Cache"
	}
	items, err := c.ListFiles(ctx, parentCID)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if it.IsDir && strings.EqualFold(it.Name, dirName) {
			return it.FileID, nil
		}
	}
	return c.Mkdir(ctx, parentCID, dirName)
}

// FetchRangeSHA1 downloads ONLY the requested byte range ("start-end", inclusive) of pickcode
// from 115 CDN and returns its uppercase hex SHA-1 hash. Used by P2P helpers and Source accounts
// to satisfy 115 rapid-upload secondary verification with negligible bandwidth/memory overhead.
func (c *Client) FetchRangeSHA1(ctx context.Context, pickcode string, rangeExpr string) (string, error) {
	start, end, err := ParseSignRange(rangeExpr)
	if err != nil {
		return "", err
	}
	// If cookie mode is available, elevengo can fetch the range directly using its download ticket
	ua := c.acct.UserAgent
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	}
	info, err := c.GetDownloadURL(ctx, pickcode, ua)
	if err != nil {
		return "", fmt.Errorf("获取 Range 校验直链失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return "", err
	}
	for k, v := range info.Headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", ua)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Range 拉取返回 HTTP %d", resp.StatusCode)
	}

	h := sha1.New()
	expected := (end - start) + 1
	n, err := io.Copy(h, io.LimitReader(resp.Body, expected))
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", errors.New("Range 拉取返回空字节")
	}
	return strings.ToUpper(hex.EncodeToString(h.Sum(nil))), nil
}

// ParseSignRange parses 115's "start-end" inclusive byte range expression.
func ParseSignRange(signRange string) (int64, int64, error) {
	parts := strings.Split(strings.TrimSpace(signRange), "-")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid sign range: %q", signRange)
	}
	start, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || start < 0 {
		return 0, 0, fmt.Errorf("invalid sign range start: %q", signRange)
	}
	end, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil || end < start {
		return 0, 0, fmt.Errorf("invalid sign range end: %q", signRange)
	}
	return start, end, nil
}

// RapidUpload performs a 115 rapid-upload (秒传) into targetCID, automatically handling
// secondary byte-range verification (status=7 / ErrImportNeedCheck) via rangeFn.
func (c *Client) RapidUpload(ctx context.Context, targetCID, fileName string, fileSize int64, sha1Hex, preID string, rangeFn RangeSHA1Func) (*RapidUploadResult, error) {
	sha1Upper := strings.ToUpper(strings.TrimSpace(sha1Hex))
	if sha1Upper == "" || fileSize <= 0 {
		return nil, errors.New("秒传缺少有效的 SHA1 或文件大小")
	}
	if targetCID == "" {
		targetCID = "0"
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = sha1Upper + ".mkv"
	}

	// OpenAPI rapid upload if configured
	if c.canOpenAPI() {
		res, err := c.rapidUploadOpenAPI(ctx, targetCID, fileName, fileSize, sha1Upper, preID, rangeFn)
		if err == nil || !c.canCookie() {
			return res, err
		}
	}

	// Cookie rapid upload via elevengo (real ec115 ECDH-P224 v4 initupload protocol)
	if c.canCookie() {
		return c.rapidUploadCookie(ctx, targetCID, fileName, fileSize, sha1Upper, rangeFn)
	}

	return nil, errors.New("目标 115 账号未配置有效凭据")
}

func (c *Client) rapidUploadOpenAPI(ctx context.Context, targetCID, fileName string, fileSize int64, sha1Upper, preID string, rangeFn RangeSHA1Func) (*RapidUploadResult, error) {
	token, err := c.ensureOpenToken(ctx)
	if err != nil {
		return nil, err
	}

	callInit := func(signKey, signVal string) (int, string, string, string, string, error) {
		form := url.Values{}
		form.Set("file_name", fileName)
		form.Set("file_size", strconv.FormatInt(fileSize, 10))
		form.Set("target", "U_1_"+targetCID)
		form.Set("fileid", sha1Upper)
		if strings.TrimSpace(preID) != "" {
			form.Set("preid", strings.ToUpper(strings.TrimSpace(preID)))
		}
		if signKey != "" {
			form.Set("sign_key", signKey)
			form.Set("sign_val", strings.ToUpper(signVal))
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/open/upload/init", strings.NewReader(form.Encode()))
		if err != nil {
			return 0, "", "", "", "", err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return 0, "", "", "", "", err
		}
		var res struct {
			State   bool   `json:"state"`
			Message string `json:"message"`
			Data    struct {
				Status    int    `json:"status"`
				PickCode  string `json:"pick_code"`
				FileID    string `json:"file_id"`
				SignKey   string `json:"sign_key"`
				SignCheck string `json:"sign_check"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return 0, "", "", "", "", err
		}
		if !res.State {
			return 0, "", "", "", "", fmt.Errorf("115 open rapid upload failed: %s", res.Message)
		}
		return res.Data.Status, res.Data.PickCode, res.Data.FileID, res.Data.SignKey, res.Data.SignCheck, nil
	}

	status, pickcode, fileID, signKey, signCheck, err := callInit("", "")
	if err != nil {
		return nil, err
	}
	if status == 7 {
		if rangeFn == nil {
			return nil, errors.New("115 要求二次 Range SHA1 校验，但无可用校验源")
		}
		signVal, err := rangeFn(ctx, signCheck)
		if err != nil {
			return nil, fmt.Errorf("二次校验 Range(%s) 计算失败: %w", signCheck, err)
		}
		status, pickcode, fileID, _, _, err = callInit(signKey, signVal)
		if err != nil {
			return nil, err
		}
	}
	if status != 2 {
		return nil, fmt.Errorf("115 open 秒传未命中 (status=%d)", status)
	}
	if pickcode == "" {
		found, err := c.findUploadedFileInDir(ctx, targetCID, sha1Upper, fileName)
		if err == nil && found != nil {
			pickcode = found.PickCode
			if fileID == "" {
				fileID = found.FileID
			}
		}
	}
	if pickcode == "" {
		return nil, errors.New("秒传成功但未在目标目录定位到 pickcode")
	}
	return &RapidUploadResult{
		FileID:   fileID,
		PickCode: pickcode,
		FileName: fileName,
		FileSize: fileSize,
		SHA1:     sha1Upper,
	}, nil
}

func (c *Client) rapidUploadCookie(ctx context.Context, targetCID, fileName string, fileSize int64, sha1Upper string, rangeFn RangeSHA1Func) (*RapidUploadResult, error) {
	// Keep elevengo's native 115Browser/<appVer> UA for uplb.115.com/4.0/initupload.php validation.
	agent, err := c.newElevengoAgent(ctx, "")
	if err != nil {
		return nil, err
	}
	ticket := &elevengo.ImportTicket{
		FileName: fileName,
		FileSize: fileSize,
		FileSha1: sha1Upper,
	}
	err = agent.Import(targetCID, ticket)
	if err != nil {
		var needCheck *elevengo.ErrImportNeedCheck
		if errors.As(err, &needCheck) {
			if rangeFn == nil {
				return nil, errors.New("115 要求二次 Range SHA1 校验，但无可用校验源")
			}
			signVal, rerr := rangeFn(ctx, needCheck.SignRange)
			if rerr != nil {
				return nil, fmt.Errorf("二次校验 Range(%s) 计算失败: %w", needCheck.SignRange, rerr)
			}
			ticket.SignKey = needCheck.SignKey
			ticket.SignValue = strings.ToUpper(signVal)
			err = agent.Import(targetCID, ticket)
		}
		if err != nil {
			return nil, fmt.Errorf("115 Cookie 秒传失败: %w", err)
		}
	}

	found, err := c.findUploadedFileInDir(ctx, targetCID, sha1Upper, fileName)
	if err != nil || found == nil || found.PickCode == "" {
		return nil, fmt.Errorf("秒传已提交但未在目录 %s 中找到文件: %v", targetCID, err)
	}
	return &RapidUploadResult{
		FileID:   found.FileID,
		PickCode: found.PickCode,
		FileName: found.Name,
		FileSize: found.Size,
		SHA1:     sha1Upper,
	}, nil
}

func (c *Client) findUploadedFileInDir(ctx context.Context, targetCID, sha1Upper, fileName string) (*FileItem, error) {
	items, err := c.ListFiles(ctx, targetCID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		it := &items[i]
		if !it.IsDir && strings.EqualFold(it.SHA1, sha1Upper) && it.PickCode != "" {
			return it, nil
		}
	}
	for i := range items {
		it := &items[i]
		if !it.IsDir && it.Name == fileName && it.PickCode != "" {
			return it, nil
		}
	}
	return nil, errors.New("file not found in target cache directory")
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case float64:
				if t != 0 {
					return strconv.FormatInt(int64(t), 10)
				}
			case json.Number:
				if s := t.String(); s != "" && s != "0" {
					return s
				}
			}
		}
	}
	return ""
}

func firstInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case float64:
				if t > 0 {
					return int64(t)
				}
			case int64:
				if t > 0 {
					return t
				}
			case string:
				if n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64); err == nil && n > 0 {
					return n
				}
			}
		}
	}
	return 0
}
