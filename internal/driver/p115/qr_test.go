package p115

import "testing"

func TestNormalizeQRApp(t *testing.T) {
	cases := map[string]string{
		"":           "wechatmini",
		"wechatmini": "wechatmini",
		"alipaymini": "alipaymini",
		"tv":         "tv",
		"appletv":    "appletv",
		"qandroid":   "qandroid",
		"ipad":       "115ipad",
		"115ipad":    "115ipad",
		"web":        "web",
		"win":        "windows",
		"windows":    "windows",
		"macos":      "mac",
		"linux":      "linux",
		"ios":        "ios",
		"android":    "android",
		"harmonyos":  "harmony",
	}
	for in, want := range cases {
		if got := NormalizeQRApp(in); got != want {
			t.Errorf("NormalizeQRApp(%q) = %q, want %q", in, got, want)
		}
	}
}
