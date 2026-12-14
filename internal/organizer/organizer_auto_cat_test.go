package organizer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/store"
)

func (*fakeOrgDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) { panic("unexpected CreateShare") }

type fakeOrgDriver struct {
	files   map[string][]p115.FileItem // parentCID -> items
	nextCID int64
	moved   map[string]string // fileID -> targetCID
	renamed map[string]string // fileID -> newName
	reads   map[string]int
}

func newFakeOrgDriver() *fakeOrgDriver {
	return &fakeOrgDriver{
		files:   map[string][]p115.FileItem{},
		nextCID: 5000,
		moved:   map[string]string{},
		renamed: map[string]string{},
		reads:   map[string]int{},
	}
}

func (f *fakeOrgDriver) ListFiles(_ context.Context, cid string) ([]p115.FileItem, error) {
	f.reads[cid]++
	return append([]p115.FileItem(nil), f.files[cid]...), nil
}

func TestOrganizeSeasonReusesDirectoryAndNoMatch(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var queries atomic.Int32
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries.Add(1)
		if r.URL.Query().Get("query") != "2022年卡塔尔世界杯" || r.URL.Query().Get("first_air_date_year") != "2022" {
			t.Errorf("unexpected TMDB query: %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"results":[]}`)
	}))
	defer tmdb.Close()
	core := store.DefaultCoreConfig()
	core.TMDBAPIDomain, core.TMDBAPIKey = tmdb.URL, "synthetic-key"
	if err := st.SaveCoreConfig(core); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, nil, logger.NewHub(10))
	cfg := store.DefaultOrganizeConfig()
	cfg.SourceCID = "100"
	driver := newFakeOrgDriver()
	for i := 1; i <= 66; i++ {
		driver.files["100"] = append(driver.files["100"], p115.FileItem{
			FileID: fmt.Sprint(i), Name: fmt.Sprintf("2022年卡塔尔世界杯.2022.S01E%02d.2160p.50fps.WEB-DL.mkv", i),
		})
	}
	sum, err := svc.runOrganizeWithDriver(context.Background(), cfg, driver, false, true, false, nil, nil, "200", time.Now(), "")
	if err != nil || sum.Organized != 66 || queries.Load() != 1 {
		t.Fatalf("want 66 organized episodes and one TMDB query, got %+v, %d queries, %v", sum, queries.Load(), err)
	}
	for cid, reads := range driver.reads {
		if reads != 1 {
			t.Fatalf("directory %s was read %d times", cid, reads)
		}
	}
}

func TestOrganizeRecognitionUsesBoundedParallelQueries(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var active, peak atomic.Int32
	const sampleSize = 12
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		concurrent := active.Add(1)
		defer active.Add(-1)
		for highest := peak.Load(); concurrent > highest; highest = peak.Load() {
			if peak.CompareAndSwap(highest, concurrent) {
				break
			}
		}
		time.Sleep(70 * time.Millisecond)
		_, _ = io.WriteString(w, `{"results":[]}`)
	}))
	defer tmdb.Close()
	core := store.DefaultCoreConfig()
	core.TMDBAPIDomain, core.TMDBAPIKey = tmdb.URL, "synthetic-key"
	if err := st.SaveCoreConfig(core); err != nil {
		t.Fatal(err)
	}
	service := NewService(st, nil, logger.NewHub(8))
	cfg := store.DefaultOrganizeConfig()
	items := make([]p115.FileItem, 0, sampleSize)
	for i := range sampleSize {
		items = append(items, p115.FileItem{Name: fmt.Sprintf("并行样本%02d.2024.mp4", i)})
	}
	measure := func(workers int) time.Duration {
		t.Helper()
		peak.Store(0)
		client, base := service.tmdbClientAndBase()
		run := &organizeTMDBRun{client: client, base: base, requests: make(map[string]*organizeTMDBLookup)}
		start := time.Now()
		results := service.recognizeOrganizeBatch(context.Background(), items, cfg, run, "", 0, workers)
		elapsed := time.Since(start)
		if peak.Load() > int32(workers) || (workers > 1 && peak.Load() < 2) {
			t.Fatalf("unexpected concurrency with %d workers: %d", workers, peak.Load())
		}
		for index, item := range items {
			if results[index] == nil || results[index].OriginalName != item.Name {
				t.Fatalf("unexpected result at %d: %+v", index, results[index])
			}
		}
		return elapsed
	}
	serial := measure(1)
	parallel := measure(organizeRecognitionWorkers)
	t.Logf("12 distinct titles with 70ms simulated TMDB latency: serial=%s parallel=%s", serial, parallel)
}
func (f *fakeOrgDriver) Mkdir(_ context.Context, parentCID, name string) (string, error) {
	f.nextCID++
	cid := fmt.Sprintf("%d", f.nextCID)
	f.files[parentCID] = append(f.files[parentCID], p115.FileItem{FileID: cid, ParentID: parentCID, Name: name, IsDir: true})
	return cid, nil
}
func (f *fakeOrgDriver) Move(_ context.Context, fileIDs []string, targetCID string) error {
	for _, id := range fileIDs {
		f.moved[id] = targetCID
	}
	return nil
}
func (f *fakeOrgDriver) Rename(_ context.Context, fileID, newName string) error {
	f.renamed[fileID] = newName
	return nil
}
func (f *fakeOrgDriver) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (f *fakeOrgDriver) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (f *fakeOrgDriver) GetDirPath(context.Context, string) (string, error) { return "/", nil }
func (f *fakeOrgDriver) GetDownloadURL(context.Context, string, string) (*p115.DownloadInfo, error) {
	return nil, nil
}
func (f *fakeOrgDriver) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return nil, nil
}
func (f *fakeOrgDriver) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (f *fakeOrgDriver) DeleteFiles(context.Context, []string) error   { return nil }
func (f *fakeOrgDriver) CleanRecycleBin(context.Context, string) error { return nil }
func (f *fakeOrgDriver) UploadFile(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}
func (f *fakeOrgDriver) AddOfflineTask(context.Context, []string, string) error { return nil }
func (f *fakeOrgDriver) TestAuth(context.Context) (string, error)               { return "ok", nil }

func TestAutoCreateCategoryFolderUnderMediaRoot(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "org_auto.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	logs := logger.NewHub(32)
	svc := NewService(st, nil, logs)
	cfg := store.DefaultOrganizeConfig()
	cfg.SourceCID = "100"
	cfg.SourcePath = "/媒体库（测试）/待整理"
	catPol, err := ParseCategoryPolicy(cfg.CategoryYAML)
	if err != nil {
		t.Fatal(err)
	}
	washPol, err := ParseWashPolicy(cfg.WashYAML)
	if err != nil {
		t.Fatal(err)
	}

	drv := newFakeOrgDriver()
	drv.files["100"] = []p115.FileItem{
		{FileID: "110", ParentID: "100", Name: "待入库电影", IsDir: true},
	}
	drv.files["110"] = []p115.FileItem{
		{FileID: "f1", ParentID: "110", Name: "The Boy and the Heron CAM.mkv", Size: 500 * 1024 * 1024},
	}

	sum, err := svc.runOrganizeWithDriver(context.Background(), cfg, drv, true, true, true, catPol, washPol, "200", time.Now(), "")
	if err != nil {
		t.Fatalf("runOrganizeWithDriver failed: %v", err)
	}
	if sum.Organized != 1 || sum.Failed != 0 || sum.ScannedDirs != 2 {
		t.Fatalf("expected 1 organized / 0 failed, got %+v", sum)
	}
	phases := []string{
		`正在扫描待整理根目录 "/媒体库（测试）/待整理" (CID=100)`,
		`正在扫描待整理子目录 "待入库电影" (CID=110`,
		"正在识别 [The Boy and the Heron CAM.mkv]", "已入库 [The Boy and the Heron CAM.mkv]", "整理完成",
	}
	for _, entry := range logs.Recent(32) {
		if len(phases) > 0 && entry.Module == "organizer" && strings.Contains(entry.Message, phases[0]) {
			phases = phases[1:]
		}
	}
	if len(phases) > 0 {
		t.Fatalf("missing organizer progress logs: %v", phases)
	}

	// Verify category folder "外语电影" was auto-created under mediaRootCID "200"
	catCID := ""
	for _, it := range drv.files["200"] {
		if it.IsDir && it.Name == "外语电影" {
			catCID = it.FileID
		}
	}
	if catCID == "" {
		t.Fatalf("expected category folder 外语电影 created under mediaRootCID 200, got %+v", drv.files["200"])
	}
	if drv.moved["f1"] == "" {
		t.Fatalf("expected file f1 moved into target movie folder")
	}
	if got := drv.renamed["f1"]; got != "The Boy and the Heron.mkv" {
		t.Fatalf("expected CAM stripped from filename, got %q", got)
	}
}
