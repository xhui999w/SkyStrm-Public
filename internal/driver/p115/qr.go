package p115

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type QRToken struct {
	UID    string `json:"uid"`
	Time   int64  `json:"time"`
	Sign   string `json:"sign"`
	QRCode string `json:"qrcode"`
}

type QRStatus struct {
	Status  int    `json:"status"` // 0=waiting, 1=scanned, 2=confirmed, -1=expired, -2=canceled
	Message string `json:"message"`
	Cookie  string `json:"cookie,omitempty"`
	UserID  string `json:"user_id,omitempty"`
}

type AccountSummary struct {
	UserID      string `json:"user_id"`
	UserName    string `json:"user_name"`
	UsedText    string `json:"used_text"`
	TotalText   string `json:"total_text"`
	SummaryText string `json:"summary_text"`
}

// NormalizeQRApp normalizes user/UI device app identifiers into valid 115 passport QR app codes.
func NormalizeQRApp(app string) string {
	switch strings.ToLower(strings.TrimSpace(app)) {
	case "", "wechat", "wechatmini":
		return "wechatmini"
	case "alipay", "alipaymini":
		return "alipaymini"
	case "tv", "androidtv":
		return "tv"
	case "appletv":
		return "appletv"
	case "qandroid", "115manage":
		return "qandroid"
	case "115ipad", "ipad":
		return "115ipad"
	case "web":
		return "web"
	case "windows", "win":
		return "windows"
	case "mac", "macos":
		return "mac"
	case "linux":
		return "linux"
	case "ios", "iphone":
		return "ios"
	case "android":
		return "android"
	case "harmony", "harmonyos":
		return "harmony"
	case "115android", "115ios":
		return strings.ToLower(strings.TrimSpace(app))
	default:
		return strings.ToLower(strings.TrimSpace(app))
	}
}

func requestQRToken(ctx context.Context, tokenApp string) (*QRToken, error) {
	u := fmt.Sprintf("https://qrcodeapi.115.com/api/1.0/%s/1.0/token", url.PathEscape(tokenApp))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res struct {
		State int `json:"state"`
		Data  struct {
			UID    string `json:"uid"`
			Time   int64  `json:"time"`
			Sign   string `json:"sign"`
			QRCode string `json:"qrcode"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.State != 1 || res.Data.UID == "" {
		return nil, errors.New("获取 115 登录二维码失败")
	}
	return &QRToken{
		UID:    res.Data.UID,
		Time:   res.Data.Time,
		Sign:   res.Data.Sign,
		QRCode: res.Data.QRCode,
	}, nil
}

// StartQRLogin requests a fresh 115 QR login token from qrcodeapi.115.com for the target app
// (automatically falling back to the universal web token endpoint if needed).
func StartQRLogin(ctx context.Context, deviceApp ...string) (*QRToken, error) {
	target := "web"
	if len(deviceApp) > 0 && strings.TrimSpace(deviceApp[0]) != "" {
		target = NormalizeQRApp(deviceApp[0])
	}
	tok, err := requestQRToken(ctx, target)
	if err == nil {
		return tok, nil
	}
	if target != "web" {
		return requestQRToken(ctx, "web")
	}
	return nil, err
}

// FetchQRImage downloads the official PNG QR code image for a given uid.
func FetchQRImage(ctx context.Context, uid string) ([]byte, string, error) {
	u := "https://qrcodeapi.115.com/api/1.0/web/1.0/qrcode?uid=" + url.QueryEscape(uid)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return b, resp.Header.Get("Content-Type"), err
}

// PollQRStatus checks scan status and exchanges for cookie when confirmed (status=2).
func PollQRStatus(ctx context.Context, uid string, ts int64, sign, deviceApp string) (*QRStatus, error) {
	deviceApp = NormalizeQRApp(deviceApp)
	u := fmt.Sprintf("https://qrcodeapi.115.com/get/status/?uid=%s&time=%d&sign=%s",
		url.QueryEscape(uid), ts, url.QueryEscape(sign))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	cli := &http.Client{Timeout: 25 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res struct {
		State int `json:"state"`
		Data  struct {
			Status int    `json:"status"`
			Msg    string `json:"msg"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if res.State != 1 {
		return &QRStatus{Status: -1, Message: "二维码已过期，请重新生成"}, nil
	}
	switch res.Data.Status {
	case 0:
		return &QRStatus{Status: 0, Message: "等待手机 115 APP 扫码..."}, nil
	case 1:
		return &QRStatus{Status: 1, Message: "已扫码，请在手机上点击确认登录..."}, nil
	case 2:
		cookieStr, userID, err := finishQRLogin(ctx, uid, deviceApp)
		if err != nil {
			return nil, err
		}
		return &QRStatus{Status: 2, Message: "登录成功！", Cookie: cookieStr, UserID: userID}, nil
	default:
		return &QRStatus{Status: -2, Message: "登录已取消或超时"}, nil
	}
}

func finishQRLogin(ctx context.Context, uid, deviceApp string) (string, string, error) {
	endpoint := fmt.Sprintf("https://passportapi.115.com/app/1.0/%s/1.0/login/qrcode", url.PathEscape(deviceApp))
	form := url.Values{}
	form.Set("account", uid)
	form.Set("app", deviceApp)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	var res struct {
		State int    `json:"state"`
		Msg   string `json:"message"`
		Data  struct {
			UserID any `json:"user_id"`
			Cookie struct {
				UID  string `json:"UID"`
				CID  string `json:"CID"`
				SEID string `json:"SEID"`
				KID  string `json:"KID"`
			} `json:"cookie"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", "", err
	}
	if res.State != 1 || res.Data.Cookie.UID == "" {
		return "", "", fmt.Errorf("换取 115 Cookie 失败: %s", res.Msg)
	}
	parts := []string{
		"UID=" + res.Data.Cookie.UID,
		"CID=" + res.Data.Cookie.CID,
		"SEID=" + res.Data.Cookie.SEID,
	}
	if res.Data.Cookie.KID != "" {
		parts = append(parts, "KID="+res.Data.Cookie.KID)
	}
	return strings.Join(parts, "; ") + ";", fmt.Sprintf("%v", res.Data.UserID), nil
}

// CheckCookieAvailability verifies a 115 Cookie and fetches UID + storage space usage.
func CheckCookieAvailability(ctx context.Context, cookieStr, ua string) (*AccountSummary, error) {
	cookieStr = strings.TrimSpace(cookieStr)
	if cookieStr == "" {
		return nil, errors.New("Cookie 内容为空")
	}
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, webAPIBase+"/files/index_info", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", cookieStr)
	req.Header.Set("User-Agent", ua)
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res struct {
		State bool   `json:"state"`
		Error string `json:"error"`
		Data  struct {
			SpaceInfo struct {
				AllTotal struct {
					SizeFormat string `json:"size_format"`
				} `json:"all_total"`
				AllUse struct {
					SizeFormat string `json:"size_format"`
				} `json:"all_use"`
			} `json:"space_info"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if !res.State {
		return nil, fmt.Errorf("Cookie 无效或已失效: %s", res.Error)
	}
	uid := extractUIDFromCookie(cookieStr)
	used := res.Data.SpaceInfo.AllUse.SizeFormat
	total := res.Data.SpaceInfo.AllTotal.SizeFormat
	summary := fmt.Sprintf("账号: %s，容量: %s / %s", uid, used, total)
	return &AccountSummary{
		UserID:      uid,
		UsedText:    used,
		TotalText:   total,
		SummaryText: summary,
	}, nil
}

// DetectCookieVIP queries 115 user profile endpoints to determine whether the cookie belongs to a 115 VIP account.
func DetectCookieVIP(ctx context.Context, cookieStr, ua string) (bool, int64) {
	cookieStr = strings.TrimSpace(cookieStr)
	if cookieStr == "" {
		return false, 0
	}
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	}
	cli := &http.Client{Timeout: 10 * time.Second}

	parseFlexInt := func(v any) int64 {
		switch x := v.(type) {
		case float64:
			return int64(x)
		case int64:
			return x
		case int:
			return int64(x)
		case bool:
			if x {
				return 1
			}
			return 0
		case string:
			x = strings.TrimSpace(x)
			if x == "true" {
				return 1
			}
			var n int64
			_, _ = fmt.Sscanf(x, "%d", &n)
			return n
		}
		return 0
	}

	// Primary: my.115.com/?ct=ajax&ac=nav
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://my.115.com/?ct=ajax&ac=nav", nil); err == nil {
		req.Header.Set("Cookie", cookieStr)
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Referer", "https://115.com/")
		if resp, err := cli.Do(req); err == nil {
			var res struct {
				State bool           `json:"state"`
				Data  map[string]any `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			resp.Body.Close()
			if res.State && res.Data != nil {
				vip := parseFlexInt(res.Data["vip"])
				if vip <= 0 {
					vip = parseFlexInt(res.Data["is_vip"])
				}
				exp := parseFlexInt(res.Data["vip_expire"])
				if exp <= 0 {
					exp = parseFlexInt(res.Data["expire"])
				}
				return vip > 0, exp
			}
		}
	}

	// Fallback: webapi.115.com/user/info
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, webAPIBase+"/user/info", nil); err == nil {
		req.Header.Set("Cookie", cookieStr)
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Referer", "https://115.com/")
		if resp, err := cli.Do(req); err == nil {
			var res struct {
				State bool           `json:"state"`
				Data  map[string]any `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			resp.Body.Close()
			if res.State && res.Data != nil {
				vip := parseFlexInt(res.Data["vip"])
				if vip <= 0 {
					vip = parseFlexInt(res.Data["is_vip"])
				}
				exp := parseFlexInt(res.Data["vip_expire"])
				if exp <= 0 {
					exp = parseFlexInt(res.Data["expire"])
				}
				return vip > 0, exp
			}
		}
	}
	return false, 0
}

func extractUIDFromCookie(cookie string) string {
	for _, seg := range strings.Split(cookie, ";") {
		seg = strings.TrimSpace(seg)
		if strings.HasPrefix(seg, "UID=") {
			v := strings.TrimPrefix(seg, "UID=")
			if idx := strings.IndexByte(v, '_'); idx > 0 {
				return v[:idx]
			}
			return v
		}
	}
	return "unknown"
}
