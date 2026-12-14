package p115

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// ShareResult 是 115 生成分享链接后的结果。
type ShareResult struct {
	ShareCode   string `json:"share_code"`   // 分享码，如 swxxxxxx
	ReceiveCode string `json:"receive_code"` // 提取码（访问码），如 gae9
	ShareURL    string `json:"share_url"`    // 完整分享链接
}

var reUID = regexp.MustCompile(`(?:^|;\s*)UID=([0-9]+)`)

// shareUserID 从 cookie 的 UID= 取第一段数字（115 分享接口需要 user_id）。
func (c *Client) shareUserID() string {
	m := reUID.FindStringSubmatch(c.acct.Cookie)
	if m != nil {
		return m[1]
	}
	return ""
}

// CreateShare 用当前账号的 115 web Cookie 为一组文件/目录生成公开分享链接（带提取码），
// 并把它改成永久分享。115 现行流程是两步：
//  1. POST /share/send  (user_id,file_ids,is_asc=0,order=file_name,ignore_warn=1) -> share_code/receive_code
//  2. POST /share/updateshare (share_code,share_duration=-1) -> 永久
//
// 需要 Cookie 模式且 web cookie 有效（开放平台 OpenAPI 不支持创建分享）。
func (c *Client) CreateShare(ctx context.Context, fileIDs []string) (*ShareResult, error) {
	if !c.canCookie() {
		return nil, fmt.Errorf("生成115分享需要有效的 115 网页登录 Cookie（请在 skystrm 里扫码登录 115；OpenAPI 不支持创建分享）")
	}
	if len(fileIDs) == 0 {
		return nil, fmt.Errorf("file_ids 不能为空")
	}
	userID := c.shareUserID()
	if userID == "" {
		return nil, fmt.Errorf("无法从 115 Cookie 解析 UID，请重新登录 115")
	}

	// ---- 第一步：share/send 创建分享（ignore_warn=1 才真正创建）----
	form := url.Values{}
	form.Set("user_id", userID)
	form.Set("file_ids", strings.Join(fileIDs, ","))
	form.Set("is_asc", "0")
	form.Set("order", "file_name")
	form.Set("ignore_warn", "1")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		webAPIBase+"/share/send", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", c.acct.Cookie)
	req.Header.Set("Referer", "https://115.com/")
	req.Header.Set("Origin", "https://115.com")
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	var res struct {
		State bool   `json:"state"`
		Error string `json:"error"`
		Errno int    `json:"errno"`
		Data  struct {
			ShareCode   string `json:"share_code"`
			ReceiveCode string `json:"receive_code"`
			ShareURL    string `json:"share_url"`
			ShareTitle  string `json:"share_title"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("115 分享响应解析失败: %w [body: %s]", err, truncateBytes(body, 300))
	}
	if !res.State || res.Data.ShareCode == "" {
		msg := res.Error
		if msg == "" {
			msg = fmt.Sprintf("state=false errno=%d", res.Errno)
		}
		if res.Errno == 990001 || strings.Contains(msg, "登录") {
			return nil, fmt.Errorf("115 Cookie 已失效，请在 skystrm 重新扫码登录 115: %s", msg)
		}
		return nil, fmt.Errorf("115 生成分享失败: %s [原始: %s]", msg, truncateBytes(body, 300))
	}
	sc := res.Data.ShareCode
	rc := res.Data.ReceiveCode

	// ---- 第二步：updateshare 改永久（share_duration=-1）----
	uform := url.Values{}
	uform.Set("share_code", sc)
	uform.Set("share_duration", "-1")
	ureq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		webAPIBase+"/share/updateshare", strings.NewReader(uform.Encode()))
	if err == nil {
		ureq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		ureq.Header.Set("Cookie", c.acct.Cookie)
		ureq.Header.Set("Referer", "https://cdnres.115.com/")
		ureq.Header.Set("Origin", "https://115.com")
		// 改永久失败不致命，返回 15 天分享也可用
		_, _ = c.doRequest(ctx, ureq)
	}

	shareURL := res.Data.ShareURL
	if shareURL == "" {
		shareURL = fmt.Sprintf("https://115.com/s/%s?password=%s", sc, rc)
	}
	return &ShareResult{
		ShareCode:   sc,
		ReceiveCode: rc,
		ShareURL:    shareURL,
	}, nil
}

func truncateBytes(b []byte, n int) string {
	s := string(b)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

var _ = io.Discard
