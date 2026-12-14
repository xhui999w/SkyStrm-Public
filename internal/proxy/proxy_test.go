package proxy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

func (*stubDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) { panic("unexpected CreateShare") }

type stubDriver struct {
	calls  int
	lastUA string
}

func (d *stubDriver) ListFiles(context.Context, string) ([]p115.FileItem, error) { return nil, nil }
func (d *stubDriver) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (d *stubDriver) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "pc_share_ok", nil
}
func (d *stubDriver) GetDirPath(context.Context, string) (string, error) { return "/", nil }
func (d *stubDriver) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return nil, nil
}
func (d *stubDriver) GetDownloadURL(_ context.Context, pickcode, ua string) (*p115.DownloadInfo, error) {
	d.calls++
	d.lastUA = ua
	return &p115.DownloadInfo{URL: "https://cdn.115.test/video/" + pickcode}, nil
}
func (d *stubDriver) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (d *stubDriver) Mkdir(context.Context, string, string) (string, error) { return "", nil }
func (d *stubDriver) Move(context.Context, []string, string) error          { return nil }
func (d *stubDriver) Rename(context.Context, string, string) error          { return nil }
func (d *stubDriver) DeleteFiles(context.Context, []string) error           { return nil }
func (d *stubDriver) CleanRecycleBin(context.Context, string) error         { return nil }
func (d *stubDriver) UploadFile(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}
func (d *stubDriver) AddOfflineTask(context.Context, []string, string) error { return nil }
func (d *stubDriver) TestAuth(context.Context) (string, error)               { return "ok", nil }

type stubGetter struct {
	drv    *stubDriver
	subDrv *stubDriver
}

func (g *stubGetter) Get(int64) (p115.Driver, error)           { return g.drv, nil }
func (g *stubGetter) GetSubAccount(int64) (p115.Driver, error) { return g.subDrv, nil }

func TestDirectAndEmby302Redirect(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "proxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Fake upstream Emby server (in-process transport so tests run cleanly without TCP port binding)
	embyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Items/42/PlaybackInfo" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"MediaSources": []map[string]any{
					{"Path": "http://127.0.0.1:9527/d/115/1/pc42/movie.mkv", "Name": "movie.mkv"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream-ok"))
	})

	_ = st.SaveProxyConfig(&model.ProxyConfig{
		Enabled:        true,
		UpstreamURL:    "http://emby.test",
		UpstreamType:   "emby",
		APIKey:         "testkey",
		DefaultAcctID:  1,
		CacheTTLSec:    600,
		FallbackDirect: true,
		PassClientUA:   true,
	})

	drv := &stubDriver{}
	subDrv := &stubDriver{}
	svc := NewService(st, &stubGetter{drv: drv, subDrv: subDrv}, logger.NewHub(50))
	svc.httpCli = inProcessClient(embyHandler)

	// 1. Direct /d/115/ redirect
	req := httptest.NewRequest(http.MethodGet, "/d/115/1/pc99/demo.mkv", nil)
	req.Header.Set("User-Agent", "Infuse/8.0")
	rec := httptest.NewRecorder()
	svc.HandleDirect115(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://cdn.115.test/video/pc99" {
		t.Fatalf("unexpected Location: %s", loc)
	}

	// 2. Second request with same UA should hit cache (drv.calls stays 1)
	rec2 := httptest.NewRecorder()
	svc.HandleDirect115(rec2, req)
	if drv.calls != 1 {
		t.Fatalf("expected cache hit (calls=1), got %d", drv.calls)
	}

	// 3. Emby playback interception (unbound user -> main account)
	req3 := httptest.NewRequest(http.MethodGet, "/emby/Videos/42/stream.mkv?static=true", nil)
	req3.Header.Set("User-Agent", "Infuse/8.0")
	rec3 := httptest.NewRecorder()
	svc.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusFound {
		t.Fatalf("expected 302 from emby intercept, got %d", rec3.Code)
	}
	if loc := rec3.Header().Get("Location"); loc != "https://cdn.115.test/video/pc42" {
		t.Fatalf("unexpected emby 302 Location: %s", loc)
	}

	// 4. Emby user bound to 115 sub-account -> routes via subDrv
	sub := &model.SubAccount{Nickname: "朋友小号A", Type: "cookie", CookieType: "web", Enabled: true}
	_ = st.SaveSubAccount(sub)
	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "u_friend_1", Username: "friendA", SubAccountID: sub.ID})

	req4 := httptest.NewRequest(http.MethodGet, "/emby/Videos/42/stream.mkv?static=true&UserId=u_friend_1", nil)
	req4.Header.Set("User-Agent", "Infuse/8.0")
	rec4 := httptest.NewRecorder()
	svc.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusFound || subDrv.calls != 1 {
		t.Fatalf("expected sub-account 302 routing (code=%d subCalls=%d)", rec4.Code, subDrv.calls)
	}
}

func TestDirect115CleanRedirectAndReelQuery(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "proxy_clean.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	_ = st.SaveProxyConfig(&model.ProxyConfig{
		DefaultAcctID: 1,
		CacheTTLSec:   600,
		PassClientUA:  true,
	})
	drv := &stubDriver{}
	svc := NewService(st, &stubGetter{drv: drv, subDrv: &stubDriver{}}, logger.NewHub(50))

	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req := httptest.NewRequest(method, "/d/d0io9s0lvkipzx2iq.mkv?/The%20Boy%20and%20the%20Heron.mkv", nil)
		req.Header.Set("User-Agent", "SenPlayer/1.0.0")
		rec := httptest.NewRecorder()
		svc.HandleDirect115(rec, req)
		if rec.Code != http.StatusFound {
			t.Fatalf("%s: expected 302, got %d", method, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "https://cdn.115.test/video/d0io9s0lvkipzx2iq" {
			t.Fatalf("%s: unexpected Location %q", method, loc)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "" {
			t.Fatalf("%s: expected empty Content-Type on 302, got %q", method, ct)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("%s: expected empty 302 body, got %q", method, rec.Body.String())
		}
	}

	// Reel xiaoyaLink sends Go-encoded query with trailing '=' and X-Alist-OriUA
	reqReel := httptest.NewRequest(http.MethodGet, "/d/pcReel01.mkv?%2FThe+Boy+and+the+Heron.mkv=", nil)
	reqReel.Header.Set("User-Agent", "Go-http-client/1.1")
	reqReel.Header.Set("X-Alist-OriUA", "SenPlayer/1.0.0")
	recReel := httptest.NewRecorder()
	svc.HandleDirect115(recReel, reqReel)
	if recReel.Code != http.StatusFound {
		t.Fatalf("reel query: expected 302, got %d", recReel.Code)
	}
	if drv.lastUA != "SenPlayer/1.0.0" {
		t.Fatalf("expected X-Alist-OriUA fallback to SenPlayer/1.0.0, got %q", drv.lastUA)
	}
}
