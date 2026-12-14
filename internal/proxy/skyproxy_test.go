package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

// roundTripFunc lets tests talk to an in-process http.Handler without opening any OS TCP socket.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func inProcessClient(h http.Handler) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec.Result(), nil
		}),
	}
}

func (*mockRapidDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) { panic("unexpected CreateShare") }

type mockRapidDriver struct {
	mu           sync.Mutex
	label        string
	fail429      bool
	filesByPC    map[string]p115.FileItem
	downCalls    int
	rapidCalls   int
	rangeCalls   int
	deletedIDs   []string
	cleanedTrash bool
}

func (d *mockRapidDriver) ListFiles(context.Context, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (d *mockRapidDriver) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (d *mockRapidDriver) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (d *mockRapidDriver) GetDirPath(context.Context, string) (string, error) { return "/", nil }
func (d *mockRapidDriver) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return nil, nil
}
func (d *mockRapidDriver) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (d *mockRapidDriver) Mkdir(context.Context, string, string) (string, error) {
	return "cid_cache", nil
}
func (d *mockRapidDriver) Move(context.Context, []string, string) error { return nil }
func (d *mockRapidDriver) Rename(context.Context, string, string) error { return nil }
func (d *mockRapidDriver) DeleteFiles(_ context.Context, ids []string) error {
	d.mu.Lock()
	d.deletedIDs = append(d.deletedIDs, ids...)
	d.mu.Unlock()
	return nil
}
func (d *mockRapidDriver) CleanRecycleBin(context.Context, string) error {
	d.mu.Lock()
	d.cleanedTrash = true
	d.mu.Unlock()
	return nil
}
func (d *mockRapidDriver) UploadFile(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}
func (d *mockRapidDriver) AddOfflineTask(context.Context, []string, string) error { return nil }
func (d *mockRapidDriver) TestAuth(context.Context) (string, error)               { return "ok", nil }

func (d *mockRapidDriver) GetDownloadURL(_ context.Context, pickcode, ua string) (*p115.DownloadInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail429 {
		return nil, errors.New("115 rate limited (status 429)")
	}
	d.downCalls++
	return &p115.DownloadInfo{URL: fmt.Sprintf("https://cdn.115.test/%s/%s", d.label, pickcode)}, nil
}

func (d *mockRapidDriver) GetFileInfoByPickCode(_ context.Context, pickcode string) (*p115.FileItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if f, ok := d.filesByPC[pickcode]; ok {
		return &f, nil
	}
	return nil, errors.New("not found")
}

func (d *mockRapidDriver) EnsureDir(context.Context, string, string) (string, error) {
	return "cid_cache_" + d.label, nil
}

func (d *mockRapidDriver) FetchRangeSHA1(_ context.Context, pickcode, signRange string) (string, error) {
	d.mu.Lock()
	d.rangeCalls++
	d.mu.Unlock()
	return "RANGE_SHA1_" + d.label + "_" + pickcode, nil
}

func (d *mockRapidDriver) RapidUpload(ctx context.Context, targetCID, fileName string, fileSize int64, sha1Hex, _ string, rangeFn p115.RangeSHA1Func) (*p115.RapidUploadResult, error) {
	d.mu.Lock()
	if d.fail429 {
		d.mu.Unlock()
		return nil, errors.New("115 rate limited (status 429)")
	}
	d.rapidCalls++
	d.mu.Unlock()

	if rangeFn != nil {
		if _, err := rangeFn(ctx, "0-131071"); err != nil {
			return nil, err
		}
	}
	newPC := "pc_" + d.label + "_" + sha1Hex[:6]
	return &p115.RapidUploadResult{
		FileID:   "fid_" + d.label + "_" + sha1Hex[:6],
		PickCode: newPC,
		FileName: fileName,
		FileSize: fileSize,
		SHA1:     sha1Hex,
	}, nil
}

type multiMockGetter struct {
	main map[int64]*mockRapidDriver
	subs map[int64]*mockRapidDriver
}

func (g *multiMockGetter) Get(id int64) (p115.Driver, error) {
	if d, ok := g.main[id]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("missing main driver %d", id)
}

func (g *multiMockGetter) GetSubAccount(id int64) (p115.Driver, error) {
	if d, ok := g.subs[id]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("missing sub driver %d", id)
}

func TestSkyProxyHybridPoolAnd4TierAcceleration(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "skyproxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSecretKey("unit-test-secret")

	// Mock upstream Go Emby serving a SkyStrm-style .strm URL
	embyMux := http.NewServeMux()
	embyMux.HandleFunc("/emby/Items/100/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"MediaSources": []map[string]any{
				{
					"Id":   "ms100",
					"Path": "http://192.168.1.100:9527/d/evfz6hlhk205szwsq.mkv?/Movie.2019.2160p.mkv",
					"Name": "Movie.2019.2160p.mkv",
				},
			},
		})
	})
	embyMux.HandleFunc("/Items/100/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"MediaSources": []map[string]any{
				{
					"Id":   "ms100",
					"Path": "http://192.168.1.100:9527/d/evfz6hlhk205szwsq.mkv?/Movie.2019.2160p.mkv",
					"Name": "Movie.2019.2160p.mkv",
				},
			},
		})
	})

	_ = st.SaveProxyConfig(&model.ProxyConfig{
		Enabled:             true,
		UpstreamURL:         "http://emby.local",
		UpstreamType:        "emby",
		APIKey:              "adminkey",
		DefaultAcctID:       1,
		CacheTTLSec:         600,
		FallbackDirect:      false,
		PassClientUA:        true,
		SkyProxyEnabled:     true,
		ForbidMainDirect:    true, // Main source account MUST NOT serve 302 directly
		EnableP2PRapid:      true,
		EnableWorkerPool:    true,
		StickySessionSec:    3600,
		CooldownSec:         180,
		EnableAntiPreload:   true,
		EnableSelfPortal:    true,
		CacheDirName:        "SkyStrm_Cache",
		LRUCleanIntervalMin: 30,
		AutoCleanRecycle:    true,
		RewritePlaybackInfo: true,
	})

	// Create 2 Public Workers + 1 Viewer-Bound Personal Account
	w1 := &model.SubAccount{Nickname: "公共小号1", PoolRole: "worker", ShareP2P: true, Enabled: true, MaxConcurrency: 3, MaxCacheGB: 1, MaxCacheFiles: 1}
	w2 := &model.SubAccount{Nickname: "公共小号2", PoolRole: "worker", ShareP2P: true, Enabled: true, MaxConcurrency: 3, MaxCacheGB: 1, MaxCacheFiles: 1}
	uSub := &model.SubAccount{Nickname: "观众小王115", PoolRole: "user", OwnerEmbyUserID: "emby_wang", ShareP2P: true, Enabled: true, MaxConcurrency: 3, MaxCacheGB: 50, MaxCacheFiles: 50}
	_ = st.SaveSubAccount(w1)
	_ = st.SaveSubAccount(w2)
	_ = st.SaveSubAccount(uSub)

	// Emby user A (unbound -> uses Public Worker Pool), Emby user B (bound -> uses personal 115)
	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "emby_guest", Username: "guest", AllowPoolFallback: true})
	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "emby_wang", Username: "wang", SubAccountID: uSub.ID, AllowPoolFallback: true})

	mainDrv := &mockRapidDriver{
		label: "main1",
		filesByPC: map[string]p115.FileItem{
			"evfz6hlhk205szwsq": {
				FileID:   "fid_main_100",
				PickCode: "evfz6hlhk205szwsq",
				Name:     "Movie.2019.2160p.mkv",
				Size:     2 * 1024 * 1024 * 1024, // 2GB
				SHA1:     "ABCDEF1234567890ABCDEF1234567890ABCDEF12",
			},
		},
	}
	w1Drv := &mockRapidDriver{label: "worker1"}
	w2Drv := &mockRapidDriver{label: "worker2"}
	uDrv := &mockRapidDriver{label: "user_wang"}

	getter := &multiMockGetter{
		main: map[int64]*mockRapidDriver{1: mainDrv},
		subs: map[int64]*mockRapidDriver{w1.ID: w1Drv, w2.ID: w2Drv, uSub.ID: uDrv},
	}

	svc := NewService(st, getter, logger.NewHub(100))
	svc.httpCli = inProcessClient(embyMux)

	// 1. PlaybackInfo Interception rewrites LAN SkyStrm URL to gateway stream URL with UserId
	pbReq := httptest.NewRequest(http.MethodPost, "/emby/Items/100/PlaybackInfo?UserId=emby_guest&api_key=tok123", nil)
	pbReq.Host = "nas.example.com:8095"
	pbRec := httptest.NewRecorder()
	svc.ServeHTTP(pbRec, pbReq)
	if pbRec.Code != http.StatusOK {
		t.Fatalf("PlaybackInfo expected 200, got %d", pbRec.Code)
	}
	if !strings.Contains(pbRec.Body.String(), "nas.example.com:8095/emby/Videos/100/stream.mkv") {
		t.Fatalf("expected rewritten gateway URL in PlaybackInfo, got: %s", pbRec.Body.String())
	}

	// 2. Anti-preload: Infuse-Library background probe is blocked cleanly
	infReq := httptest.NewRequest(http.MethodGet, "/emby/Videos/100/stream.mkv?UserId=emby_guest", nil)
	infReq.Header.Set("User-Agent", "Infuse-Library/8.0")
	infRec := httptest.NewRecorder()
	svc.ServeHTTP(infRec, infReq)
	if infRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected Infuse-Library probe blocked with 429, got %d", infRec.Code)
	}

	// 3. Unbound viewer plays -> Worker 1 gets L3 Source Rapid Upload (mainDrv NEVER serves 302 directly!)
	play1 := httptest.NewRequest(http.MethodGet, "/emby/Videos/100/stream.mkv?UserId=emby_guest", nil)
	play1.Header.Set("User-Agent", "Infuse-Direct/8.0")
	rec1 := httptest.NewRecorder()
	svc.ServeHTTP(rec1, play1)
	if rec1.Code != http.StatusFound {
		t.Fatalf("expected 302 for unbound viewer via worker pool, got %d (%s)", rec1.Code, rec1.Body.String())
	}
	if !strings.Contains(rec1.Header().Get("Location"), "https://cdn.115.test/worker1/pc_worker1_") {
		t.Fatalf("expected worker1 rapid-uploaded URL, got %s", rec1.Header().Get("Location"))
	}
	if mainDrv.downCalls != 0 {
		t.Fatalf("main account should NEVER serve 302 directly when ForbidMainDirect=true, got downCalls=%d", mainDrv.downCalls)
	}
	if mainDrv.rangeCalls != 1 {
		t.Fatalf("expected L3 source range check called once, got %d", mainDrv.rangeCalls)
	}

	// 4. Viewer with personal 115 plays SAME movie -> L2 P2P Mutual-Aid Rapid Upload using Worker 1 (mainDrv untouched!)
	play2 := httptest.NewRequest(http.MethodGet, "/emby/Videos/100/stream.mkv?UserId=emby_wang", nil)
	play2.Header.Set("User-Agent", "Infuse-Direct/8.0")
	rec2 := httptest.NewRecorder()
	svc.ServeHTTP(rec2, play2)
	if rec2.Code != http.StatusFound {
		t.Fatalf("expected 302 for bound viewer, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Header().Get("Location"), "https://cdn.115.test/user_wang/pc_user_wang_") {
		t.Fatalf("expected user_wang personal 115 URL, got %s", rec2.Header().Get("Location"))
	}
	if w1Drv.rangeCalls != 1 {
		t.Fatalf("expected L2 P2P range check served by worker1, got w1.rangeCalls=%d", w1Drv.rangeCalls)
	}
	if mainDrv.rangeCalls != 1 {
		t.Fatalf("expected main source NOT called again during L2 P2P hit, got main.rangeCalls=%d", mainDrv.rangeCalls)
	}

	// 5. Viewer plays again with a different UA -> L1 Self-Hit (0 rapid uploads!)
	play3 := httptest.NewRequest(http.MethodGet, "/emby/Videos/100/stream.mkv?UserId=emby_wang", nil)
	play3.Header.Set("User-Agent", "VidHub/2.0")
	rec3 := httptest.NewRecorder()
	svc.ServeHTTP(rec3, play3)
	if rec3.Code != http.StatusFound || uDrv.rapidCalls != 1 {
		t.Fatalf("expected L1 self-hit without second rapid upload (code=%d rapidCalls=%d)", rec3.Code, uDrv.rapidCalls)
	}

	// 6. L4 Circuit Breaker: Worker 1 hits 429 -> auto-cools down and fails over to Worker 2!
	w1Drv.fail429 = true
	play4 := httptest.NewRequest(http.MethodGet, "/emby/Videos/100/stream.mkv?UserId=emby_guest", nil)
	play4.Header.Set("User-Agent", "EmbyAndroid/3.4")
	rec4 := httptest.NewRecorder()
	svc.ServeHTTP(rec4, play4)
	if rec4.Code != http.StatusFound {
		t.Fatalf("expected automatic failover to worker2, got %d (%s)", rec4.Code, rec4.Body.String())
	}
	if !strings.Contains(rec4.Header().Get("Location"), "https://cdn.115.test/worker2/pc_worker2_") {
		t.Fatalf("expected failover location on worker2, got %s", rec4.Header().Get("Location"))
	}
	w1Reload, _ := st.GetSubAccount(w1.ID)
	if w1Reload.HealthStatus != "cooldown" {
		t.Fatalf("expected worker1 marked cooldown, got %s", w1Reload.HealthStatus)
	}

	// 7. LRU Cache Cleaner evicts 2GB file on worker1 (MaxCacheGB=1) & cleans recycle bin
	deleted, freed, err := svc.CleanSubAccountCache(context.Background(), w1.ID, false)
	if err != nil || deleted != 1 || freed != 2*1024*1024*1024 || !w1Drv.cleanedTrash {
		t.Fatalf("unexpected LRU clean result: deleted=%d freed=%d trash=%v err=%v", deleted, freed, w1Drv.cleanedTrash, err)
	}

	// 8. Verify Path Mapping Auto-Deduction
	src, dst, rule := DeducePathMapping("/mnt/media/电影/钢铁侠.2008.mkv", "/115/电影/钢铁侠.2008.mkv")
	if src != "/mnt/media" || dst != "/115" || rule != "/mnt/media#/115" {
		t.Fatalf("unexpected deduced mapping: src=%q dst=%q rule=%q", src, dst, rule)
	}
}

func TestForbidMainDirectWhitelistAllowsAdminAndFriendsOnly(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "whitelist.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	_ = st.SaveProxyConfig(&model.ProxyConfig{
		Enabled:          true,
		UpstreamURL:      "http://127.0.0.1:8096",
		UpstreamType:     "emby",
		DefaultAcctID:    1,
		CacheTTLSec:      600,
		SkyProxyEnabled:  true,
		ForbidMainDirect: true,
		EnableWorkerPool: true,
	})

	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "u_normal", Username: "normal", AllowPoolFallback: true, AllowMainDirect: false, IsAdmin: false})
	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "u_friend", Username: "friend", AllowPoolFallback: false, AllowMainDirect: true, IsAdmin: false})
	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "u_admin", Username: "admin", AllowPoolFallback: false, AllowMainDirect: false, IsAdmin: true})

	mainDrv := &mockRapidDriver{
		label: "main1",
		filesByPC: map[string]p115.FileItem{
			"pc_test_1": {FileID: "fid1", PickCode: "pc_test_1", Name: "Test.mkv", Size: 1024, SHA1: "1234567890123456789012345678901234567890"},
		},
	}
	reg := &multiMockGetter{main: map[int64]*mockRapidDriver{1: mainDrv}, subs: map[int64]*mockRapidDriver{}}
	svc := NewService(st, reg, logger.NewHub(50))
	pcfg, _ := st.GetProxyConfig()

	// 1. Normal user with no personal 115 & no worker pool must be blocked
	if _, err := svc.ResolvePlayback(context.Background(), pcfg, PlaybackRequest{
		EmbyUserID: "u_normal", EmbyUsername: "normal", SourceAcctID: 1, SourcePickCode: "pc_test_1", ClientUA: "Infuse",
	}); err == nil {
		t.Fatal("expected normal user to be blocked when ForbidMainDirect=true and no worker/personal 115")
	}

	// 2. Whitelisted friend must succeed directly via main 115
	resFriend, err := svc.ResolvePlayback(context.Background(), pcfg, PlaybackRequest{
		EmbyUserID: "u_friend", EmbyUsername: "friend", SourceAcctID: 1, SourcePickCode: "pc_test_1", ClientUA: "Infuse-Friend",
	})
	if err != nil || resFriend == nil || resFriend.DirectURL == "" {
		t.Fatalf("expected whitelisted friend to play via main 115, got res=%+v err=%v", resFriend, err)
	}

	// 3. Admin must also succeed directly via main 115
	resAdmin, err := svc.ResolvePlayback(context.Background(), pcfg, PlaybackRequest{
		EmbyUserID: "u_admin", EmbyUsername: "admin", SourceAcctID: 1, SourcePickCode: "pc_test_1", ClientUA: "Infuse-Admin",
	})
	if err != nil || resAdmin == nil || resAdmin.DirectURL == "" {
		t.Fatalf("expected admin to play via main 115, got res=%+v err=%v", resAdmin, err)
	}
}
