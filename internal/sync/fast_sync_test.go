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

func TestExtractPickCodeFromSTRMContent(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"http://192.168.1.100:9527/d/dho3ugp4z5yy9x2iq.flac?/昨天.2013.flac", "dho3ugp4z5yy9x2iq"},
		{"http://192.168.1.100:9627/d/ayf0e0ma33ta3htjs.mkv?/%E5%BF%A0%E7%8A%AC.mkv", "ayf0e0ma33ta3htjs"},
		{"http://192.168.1.100:9627/d/115/1/abc987xyz/movie.mkv", "abc987xyz"},
		{"http://192.168.1.100:9627/d/plaincode123", "plaincode123"},
	}
	for _, tc := range cases {
		if got := extractPickCodeFromSTRMContent(tc.in); got != tc.want {
			t.Fatalf("extractPickCode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func (*mockFastSyncDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) {
	panic("unexpected CreateShare")
}

type mockFastSyncDriver struct {
	dirs        map[string][]p115.FileItem
	flatByType  map[int][][]p115.FileItem
	dirPaths    map[string]string
	getPathHits int
}

func (m *mockFastSyncDriver) ListFiles(_ context.Context, cid string) ([]p115.FileItem, error) {
	return m.dirs[cid], nil
}
func (m *mockFastSyncDriver) ListFilesFlatByType(_ context.Context, _ string, fileType int, onPage func([]p115.FileItem, int) error) error {
	pages := m.flatByType[fileType]
	total := 0
	for _, p := range pages {
		total += len(p)
	}
	for _, p := range pages {
		if err := onPage(p, total); err != nil {
			return err
		}
	}
	return nil
}
func (m *mockFastSyncDriver) GetDirPath(_ context.Context, cid string) (string, error) {
	m.getPathHits++
	return m.dirPaths[cid], nil
}
func (m *mockFastSyncDriver) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (m *mockFastSyncDriver) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (m *mockFastSyncDriver) GetDownloadURL(context.Context, string, string) (*p115.DownloadInfo, error) {
	return &p115.DownloadInfo{URL: "http://example.com/file"}, nil
}
func (m *mockFastSyncDriver) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return []byte("downloaded"), nil
}
func (m *mockFastSyncDriver) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (m *mockFastSyncDriver) Mkdir(context.Context, string, string) (string, error) { return "", nil }
func (m *mockFastSyncDriver) Move(context.Context, []string, string) error          { return nil }
func (m *mockFastSyncDriver) Rename(context.Context, string, string) error          { return nil }
func (m *mockFastSyncDriver) DeleteFiles(context.Context, []string) error           { return nil }
func (m *mockFastSyncDriver) CleanRecycleBin(context.Context, string) error         { return nil }
func (m *mockFastSyncDriver) UploadFile(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}
func (m *mockFastSyncDriver) AddOfflineTask(context.Context, []string, string) error { return nil }
func (m *mockFastSyncDriver) TestAuth(context.Context) (string, error)               { return "ok", nil }

type singleDriverGetter struct{ drv p115.Driver }

func (g singleDriverGetter) Get(int64) (p115.Driver, error) { return g.drv, nil }

func TestRunFastFullSyncLocalSTRMAndTypedFlatPull(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "fast.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	localLib := filepath.Join(tmp, "media", "影视库")
	oldTestLib := filepath.Join(tmp, "media", "影视库（测试）")
	if err := os.MkdirAll(oldTestLib, 0o755); err != nil {
		t.Fatal(err)
	}

	// Existing SkyStrm movie STRM (old port 9527) + existing NFO
	movieDir := filepath.Join(localLib, "华语电影", "H-欢迎来龙餐馆-2026-[tmdb=1391021]")
	if err := os.MkdirAll(movieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldMovieSTRM := filepath.Join(movieDir, "欢迎来龙餐馆.2026.2160p.strm")
	if err := os.WriteFile(oldMovieSTRM, []byte("http://192.168.1.100:9527/d/pc_movie.mkv?/欢迎来龙餐馆.2026.2160p.mkv"), 0o644); err != nil {
		t.Fatal(err)
	}
	existingNFO := filepath.Join(movieDir, "欢迎来龙餐馆.2026.2160p.nfo")
	if err := os.WriteFile(existingNFO, []byte("<movie>keep-me</movie>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Existing SkyStrm TV Season 01 STRM (used to resolve cid_season_01 with 0 API calls!)
	tvSeasonDir := filepath.Join(localLib, "国产剧", "Q-庆余年-2019-[tmdb=95725]", "Season 01")
	if err := os.MkdirAll(tvSeasonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTVEp1STRM := filepath.Join(tvSeasonDir, "庆余年.2019.S01E01.strm")
	if err := os.WriteFile(oldTVEp1STRM, []byte("http://192.168.1.100:9527/d/pc_ep1.mkv?/庆余年.2019.S01E01.mkv"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Untracked SkyStrm file that must remain untouched
	untrackedCMS := filepath.Join(localLib, "AV", "keep.strm")
	if err := os.MkdirAll(filepath.Dir(untrackedCMS), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(untrackedCMS, []byte("keep-untracked"), 0o644); err != nil {
		t.Fatal(err)
	}

	// An indexed STRM outside the configured library must never be removed.
	staleTestSTRM := filepath.Join(oldTestLib, "old.strm")
	if err := os.WriteFile(staleTestSTRM, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertFileIndex(&model.FileIndex{
		TaskID: FullSyncTaskID, AccountID: 1, FileID: "stale_1", Name: "old.mkv",
		FileCategory: "video", RelPath: "old.mkv", LocalSTRM: staleTestSTRM,
	}); err != nil {
		t.Fatal(err)
	}

	inScope := filepath.Join(localLib, "stale.strm")
	if err := os.WriteFile(inScope, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertFileIndex(&model.FileIndex{
		TaskID: FullSyncTaskID, AccountID: 1, FileID: "stale_2", Name: "stale.mkv", FileCategory: "video", RelPath: "stale.mkv", LocalSTRM: inScope,
	}); err != nil {
		t.Fatal(err)
	}
	core, _ := st.GetCoreConfig()
	core.STRMBaseURL = "http://192.168.1.100:9627"
	core.STRMFormat = "pick_code_name"
	core.STRMKeepExt = true
	core.STRMExistMode = "overwrite"
	if err := st.SaveCoreConfig(core); err != nil {
		t.Fatal(err)
	}

	fc := store.DefaultFullSyncConfig()
	fc.SyncMode = "fast"
	fc.RemoteCID = "cid_root"
	fc.RemotePath = "/影视库"
	fc.LocalDir = localLib
	fc.VideoExts = []string{"mkv", "mp4", "flac"}
	fc.DeleteOrphans = true
	fc.EmbyRefreshEnabled = false
	if err := st.SaveFullSyncConfig(fc); err != nil {
		t.Fatal(err)
	}

	drv := &mockFastSyncDriver{
		dirs: map[string][]p115.FileItem{
			"cid_root": {
				{FileID: "cid_cn_movie", Name: "华语电影", IsDir: true},
				{FileID: "cid_cn_tv", Name: "国产剧", IsDir: true},
				{FileID: "cid_music", Name: "音乐", IsDir: true},
			},
			"cid_cn_movie": {
				{FileID: "cid_movie_1", Name: "H-欢迎来龙餐馆-2026-[tmdb=1391021]", IsDir: true},
			},
			"cid_cn_tv": {
				{FileID: "cid_tv_1", Name: "Q-庆余年-2019-[tmdb=95725]", IsDir: true},
			},
			"cid_music": {},
		},
		flatByType: map[int][][]p115.FileItem{
			4: { // Video
				{
					{FileID: "f_movie", ParentID: "cid_movie_1", PickCode: "pc_movie", Name: "欢迎来龙餐馆.2026.2160p.mkv", Size: 2048, SHA1: "AABBCC1122"},
					{FileID: "f_tv_ep1", ParentID: "cid_season_01", PickCode: "pc_ep1", Name: "庆余年.2019.S01E01.mkv", Size: 4096, SHA1: "DDEEFF3344"},
					{FileID: "f_tv_ep2", ParentID: "cid_season_01", PickCode: "pc_ep2", Name: "庆余年.2019.S01E02.mkv", Size: 4096, SHA1: "DDEEFF5566"},
					{FileID: "f_fallback", ParentID: "cid_deep_new", PickCode: "pc_deep", Name: "extra.mkv", Size: 1024, SHA1: "1122334455"},
				},
			},
			3: { // Audio
				{
					{FileID: "f_audio", ParentID: "cid_music", PickCode: "pc_flac", Name: "昨天.2013.flac", Size: 512, SHA1: "9988776655"},
				},
			},
		},
		dirPaths: map[string]string{
			"cid_deep_new": "/影视库/其他/新增深层目录",
		},
	}

	eng := NewEngine(st, singleDriverGetter{drv: drv}, logger.NewHub(100), "http://192.168.1.100:9627")
	res, err := eng.RunConfiguredFullSync(context.Background())
	if err != nil {
		t.Fatalf("RunConfiguredFullSync(fast): %v", err)
	}
	// 5 files total: 2 updated (oldMovieSTRM, oldTVEp1STRM), 3 created (ep2, deep, flac), 1 orphan cleaned
	if res.ScannedFiles != 5 || res.STRMCreated != 3 || res.STRMUpdated != 2 || res.OrphansClean != 1 {
		t.Fatalf("unexpected fast sync result: %+v", res)
	}
	if drv.getPathHits != 1 {
		t.Fatalf("expected exactly 1 GetDirPath fallback (only cid_deep_new), got %d", drv.getPathHits)
	}

	// Movie & TV Ep1 updated to :9627
	for _, p := range []string{oldMovieSTRM, oldTVEp1STRM} {
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), ":9627/d/") {
			t.Fatalf("expected %s updated to :9627, got %q (%v)", p, string(b), err)
		}
	}
	// New TV Ep2 created in Season 01 resolved via Ep1's local pickcode!
	if _, err := os.Stat(filepath.Join(tvSeasonDir, "庆余年.2019.S01E02.strm")); err != nil {
		t.Fatalf("expected TV Ep2 STRM created via local STRM pickcode map: %v", err)
	}
	// Audio STRM created
	if _, err := os.Stat(filepath.Join(localLib, "音乐", "昨天.2013.strm")); err != nil {
		t.Fatalf("expected audio STRM created: %v", err)
	}
	// Existing NFO & untracked SkyStrm untouched, only in-scope orphan removed
	if b, _ := os.ReadFile(existingNFO); string(b) != "<movie>keep-me</movie>" {
		t.Fatalf("expected existing NFO untouched")
	}
	if _, err := os.Stat(staleTestSTRM); err != nil {
		t.Fatalf("unrelated library modified: %v", err)
	}
	if _, err := os.Stat(inScope); !os.IsNotExist(err) {
		t.Fatal("expected in-scope orphan removed")
	}
	if _, err := os.Stat(untrackedCMS); err != nil {
		t.Fatalf("expected untracked SkyStrm preserved")
	}
	// SHA1 pool auto-populated
	if poolItem, err := st.FindSHA1PoolByPickCode("pc_ep2"); err != nil || poolItem.SHA1 != "DDEEFF5566" {
		t.Fatalf("expected SHA1 pool auto-populated, got %+v (%v)", poolItem, err)
	}
}
