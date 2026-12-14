package syncengine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

func (*mockDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) { panic("unexpected CreateShare") }

type mockDriver struct {
	tree      map[string][]p115.FileItem
	shareTree map[string][]p115.FileItem
	events    []p115.LifeEvent
	dirPaths  map[string]string
}

func (m *mockDriver) ListFiles(_ context.Context, cid string) ([]p115.FileItem, error) {
	return m.tree[cid], nil
}
func (m *mockDriver) ListShareFiles(_ context.Context, _, _, cid string) ([]p115.FileItem, error) {
	return m.shareTree[cid], nil
}
func (m *mockDriver) ReceiveShareFile(_ context.Context, _, _, _, _ string) (string, error) {
	return "pc_received", nil
}
func (m *mockDriver) GetDirPath(_ context.Context, cid string) (string, error) {
	if actual := m.dirPaths[cid]; actual != "" {
		return actual, nil
	}
	return "/影视库", nil
}
func (m *mockDriver) GetDownloadURL(_ context.Context, pickcode, _ string) (*p115.DownloadInfo, error) {
	return &p115.DownloadInfo{URL: "https://cdn.115.example/" + pickcode}, nil
}
func (m *mockDriver) DownloadBytes(_ context.Context, rawURL string, _ map[string]string) ([]byte, error) {
	return []byte("downloaded:" + rawURL), nil
}
func (m *mockDriver) ListLifeEvents(_ context.Context, since int64) ([]p115.LifeEvent, int64, error) {
	return m.events, since + 100, nil
}
func (m *mockDriver) Mkdir(_ context.Context, _, _ string) (string, error) { return "newdir", nil }
func (m *mockDriver) Move(_ context.Context, _ []string, _ string) error   { return nil }
func (m *mockDriver) Rename(_ context.Context, _, _ string) error          { return nil }
func (m *mockDriver) DeleteFiles(_ context.Context, _ []string) error      { return nil }
func (m *mockDriver) CleanRecycleBin(_ context.Context, _ string) error    { return nil }
func (m *mockDriver) UploadFile(_ context.Context, _, _ string, _ io.Reader, _ int64, _ string) error {
	return nil
}
func (m *mockDriver) AddOfflineTask(_ context.Context, _ []string, _ string) error { return nil }
func (m *mockDriver) TestAuth(_ context.Context) (string, error)                   { return "ok", nil }

type mockGetter struct{ drv p115.Driver }

func (g *mockGetter) Get(_ int64) (p115.Driver, error) { return g.drv, nil }

func TestIncrementalSyncWritesOrganizerJobsWithoutLifeEvents(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := store.DefaultFullSyncConfig()
	cfg.AccountID, cfg.RemoteCID = 1, "test-library"
	cfg.RemotePath = "/媒体库（测试）/影视库"
	cfg.LocalDir = filepath.Join(root, "影视库（测试）")
	if err := st.SaveFullSyncConfig(cfg); err != nil {
		t.Fatal(err)
	}
	target := "test-season"
	drv := &mockDriver{
		dirPaths: map[string]string{target: cfg.RemotePath + "/灯塔/Season 01", "outside": "/稳定影视库/灯塔"},
		tree: map[string][]p115.FileItem{
			target:    {{FileID: "ep2", Name: "灯塔 S01E02.mkv", PickCode: "test_ep2"}},
			"outside": {{FileID: "outside-file", Name: "越界.mkv", PickCode: "outside"}},
		},
	}
	for fileID, parent := range map[string]string{"ep2": target, "outside-file": "outside"} {
		record := &model.OrganizeRecord{RuleID: 1, FileID: fileID, Status: "done"}
		if err := st.AddOrganizedMediaRecord(ctx, record, cfg.AccountID, cfg.RemoteCID, parent); err != nil {
			t.Fatal(err)
		}
	}
	engine := NewEngine(st, &mockGetter{drv: drv}, logger.NewHub(10), "http://test")
	res, err := engine.RunConfiguredIncrementalSync(ctx)
	if err != nil || res.STRMCreated != 1 || res.OrganizedApplied != 1 || res.EventsApplied != 0 {
		t.Fatalf("unexpected incremental result: %+v, %v", res, err)
	}
	content, err := os.ReadFile(filepath.Join(cfg.LocalDir, "灯塔", "Season 01", "灯塔 S01E02.strm"))
	if err != nil || !strings.Contains(string(content), "test_ep2") {
		t.Fatalf("wrong STRM target: %q, %v", content, err)
	}
	res, err = engine.RunConfiguredIncrementalSync(ctx)
	if err != nil || res.STRMCreated != 0 || res.OrganizedApplied != 0 {
		t.Fatalf("already saved job was repeated: %+v, %v", res, err)
	}
}

func TestRetryConfiguredFileTouchesOnlySelectedSTRM(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	library := filepath.Join(root, "影视库（测试）")
	stable := filepath.Join(root, "稳定影视库.strm")
	if err := os.WriteFile(stable, []byte("stable"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := store.DefaultFullSyncConfig()
	cfg.AccountID, cfg.RemoteCID, cfg.LocalDir, cfg.DeleteOrphans = 1, "100", library, true
	if err := st.SaveFullSyncConfig(cfg); err != nil {
		t.Fatal(err)
	}
	d := &mockDriver{tree: map[string][]p115.FileItem{
		"100": {{FileID: "110", Name: "电视剧", IsDir: true}},
		"110": {{FileID: "120", Name: "灯塔.S01E02.mkv", PickCode: "selected"}, {FileID: "121", Name: "灯塔.S01E03.mkv", PickCode: "other"}},
	}}
	e := NewEngine(st, &mockGetter{drv: d}, logger.NewHub(10), "http://test")
	if err := e.RetryConfiguredFile(ctx, 1, "100", library, "120"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "电视剧", "灯塔.S01E02.strm")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "电视剧", "灯塔.S01E03.strm")); !os.IsNotExist(err) {
		t.Fatalf("the other episode should not be synchronized: %v", err)
	}
	if got, err := os.ReadFile(stable); err != nil || string(got) != "stable" {
		t.Fatalf("stable library changed: %q, %v", got, err)
	}
}

func TestFullIncrementalAndShareSync(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	acct := &model.Account{Name: "test", Mode: model.DriverModeHybrid, Enabled: true}
	if err := st.SaveAccount(acct); err != nil {
		t.Fatal(err)
	}

	strmDir := filepath.Join(tmp, "strm")
	fullCfg := store.DefaultFullSyncConfig()
	fullCfg.AccountID = acct.ID
	fullCfg.SyncMode = "fast"
	fullCfg.RemoteCID = "100"
	fullCfg.RemotePath = "/影视库"
	fullCfg.LocalDir = strmDir
	fullCfg.MinVideoMB = 50
	fullCfg.STRMBaseURL = "http://192.168.1.100:9527"
	if err := st.SaveFullSyncConfig(fullCfg); err != nil {
		t.Fatal(err)
	}

	drv := &mockDriver{
		tree: map[string][]p115.FileItem{
			"100": {
				{FileID: "200", ParentID: "100", Name: "Inception (2010)", IsDir: true},
			},
			"200": {
				{FileID: "301", ParentID: "200", PickCode: "pc301", Name: "Inception.2010.4K.mkv", Size: 200 * 1024 * 1024},
				{FileID: "302", ParentID: "200", PickCode: "pc302", Name: "sample.mp4", Size: 5 * 1024 * 1024}, // filtered by MinVideoMB=50
				{FileID: "303", ParentID: "200", PickCode: "pc303", Name: "poster.jpg", ThumbURL: "https://img.115.cdn/poster.jpg", Size: 1024},
				{FileID: "304", ParentID: "200", PickCode: "pc304", Name: "Inception.nfo", Size: 512},
			},
		},
		shareTree: map[string][]p115.FileItem{
			"0": {
				{FileID: "s1", ParentID: "0", Name: "Dune.2021.mkv", Size: 500 * 1024 * 1024},
			},
		},
	}

	eng := NewEngine(st, &mockGetter{drv: drv}, logger.NewHub(100), "http://127.0.0.1:9527")

	// 1. Full Sync
	res, err := eng.RunConfiguredFullSync(context.Background())
	if err != nil {
		t.Fatalf("full sync failed: %v", err)
	}
	if res.STRMCreated != 1 || res.SkippedTooSmall != 1 || res.ImagesSaved != 1 || res.MetaSaved != 1 {
		t.Fatalf("unexpected full sync result: %+v", res)
	}

	strmFile := filepath.Join(strmDir, "Inception (2010)", "Inception.2010.4K.strm")
	raw, err := os.ReadFile(strmFile)
	if err != nil || !strings.Contains(string(raw), "/d/pc301.mkv?") {
		t.Fatalf("invalid strm file: %v %s", err, string(raw))
	}
	if _, err := os.Stat(filepath.Join(strmDir, "Inception (2010)", "poster.jpg")); err != nil {
		t.Fatalf("expected CDN poster.jpg downloaded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(strmDir, "Inception (2010)", "Inception.nfo")); err != nil {
		t.Fatalf("expected Inception.nfo downloaded: %v", err)
	}

	// 2. Query Sync Records with filter
	page, err := st.QuerySyncRecords(model.SyncRecordQuery{Type: "file", Ext: "mkv", Page: 1, PageSize: 10})
	if err != nil || page.Total != 1 || page.Items[0].ParentName != "Inception (2010)" {
		t.Fatalf("unexpected sync records query: %+v err=%v", page, err)
	}

	// 3. Incremental Sync via Life Events
	drv.events = []p115.LifeEvent{
		{ID: "e1", Type: p115.EventAdd, FileID: "305", ParentID: "200", PickCode: "pc305", FileName: "Interstellar.2014.mkv", Size: 300 * 1024 * 1024, UpdateTime: 1001},
		{ID: "e2", Type: p115.EventDelete, FileID: "301", ParentID: "200", FileName: "Inception.2010.4K.mkv", UpdateTime: 1002},
	}
	incRes, err := eng.RunConfiguredIncrementalSync(context.Background())
	if err != nil || incRes.STRMCreated != 1 || incRes.OrphansClean != 1 {
		t.Fatalf("unexpected incremental result: %+v err=%v", incRes, err)
	}

	// 4. Share Sync & Link parser
	sc, pwd := ParseShareLink("https://115cdn.com/s/swfhd0336hf?password=g973#")
	if sc != "swfhd0336hf" || pwd != "g973" {
		t.Fatalf("parse share link failed: %s %s", sc, pwd)
	}
	shareDir := filepath.Join(tmp, "share_strm")
	shCfg := store.DefaultShareSyncConfig()
	shCfg.AccountID = acct.ID
	shCfg.ShareCode = sc
	shCfg.ReceiveCode = pwd
	shCfg.LocalDir = shareDir
	shCfg.STRMBaseURL = "http://192.168.1.100:9527"
	_ = st.SaveShareSyncConfig(shCfg)

	shRes, err := eng.RunConfiguredShareSync(context.Background())
	if err != nil || shRes.STRMCreated != 1 {
		t.Fatalf("unexpected share sync result: %+v err=%v", shRes, err)
	}
	shRaw, _ := os.ReadFile(filepath.Join(shareDir, "Dune.2021.strm"))
	if !strings.Contains(string(shRaw), "/d/115/share/1/swfhd0336hf/g973/s1/") {
		t.Fatalf("unexpected share strm content: %s", string(shRaw))
	}
}

func TestSyncBlockedUntilLocalDirSelected(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test_guard.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	acct := &model.Account{Name: "test", Mode: model.DriverModeHybrid, Enabled: true}
	_ = st.SaveAccount(acct)

	// Fresh default config has empty LocalDir -> both full & incremental sync MUST be blocked
	fc, err := st.GetFullSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	if fc.LocalDir != "" {
		t.Fatalf("expected default LocalDir empty, got %q", fc.LocalDir)
	}
	eng := NewEngine(st, &mockGetter{drv: &mockDriver{}}, logger.NewHub(32), "http://127.0.0.1:9527")
	if _, err := eng.RunConfiguredFullSync(context.Background()); err == nil || !strings.Contains(err.Error(), "本地媒体库") {
		t.Fatalf("expected full sync blocked when LocalDir empty, got err=%v", err)
	}
	if _, err := eng.RunConfiguredIncrementalSync(context.Background()); err == nil || !strings.Contains(err.Error(), "本地媒体库") {
		t.Fatalf("expected incremental sync blocked when LocalDir empty, got err=%v", err)
	}
}
