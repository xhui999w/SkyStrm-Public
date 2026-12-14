package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skystrm/internal/store"
)

func TestSearchSYTelegramChannelsWithoutPanSou(t *testing.T) {
	mockHTML := `
<div class="tgme_widget_message_wrap" data-post="QukanMovie/101">
  <div class="tgme_widget_message_text"><b>猫头鹰与小飞象 (1984)</b><br/>链接：<a href="https://115cdn.com/s/swlfvft3zrk?password=t58d">https://115cdn.com/s/swlfvft3zrk?password=t58d</a></div>
  <time datetime="2026-12-01T06:10:00+00:00"></time>
</div>
<div class="tgme_widget_message_wrap" data-post="QukanMovie/102">
  <div class="tgme_widget_message_text"><b>你想活出怎样的人生 (2023)</b><br/>115分享：https://115.com/s/swabcdef123<br/>提取码：ab12</div>
  <time datetime="2026-12-01T07:20:00+00:00"></time>
</div>
<div class="tgme_widget_message_wrap" data-post="oneonefivewpfx/201">
  <div class="tgme_widget_message_text"><b>[电影·ed2k] 诈死游戏 (2026)</b><br/><a href="https://api.example.com/resource/b12bea366f624d8e84fcb730ec0298dc">查看资源</a></div>
  <time datetime="2026-12-01T08:30:00+00:00"></time>
</div>`

	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(mockHTML))
	}))
	defer srv.Close()

	origBase := syTGWebBase
	syTGWebBase = srv.URL + "/"
	defer func() { syTGWebBase = origBase }()

	settings := store.SYSettings{
		SearchURL: "", // PanSou intentionally empty
		Channels: []store.SYChannel{
			{ID: "QukanMovie", Name: "115网盘资源分享", Provider: "115", Active: true},
		},
	}

	// 1. Empty keyword (feed browse mode when opening 搜索 page)
	items, err := new(Server).searchSYResources(context.Background(), settings, "", "115", []string{"QukanMovie"}, true)
	if err != nil {
		t.Fatalf("expected TG feed browse without PanSou to succeed, got error: %v", err)
	}
	if gotPath != "/QukanMovie" || gotQuery != "" {
		t.Fatalf("unexpected TG request path=%q q=%q", gotPath, gotQuery)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 parsed items, got %d: %+v", len(items), items)
	}
	// Direct 115 share links sorted first (newest first), then fallback resource pages
	if items[0].URL != "https://115.com/s/swabcdef123" || items[0].Password != "ab12" {
		t.Fatalf("expected newest 115 link + extracted password ab12 first, got %+v", items[0])
	}
	if items[1].URL != "https://115cdn.com/s/swlfvft3zrk?password=t58d" || items[1].Password != "t58d" {
		t.Fatalf("expected older 115cdn link + query password t58d second, got %+v", items[1])
	}
	if !strings.Contains(items[2].URL, "api.example.com/resource/") {
		t.Fatalf("expected fallback resource page last, got %+v", items[2])
	}

	// 2. Keyword search mode without PanSou
	items2, err := new(Server).searchSYResources(context.Background(), settings, "你想活出怎样的人生", "115", []string{"QukanMovie"}, true)
	if err != nil {
		t.Fatalf("expected TG keyword search without PanSou to succeed, got error: %v", err)
	}
	if gotQuery != "你想活出怎样的人生" || len(items2) == 0 {
		t.Fatalf("unexpected keyword search result q=%q len=%d", gotQuery, len(items2))
	}

	// 3. Neither PanSou nor active channels -> clear error
	_, err = new(Server).searchSYResources(context.Background(), store.SYSettings{}, "测试", "115", nil, true)
	if err == nil || !strings.Contains(err.Error(), "Telegram 频道") {
		t.Fatalf("expected helpful channel/PanSou error, got %v", err)
	}
}
