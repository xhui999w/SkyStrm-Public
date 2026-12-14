package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/store"
)

func newSyncFixture(t *testing.T, d p115.Driver, mode string) (*Engine, *store.Store, string) {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := store.DefaultFullSyncConfig()
	cfg.AccountID, cfg.RemoteCID, cfg.RemotePath, cfg.LocalDir, cfg.DeleteOrphans = 1, "100", "/Movies", filepath.Join(root, "library"), true
	cfg.SyncMode = mode
	cfg.MinVideoMB = 0
	cfg.EmbyRefreshEnabled = false
	if err := st.SaveFullSyncConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return NewEngine(st, &mockGetter{drv: d}, logger.NewHub(30), "http://test"), st, cfg.LocalDir
}

func TestSyncAddThenDelete(t *testing.T) {
	drv := &mockDriver{events: []p115.LifeEvent{
		{Type: p115.EventAdd, ID: "e1", FileID: "301", ParentID: "100", FileName: "Temp.mkv", PickCode: "test301", UpdateTime: 1001},
		{Type: p115.EventDelete, ID: "e2", FileID: "301", ParentID: "100", FileName: "Temp.mkv", UpdateTime: 1002},
	}}
	eng, st, lib := newSyncFixture(t, drv, "normal")
	r, err := eng.RunConfiguredIncrementalSync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	idx, err := st.ListFileIndexByTask(FullSyncTaskID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = os.Stat(filepath.Join(lib, "Temp.strm"))
	t.Logf("applied=%d created=%d cleaned=%d index entries=%d stat=%v", r.EventsApplied, r.STRMCreated, r.OrphansClean, len(idx), err)
	if len(idx) != 0 || !os.IsNotExist(err) {
		t.Error("add+delete should leave no STRM or index")
	}
}

func TestSyncRenameWriteFailure(t *testing.T) {
	drv := &mockDriver{tree: map[string][]p115.FileItem{"100": {{FileID: "301", ParentID: "100", Name: "Old.mkv", PickCode: "pc301"}}}}
	eng, st, lib := newSyncFixture(t, drv, "normal")
	ctx := context.Background()
	if _, err := eng.RunConfiguredFullSync(ctx); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(lib, "Old.strm")
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(lib, "New.strm"), 0755); err != nil {
		t.Fatal(err)
	}
	before, err := st.GetIncrementalSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	drv.events = []p115.LifeEvent{{Type: p115.EventRename, ID: "e1", FileID: "301", ParentID: "100", FileName: "New.mkv", PickCode: "pc301", UpdateTime: before.LastEventCursor + 1}}
	_, runErr := eng.RunConfiguredIncrementalSync(ctx)
	after, err := st.GetIncrementalSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	_, statErr := os.Stat(old)
	t.Logf("oldExists=%t syncError=%v status=%s cursorDelta=%d", statErr == nil, runErr, after.LastSyncStatus, after.LastEventCursor-before.LastEventCursor)
	if runErr == nil || after.LastSyncStatus != "failed" || statErr != nil || after.LastEventCursor != before.LastEventCursor {
		t.Error("failed rename should retain original and retry position")
	}
	newName := filepath.Join(lib, "New.strm")
	if err := os.Remove(newName); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RunConfiguredIncrementalSync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("successful retry must retire old STRM")
	}
	if _, err := os.Stat(newName); err != nil {
		t.Fatal(err)
	}
}

func TestSyncSwitchLibrary(t *testing.T) {
	d := &mockDriver{tree: map[string][]p115.FileItem{"100": {{FileID: "301", ParentID: "100", Name: "Original.mkv", PickCode: "pc301"}}, "200": {{FileID: "302", ParentID: "200", Name: "Other.mkv", PickCode: "pc302"}}}}
	eng, st, lib := newSyncFixture(t, d, "normal")
	ctx := context.Background()
	if _, err := eng.RunConfiguredFullSync(ctx); err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(lib, "Original.strm")
	if _, err := os.Stat(orig); err != nil {
		t.Fatal(err)
	}
	cfg, err := st.GetFullSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RemoteCID, cfg.RemotePath, cfg.LocalDir = "200", "/TV", filepath.Join(filepath.Dir(lib), "other")
	if err := st.SaveFullSyncConfig(cfg); err != nil {
		t.Fatal(err)
	}
	r, err := eng.RunConfiguredFullSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = os.Stat(orig)
	t.Logf("oldLibrarySTRMExists=%t orphansClean=%d", err == nil, r.OrphansClean)
	if err != nil {
		t.Error("new library scan should leave previous library alone")
	}
}

type midScanDriver struct {
	*mockDriver
	changed int64
}

func (d *midScanDriver) ListFiles(_ context.Context, cid string) ([]p115.FileItem, error) {
	if cid == "100" {
		return []p115.FileItem{{FileID: "110", Name: "A", IsDir: true}, {FileID: "120", Name: "B", IsDir: true}}, nil
	}
	if cid == "120" {
		d.changed = time.Now().Unix()
	}
	return nil, nil
}
func (d *midScanDriver) ListLifeEvents(_ context.Context, since int64) ([]p115.LifeEvent, int64, error) {
	if d.changed <= since {
		return nil, since, nil
	}
	return []p115.LifeEvent{{Type: p115.EventAdd, ID: "e1", FileID: "305", ParentID: "110", FileName: "Late.mkv", PickCode: "pc305", UpdateTime: d.changed}}, d.changed, nil
}
func TestSyncAddedDuringScan(t *testing.T) {
	d := &midScanDriver{mockDriver: &mockDriver{}}
	eng, _, lib := newSyncFixture(t, d, "normal")
	ctx := context.Background()
	if _, err := eng.RunConfiguredFullSync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RunConfiguredIncrementalSync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lib, "A", "Late.strm")); err != nil {
		t.Fatal(err)
	}
}

func TestSameLocalRootKeepsLibrariesSeparate(t *testing.T) {
	d := &mockDriver{tree: map[string][]p115.FileItem{"100": {{FileID: "a", Name: "First.mkv", PickCode: "first"}}}}
	eng, st, lib := newSyncFixture(t, d, "normal")
	ctx := context.Background()
	if _, err := eng.RunConfiguredFullSync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateIncrementalSyncState("ready", "", 123); err != nil {
		t.Fatal(err)
	}
	cfg, err := st.GetFullSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RemoteCID = "200"
	if err := st.SaveFullSyncConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RunConfiguredFullSync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lib, "First.strm")); err != nil {
		t.Fatal(err)
	}
	if rows, err := st.ListFileIndexByTask(FullSyncTaskID); err != nil || len(rows) != 0 {
		t.Fatalf("unexpected active rows %v %v", rows, err)
	}
	cfg.RemoteCID = "100"
	if err := st.SaveFullSyncConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RunConfiguredIncrementalSync(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := st.ListFileIndexByTask(FullSyncTaskID); err != nil || len(rows) != 1 || rows[0].FileID != "a" {
		t.Fatalf("restore rows: %v %v", rows, err)
	}
	// mockDriver advances the restored cursor by 100.
	if inc, err := st.GetIncrementalSyncConfig(); err != nil || inc.LastEventCursor != 223 {
		t.Fatalf("cursor not restored: %v %v", inc, err)
	}
}

func TestFullSyncBusyDoesNotStartBackgroundJob(t *testing.T) {
	eng, _, _ := newSyncFixture(t, &mockDriver{}, "normal")
	if !eng.lockKey("incremental") {
		t.Fatal("lock")
	}
	defer eng.unlockKey("incremental")
	if err := eng.StartConfiguredFullSync(context.Background()); err == nil {
		t.Fatal("overlap should be rejected")
	}
}
