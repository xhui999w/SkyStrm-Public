package watcher

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

type uploadCall struct {
	parentCID string
	fileName  string
	size      int64
}

func (*mockUploadDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) { panic("unexpected CreateShare") }

type mockUploadDriver struct {
	mu    sync.Mutex
	calls []uploadCall
}

func (m *mockUploadDriver) ListFiles(context.Context, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (m *mockUploadDriver) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (m *mockUploadDriver) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (m *mockUploadDriver) GetDirPath(context.Context, string) (string, error) { return "/", nil }
func (m *mockUploadDriver) GetDownloadURL(context.Context, string, string) (*p115.DownloadInfo, error) {
	return nil, nil
}
func (m *mockUploadDriver) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return nil, nil
}
func (m *mockUploadDriver) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (m *mockUploadDriver) Mkdir(context.Context, string, string) (string, error)  { return "", nil }
func (m *mockUploadDriver) Move(context.Context, []string, string) error           { return nil }
func (m *mockUploadDriver) Rename(context.Context, string, string) error           { return nil }
func (m *mockUploadDriver) DeleteFiles(context.Context, []string) error            { return nil }
func (m *mockUploadDriver) CleanRecycleBin(context.Context, string) error          { return nil }
func (m *mockUploadDriver) AddOfflineTask(context.Context, []string, string) error { return nil }
func (m *mockUploadDriver) TestAuth(context.Context) (string, error)               { return "ok", nil }
func (m *mockUploadDriver) UploadFile(_ context.Context, parentCID, fileName string, r io.Reader, size int64, _ string) error {
	_, _ = io.ReadAll(r)
	m.mu.Lock()
	m.calls = append(m.calls, uploadCall{parentCID: parentCID, fileName: fileName, size: size})
	m.mu.Unlock()
	return nil
}

type mockGetter struct{ drv p115.Driver }

func (g *mockGetter) Get(int64) (p115.Driver, error) { return g.drv, nil }

func TestIsStandardEmbyImage(t *testing.T) {
	valid := []string{
		"poster.jpg",
		"folder.PNG",
		"fanart.webp",
		"backdrop2.jpg",
		"clearlogo.png",
		"season01-poster.jpg",
		"season-all-fanart.jpg",
		"Inception (2010)-poster.jpg",
		"S01E01-thumb.jpg",
		"Movie-clearart.png",
	}
	for _, f := range valid {
		if !IsStandardEmbyImage(f) {
			t.Errorf("expected %q to be standard Emby image", f)
		}
	}

	invalid := []string{
		"random.jpg",
		"avatar.png",
		"movie.mkv",
		"poster.nfo",
		"poster.srt",
		"temp.jpg.part",
	}
	for _, f := range invalid {
		if IsStandardEmbyImage(f) {
			t.Errorf("expected %q NOT to be standard Emby image", f)
		}
	}
}

func TestValidateWatchPath(t *testing.T) {
	root := filepath.Join("C:", "media")
	if err := ValidateWatchPath("", root); err != nil {
		t.Fatalf("empty watch path should be valid: %v", err)
	}
	if err := ValidateWatchPath(root, root); err != nil {
		t.Fatalf("exact match should be valid: %v", err)
	}
	if err := ValidateWatchPath(filepath.Join(root, "影视库", "儿子"), root); err != nil {
		t.Fatalf("subdir should be valid: %v", err)
	}
	if err := ValidateWatchPath(filepath.Join("C:", "other"), root); err == nil {
		t.Fatalf("outside dir should fail validation")
	}
}

func TestWatcherUploadsStandardEmbyImageOnly(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	mediaRoot := filepath.Join(tmp, "media")
	subDir := filepath.Join(mediaRoot, "影视库", "儿子")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	fullCfg := store.DefaultFullSyncConfig()
	fullCfg.AccountID = 1
	fullCfg.RemoteCID = "100"
	fullCfg.LocalDir = mediaRoot
	_ = st.SaveFullSyncConfig(fullCfg)

	// Index the subfolder as CID 999
	_ = st.UpsertFileIndex(&model.FileIndex{
		TaskID:     syncengine.FullSyncTaskID,
		AccountID:  1,
		FileID:     "999",
		ParentID:   "100",
		Name:       "儿子",
		RelPath:    "影视库/儿子",
		IsDir:      true,
		SourceType: "full",
	})

	_ = st.SaveWatcherConfig(&model.WatcherConfig{
		Enabled:     true,
		WatchDir:    subDir,
		AccountID:   1,
		DebounceSec: 1,
	})

	drv := &mockUploadDriver{}
	svc := NewService(st, &mockGetter{drv: drv}, logger.NewHub(50))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := svc.Start(ctx); err != nil {
		t.Fatalf("watcher start failed: %v", err)
	}
	defer svc.Stop()

	// Write a non-standard image (should be ignored) and a standard Emby poster (should be uploaded)
	_ = os.WriteFile(filepath.Join(subDir, "random.jpg"), []byte("ignore-me"), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "poster.jpg"), []byte("emby-poster-bytes"), 0o644)

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		drv.mu.Lock()
		n := len(drv.calls)
		drv.mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	drv.mu.Lock()
	defer drv.mu.Unlock()
	if len(drv.calls) != 1 {
		t.Fatalf("expected exactly 1 upload call, got %d: %+v", len(drv.calls), drv.calls)
	}
	if drv.calls[0].parentCID != "999" || drv.calls[0].fileName != "poster.jpg" {
		t.Fatalf("unexpected upload call: %+v", drv.calls[0])
	}
}
