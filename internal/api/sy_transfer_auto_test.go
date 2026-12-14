package api

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/store"
)

func TestScheduleSYPostTransferAutoOrganizeAndSync(t *testing.T) {
	oldDelay := syPostTransferDelay
	syPostTransferDelay = 20 * time.Millisecond
	t.Cleanup(func() {
		syPostTransferDelay = oldDelay
		syPostOrgTestHook = nil
		syPostSyncTestHook = nil
	})

	st, err := store.Open(filepath.Join(t.TempDir(), "post.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	orgCfg, err := st.GetOrganizeConfig()
	if err != nil {
		t.Fatal(err)
	}
	orgCfg.SourceCID = "1001"
	if err := st.SaveOrganizeConfig(orgCfg); err != nil {
		t.Fatal(err)
	}
	fullCfg, err := st.GetFullSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	fullCfg.RemoteCID = "2002"
	if err := st.SaveFullSyncConfig(fullCfg); err != nil {
		t.Fatal(err)
	}

	var orgCalls atomic.Int32
	var syncCalls atomic.Int32
	done := make(chan struct{}, 4)

	syPostOrgTestHook = func(ctx context.Context) (int, error) {
		orgCalls.Add(1)
		return 2, nil
	}
	syPostSyncTestHook = func(ctx context.Context) error {
		syncCalls.Add(1)
		done <- struct{}{}
		return nil
	}

	srv := &Server{store: st, appCtx: context.Background()}

	// Rapid bursts into 待整理 coalesce into 1 organize + 1 STRM sync
	if act := srv.scheduleSYPostTransfer("1001", "test1"); act != "organize" {
		t.Fatalf("expected organize action, got %q", act)
	}
	if act := srv.scheduleSYPostTransfer("1001", "test2"); act != "organize" {
		t.Fatalf("expected organize action, got %q", act)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for auto-organize + STRM sync")
	}
	if orgCalls.Load() != 1 || syncCalls.Load() != 1 {
		t.Fatalf("expected 1 coalesced organize + 1 sync, got org=%d sync=%d", orgCalls.Load(), syncCalls.Load())
	}

	// Direct save into 影视库根目录 triggers direct incremental sync without organize
	if act := srv.scheduleSYPostTransfer("2002", "direct"); act != "sync" {
		t.Fatalf("expected sync action, got %q", act)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for direct STRM sync")
	}
	if orgCalls.Load() != 1 || syncCalls.Load() != 2 {
		t.Fatalf("expected org=1 sync=2, got org=%d sync=%d", orgCalls.Load(), syncCalls.Load())
	}

	// Unknown CID triggers nothing
	if act := srv.scheduleSYPostTransfer("9999", "other"); act != "" {
		t.Fatalf("expected empty action for unknown CID, got %q", act)
	}
}

func TestSYChineseEpisodeParsingAndSeasonPack(t *testing.T) {
	cases := []struct {
		name   string
		dir    string
		season int
		want   int
	}{
		{"谷雨.第01集.2160p.60fps.10bit.mp4", "", 1, 1},
		{"小城良方 第12话 4K HDR10.mkv", "", 1, 12},
		{"藏海传.EP05.1080p.WEB-DL.H265.mkv", "", 1, 5},
		{"生命树_E09_DDP5.1.mp4", "", 1, 9},
		{"谷雨08.2160p.mp4", "", 1, 8},
		{"小城良方 - 03.1080p.mkv", "", 1, 3},
		{"[07].mp4", "", 1, 7},
		{"04.mkv", "", 1, 4},
		{"谷雨.第01-02集.mp4", "", 1, 0},
		{"小城良方.EP03-EP04.mkv", "", 1, 0},
		{"谷雨.第01集.预告.mp4", "", 1, 0},
		{"第2季 第01集.mp4", "", 1, 0},
		{"第2季 第01集.mp4", "", 2, 1},
		{"第06集.mp4", "第二季", 2, 6},
		{"第06集.mp4", "第一季", 2, 0},
		{"流浪地球.2026.2160p.60fps.10bit.H265.DDP5.1.mkv", "", 1, 0},
		{"谷雨.30集全.2026.4K.mp4", "", 1, 0},
	}
	for _, tc := range cases {
		got := syPackEpisodeInDir(tc.name, tc.dir, tc.season)
		if got != tc.want {
			t.Errorf("syPackEpisodeInDir(%q, %q, S%d) = %d, want %d", tc.name, tc.dir, tc.season, got, tc.want)
		}
	}
}

func TestSYPickAutoTransferVideoSkipsAds(t *testing.T) {
	d := &syFakeTransfers{share: map[string][]p115.FileItem{
		"0": {
			{FileID: "100", Name: "流浪地球2026", IsDir: true},
			{FileID: "101", Name: "扫码关注公众号免费领资源.jpg", Size: 120000},
			{FileID: "102", Name: "免责声明与更多资源.txt", Size: 2048},
		},
		"100": {
			{FileID: "201", Name: "流浪地球.2026.2160p.REMUX.mkv", Size: 25 << 30},
			{FileID: "202", Name: "官方终极预告.mp4", Size: 40 << 20},
			{FileID: "203", Name: "广告宣传片.mp4", Size: 15 << 20},
			{FileID: "204", Name: "海报.png", Size: 500000},
		},
	}}
	sub := store.SYManagedSubscription{
		SYSubscription: store.SYSubscription{ID: 1, Title: "流浪地球", Kind: "movie"},
	}
	picked, ok := syPickAutoTransferVideo(context.Background(), d, "share", "", sub)
	if !ok || picked.FileID != "201" {
		t.Fatalf("expected main feature 201, got ok=%v file=%+v", ok, picked)
	}

	// Dual versions disambiguated by Include keyword
	d2 := &syFakeTransfers{share: map[string][]p115.FileItem{
		"0": {
			{FileID: "301", Name: "沙丘3.2026.1080p.mkv", Size: 10 << 30},
			{FileID: "302", Name: "沙丘3.2026.2160p.DV.mkv", Size: 22 << 30},
			{FileID: "303", Name: "广告.txt", Size: 512},
		},
	}}
	sub2 := store.SYManagedSubscription{
		SYSubscription: store.SYSubscription{ID: 2, Title: "沙丘3", Kind: "movie"},
		Details:        store.SYSubscriptionDetails{Include: "2160p"},
	}
	picked2, ok2 := syPickAutoTransferVideo(context.Background(), d2, "share", "", sub2)
	if !ok2 || picked2.FileID != "302" {
		t.Fatalf("expected 2160p version 302, got ok=%v file=%+v", ok2, picked2)
	}
}
