package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"skystrm/internal/watcher"
)

func TestBrowseLocalFSScopedAndUnscoped(t *testing.T) {
	tmp := t.TempDir()
	mediaRoot := filepath.Join(tmp, "strm")
	subA := filepath.Join(mediaRoot, "电影")
	subB := filepath.Join(mediaRoot, "剧集", "国漫")
	if err := os.MkdirAll(subA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subB, 0o755); err != nil {
		t.Fatal(err)
	}

	s := &Server{}

	// 1. Scoped browse inside mediaRoot
	req := httptest.NewRequest(http.MethodGet, "/api/fs/browse?root="+url.QueryEscape(mediaRoot), nil)
	rec := httptest.NewRecorder()
	s.handleBrowseLocalFS(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Path   string          `json:"path"`
		AtRoot bool            `json:"at_root"`
		Exists bool            `json:"exists"`
		Dirs   []localDirEntry `json:"dirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.AtRoot || !res.Exists || len(res.Dirs) != 2 {
		t.Fatalf("unexpected scoped root browse: %+v", res)
	}

	// 2. Scoped attempt to escape above root gets clamped back to root
	reqEsc := httptest.NewRequest(http.MethodGet, "/api/fs/browse?root="+url.QueryEscape(mediaRoot)+"&path="+url.QueryEscape(tmp), nil)
	recEsc := httptest.NewRecorder()
	s.handleBrowseLocalFS(recEsc, reqEsc)
	var resEsc struct {
		Path   string `json:"path"`
		AtRoot bool   `json:"at_root"`
	}
	_ = json.Unmarshal(recEsc.Body.Bytes(), &resEsc)
	if !resEsc.AtRoot || !samePath(resEsc.Path, mediaRoot) {
		t.Fatalf("expected clamp to root %s, got %+v", mediaRoot, resEsc)
	}

	// 3. Verify ValidateWatchPath accepts absolute child against relative root
	cwd, _ := os.Getwd()
	if relRoot, err := filepath.Rel(cwd, mediaRoot); err == nil {
		if err := watcher.ValidateWatchPath(subB, relRoot); err != nil {
			t.Fatalf("ValidateWatchPath failed for abs child vs rel root: %v", err)
		}
	}

	// 4. Mounted media root auto-detection & local mkdir
	t.Setenv("SKYSTRM_MEDIA_ROOT", mediaRoot)
	reqMedia := httptest.NewRequest(http.MethodGet, "/api/fs/browse?path="+url.QueryEscape("./strm"), nil)
	recMedia := httptest.NewRecorder()
	s.handleBrowseLocalFS(recMedia, reqMedia)
	if recMedia.Code != http.StatusOK {
		t.Fatalf("expected 200 on media root browse, got %d", recMedia.Code)
	}
	var resMedia struct {
		Path      string          `json:"path"`
		MediaRoot string          `json:"media_root"`
		Dirs      []localDirEntry `json:"dirs"`
	}
	if err := json.Unmarshal(recMedia.Body.Bytes(), &resMedia); err != nil {
		t.Fatal(err)
	}
	if !samePath(resMedia.Path, mediaRoot) || !samePath(resMedia.MediaRoot, mediaRoot) || len(resMedia.Dirs) != 2 {
		t.Fatalf("expected default browse inside media root %s, got %+v", mediaRoot, resMedia)
	}

	reqMk := httptest.NewRequest(http.MethodPost, "/api/fs/mkdir", strings.NewReader(`{"parent":`+strconv.Quote(mediaRoot)+`,"name":"影视库（测试）"}`))
	recMk := httptest.NewRecorder()
	s.handleMkdirLocalFS(recMk, reqMk)
	if recMk.Code != http.StatusOK {
		t.Fatalf("expected 200 on mkdir, got %d: %s", recMk.Code, recMk.Body.String())
	}
	if st, err := os.Stat(filepath.Join(mediaRoot, "影视库（测试）")); err != nil || !st.IsDir() {
		t.Fatalf("expected created dir on disk, err=%v", err)
	}
}
