package api

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
)

type fakeInit115Driver struct {
	dirs       map[string][]p115.BrowseDir // parentCID -> child dirs
	paths      map[string]string           // cid -> path
	nextCID    int64
	mkdirCalls []string
	emptyCID   bool
}

func newFakeInit115Driver() *fakeInit115Driver {
	return &fakeInit115Driver{
		dirs:    map[string][]p115.BrowseDir{"0": {}},
		paths:   map[string]string{"0": "/"},
		nextCID: 1000,
	}
}

func (f *fakeInit115Driver) BrowseFolder(_ context.Context, cid string) (*p115.BrowseResult, error) {
	if cid == "" {
		cid = "0"
	}
	p := f.paths[cid]
	if p == "" {
		p = "/"
	}
	cp := append([]p115.BrowseDir(nil), f.dirs[cid]...)
	return &p115.BrowseResult{
		CID:         cid,
		Path:        p,
		Breadcrumbs: []p115.DirCrumb{{CID: "0", Name: "根目录"}},
		Dirs:        cp,
	}, nil
}

func (f *fakeInit115Driver) ListFiles(_ context.Context, cid string) ([]p115.FileItem, error) {
	var out []p115.FileItem
	for _, d := range f.dirs[cid] {
		out = append(out, p115.FileItem{FileID: d.CID, ParentID: cid, Name: d.Name, IsDir: true})
	}
	return out, nil
}

func (f *fakeInit115Driver) Mkdir(_ context.Context, parentCID, name string) (string, error) {
	if parentCID == "" {
		parentCID = "0"
	}
	f.mkdirCalls = append(f.mkdirCalls, parentCID+"/"+name)
	f.nextCID++
	cid := fmt.Sprintf("%d", f.nextCID)
	f.dirs[parentCID] = append(f.dirs[parentCID], p115.BrowseDir{CID: cid, Name: name})
	f.paths[cid] = join115Path(f.paths[parentCID], name)
	if f.emptyCID {
		return "", nil
	}
	return cid, nil
}

func (f *fakeInit115Driver) GetDirPath(_ context.Context, cid string) (string, error) {
	if p := f.paths[cid]; p != "" {
		return p, nil
	}
	return "/", nil
}

func (f *fakeInit115Driver) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (f *fakeInit115Driver) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (f *fakeInit115Driver) GetDownloadURL(context.Context, string, string) (*p115.DownloadInfo, error) {
	return nil, nil
}
func (f *fakeInit115Driver) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return nil, nil
}
func (f *fakeInit115Driver) CreateShare(context.Context, []string) (*p115.ShareResult, error) {
	return nil, nil
}
func (f *fakeInit115Driver) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (f *fakeInit115Driver) Move(context.Context, []string, string) error  { return nil }
func (f *fakeInit115Driver) Rename(context.Context, string, string) error  { return nil }
func (f *fakeInit115Driver) DeleteFiles(context.Context, []string) error   { return nil }
func (f *fakeInit115Driver) CleanRecycleBin(context.Context, string) error { return nil }
func (f *fakeInit115Driver) UploadFile(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}
func (f *fakeInit115Driver) AddOfflineTask(context.Context, []string, string) error { return nil }
func (f *fakeInit115Driver) TestAuth(context.Context) (string, error)               { return "ok", nil }

func TestInit115DirsCreateReuseAndPersist(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := &Server{store: st, log: logger.NewHub(32)}
	drv := newFakeInit115Driver()

	// 1. Fresh run creates all 4 folders under root and saves FullSync + Organize configs.
	res, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{})
	if err != nil {
		t.Fatalf("first init failed: %v", err)
	}
	if res.CreatedCount != 4 || res.ReusedCount != 0 || !res.Saved {
		t.Fatalf("unexpected counts/saved: %+v", res)
	}
	if len(drv.mkdirCalls) != 4 {
		t.Fatalf("expected 4 mkdir calls, got %d", len(drv.mkdirCalls))
	}
	if res.Dirs["media"].Path != "/影视库" || res.Dirs["source"].Path != "/待整理" ||
		res.Dirs["existed"].Path != "/已存在" || res.Dirs["redundant"].Path != "/冗余数据" {
		t.Fatalf("unexpected paths: %+v", res.Dirs)
	}

	fc, err := st.GetFullSyncConfig()
	if err != nil {
		t.Fatalf("get full sync config: %v", err)
	}
	if fc.RemoteCID != res.Dirs["media"].CID || fc.RemotePath != "/影视库" {
		t.Fatalf("full sync config not updated: %+v", fc)
	}

	oc, err := st.GetOrganizeConfig()
	if err != nil {
		t.Fatalf("get organize config: %v", err)
	}
	if oc.SourceCID != res.Dirs["source"].CID || oc.ExistCID != res.Dirs["existed"].CID || oc.RedundantCID != res.Dirs["redundant"].CID {
		t.Fatalf("organize config not updated: %+v", oc)
	}

	// 2. Idempotent re-run reuses all 4 without calling Mkdir again.
	res2, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{})
	if err != nil {
		t.Fatalf("second init failed: %v", err)
	}
	if res2.CreatedCount != 0 || res2.ReusedCount != 4 {
		t.Fatalf("expected 0 created / 4 reused, got %+v", res2)
	}
	if len(drv.mkdirCalls) != 4 {
		t.Fatalf("expected no additional mkdir calls, got %d", len(drv.mkdirCalls))
	}
}

func TestInit115DirsCustomParentAndEmptyCIDFallback(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test2.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := &Server{store: st, log: logger.NewHub(32)}
	drv := newFakeInit115Driver()
	drv.paths["9001"] = "/SkyStrm"
	drv.dirs["9001"] = []p115.BrowseDir{{CID: "9010", Name: "media"}}
	drv.emptyCID = true // simulate Mkdir returning empty CID -> fallback re-list

	res, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{
		ParentCID:     "9001",
		MediaName:     "MEDIA", // case-insensitive match with existing "media"
		SourceName:    "Inbox",
		ExistedName:   "Dup",
		RedundantName: "Junk",
	})
	if err != nil {
		t.Fatalf("custom parent init failed: %v", err)
	}
	if res.ReusedCount != 1 || res.CreatedCount != 3 {
		t.Fatalf("expected 1 reused / 3 created, got %+v", res)
	}
	if res.Dirs["media"].CID != "9010" || res.Dirs["media"].Status != "existed" {
		t.Fatalf("expected media dir reused: %+v", res.Dirs["media"])
	}
	if res.Dirs["source"].Path != "/SkyStrm/Inbox" || res.Dirs["source"].CID == "" {
		t.Fatalf("expected fallback CID resolved for /SkyStrm/Inbox: %+v", res.Dirs["source"])
	}
}

func TestInit115DirsValidation(t *testing.T) {
	srv := &Server{log: logger.NewHub(16)}
	drv := newFakeInit115Driver()

	if _, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{
		MediaName:  "影视库",
		SourceName: "影视库",
	}); err == nil || !strings.Contains(err.Error(), "相同") {
		t.Fatalf("expected duplicate name error, got %v", err)
	}

	if _, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{
		MediaName: "影视/库",
	}); err == nil || !strings.Contains(err.Error(), "非法字符") {
		t.Fatalf("expected invalid char error, got %v", err)
	}
}

func TestInit115DirsWithSubCategoriesAndYAMLBinding(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test_subs.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := &Server{store: st, log: logger.NewHub(32)}
	drv := newFakeInit115Driver()

	yes := true
	res, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{
		InitSubCategories: &yes,
	})
	if err != nil {
		t.Fatalf("init with sub-categories failed: %v", err)
	}
	if res.CreatedCount != 4 || res.SubCreatedCount != 12 || !res.CategoryBound {
		t.Fatalf("unexpected counts: %+v", res)
	}

	oc, err := st.GetOrganizeConfig()
	if err != nil {
		t.Fatalf("get organize config: %v", err)
	}
	pol, err := organizer.ParseCategoryPolicy(oc.CategoryYAML)
	if err != nil {
		t.Fatalf("CategoryYAML parse failed: %v\n%s", err, oc.CategoryYAML)
	}
	mAnime := pol.Match("movie", []string{"16"}, []string{"JP"}, "ja")
	if mAnime == nil || mAnime.Name != "动画电影" || mAnime.CID == "" {
		t.Fatalf("expected 动画电影 bound with real CID, got %+v", mAnime)
	}
	tvJP := pol.Match("tv", []string{"16"}, []string{"JP"}, "ja")
	if tvJP == nil || tvJP.Name != "日番" || tvJP.CID == "" {
		t.Fatalf("expected 日番 bound with real CID, got %+v", tvJP)
	}
	tvOther := pol.Match("tv", nil, nil, "")
	if tvOther == nil || tvOther.Name != "其他" || tvOther.CID == "" {
		t.Fatalf("expected 其他 bound with real CID, got %+v", tvOther)
	}

	// Re-run in OnlySubCategories mode: should reuse all 12 without creating duplicates
	res2, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{
		OnlySubCategories: true,
	})
	if err != nil {
		t.Fatalf("only-sub rerun failed: %v", err)
	}
	if res2.SubCreatedCount != 0 || res2.SubReusedCount != 12 {
		t.Fatalf("expected 0 created / 12 reused, got %+v", res2)
	}
}

func TestInit115DirsCustomCategoryRulesAndRoundTrip(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := &Server{store: st, log: logger.NewHub(32)}
	drv := newFakeInit115Driver()

	// Step 1: Top-level directories only (no sub-categories mixed in)
	resTop, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{})
	if err != nil {
		t.Fatalf("top-level init failed: %v", err)
	}
	if resTop.CreatedCount != 4 || resTop.SubCreatedCount != 0 || resTop.CategoryBound {
		t.Fatalf("expected only 4 top-level dirs without sub-categories, got %+v", resTop)
	}

	// Step 2: Custom user-edited secondary categories (including custom names, shared folder name 纪录片 across movie+tv, and pure extra folder 演唱会)
	customRules := []organizer.CategorySpec{
		{Section: "movie", Name: "二次元电影", GenreIDs: "16"},
		{Section: "movie", Name: "港产片", OriginCountry: "HK"},
		{Section: "movie", Name: "纪录片", GenreIDs: "99"},
		{Section: "movie", Name: "欧美大片"},
		{Section: "tv", Name: "纪录片", GenreIDs: "99"},
		{Section: "tv", Name: "下饭综艺", GenreIDs: "10764, 10767"},
		{Section: "tv", Name: "其他剧集"},
		{Section: "extra", Name: "演唱会"},
	}
	resSubs, err := srv.init115DirsWithDriver(context.Background(), 1, drv, init115DirsRequest{
		OnlySubCategories: true,
		MediaCID:          resTop.MediaCID,
		MediaPath:         resTop.MediaPath,
		CategoryRules:     customRules,
	})
	if err != nil {
		t.Fatalf("custom category init failed: %v", err)
	}
	// 8 rules share 7 unique folders (纪录片 shared by movie & tv)
	if resSubs.SubCreatedCount != 7 || resSubs.SubReusedCount != 0 || !resSubs.CategoryBound {
		t.Fatalf("expected 7 unique folders created & bound, got %+v", resSubs)
	}

	oc, err := st.GetOrganizeConfig()
	if err != nil {
		t.Fatalf("get organize config: %v", err)
	}
	pol, err := organizer.ParseCategoryPolicy(oc.CategoryYAML)
	if err != nil {
		t.Fatalf("parse custom YAML failed: %v\n%s", err, oc.CategoryYAML)
	}
	if m := pol.Match("movie", []string{"16"}, []string{"JP"}, "ja"); m == nil || m.Name != "二次元电影" || m.CID == "" {
		t.Fatalf("expected 二次元电影 match with CID, got %+v", m)
	}
	if m := pol.Match("movie", nil, []string{"HK"}, "cn"); m == nil || m.Name != "港产片" || m.CID == "" {
		t.Fatalf("expected 港产片 match with CID, got %+v", m)
	}
	mDoc := pol.Match("movie", []string{"99"}, []string{"GB"}, "en")
	tvDoc := pol.Match("tv", []string{"99"}, []string{"GB"}, "en")
	if mDoc == nil || tvDoc == nil || mDoc.CID == "" || mDoc.CID != tvDoc.CID {
		t.Fatalf("expected shared 纪录片 CID across movie & tv, got movie=%+v tv=%+v", mDoc, tvDoc)
	}
	if tv := pol.Match("tv", []string{"10764"}, []string{"CN"}, "zh"); tv == nil || tv.Name != "下饭综艺" || tv.CID == "" {
		t.Fatalf("expected 下饭综艺 match with CID, got %+v", tv)
	}

	// Step 3: Round-trip ParseCategorySpecs restores all 8 custom rules + CIDs (including extra 演唱会)
	parsedSpecs, err := organizer.ParseCategorySpecs(oc.CategoryYAML)
	if err != nil {
		t.Fatalf("ParseCategorySpecs failed: %v", err)
	}
	if len(parsedSpecs) != 8 {
		t.Fatalf("expected 8 round-tripped specs, got %d: %+v", len(parsedSpecs), parsedSpecs)
	}
	last := parsedSpecs[7]
	if last.Section != "extra" || last.Name != "演唱会" || last.CID == "" {
		t.Fatalf("expected extra 演唱会 restored with CID, got %+v", last)
	}
}
