package plugins

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/store"
)

func (*mockP115) CreateShare(context.Context, []string) (*p115.ShareResult, error) {
	panic("unexpected CreateShare")
}

type mockP115 struct {
	deleted []string
	cleaned bool
}

func (m *mockP115) ListFiles(_ context.Context, cid string) ([]p115.FileItem, error) {
	return []p115.FileItem{{FileID: "f1", Name: "old.mkv"}, {FileID: "f2", Name: "old2.mkv"}}, nil
}
func (m *mockP115) ListShareFiles(context.Context, string, string, string) ([]p115.FileItem, error) {
	return nil, nil
}
func (m *mockP115) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (m *mockP115) GetDirPath(context.Context, string) (string, error) { return "/", nil }
func (m *mockP115) GetDownloadURL(context.Context, string, string) (*p115.DownloadInfo, error) {
	return nil, nil
}
func (m *mockP115) DownloadBytes(context.Context, string, map[string]string) ([]byte, error) {
	return nil, nil
}
func (m *mockP115) ListLifeEvents(context.Context, int64) ([]p115.LifeEvent, int64, error) {
	return nil, 0, nil
}
func (m *mockP115) Mkdir(context.Context, string, string) (string, error) { return "", nil }
func (m *mockP115) Move(context.Context, []string, string) error          { return nil }
func (m *mockP115) Rename(context.Context, string, string) error          { return nil }
func (m *mockP115) UploadFile(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}
func (m *mockP115) AddOfflineTask(context.Context, []string, string) error { return nil }
func (m *mockP115) TestAuth(context.Context) (string, error)               { return "ok", nil }
func (m *mockP115) DeleteFiles(_ context.Context, ids []string) error {
	m.deleted = append(m.deleted, ids...)
	return nil
}
func (m *mockP115) CleanRecycleBin(_ context.Context, _ string) error {
	m.cleaned = true
	return nil
}

type mockGetter struct{ drv p115.Driver }

func (g *mockGetter) Get(int64) (p115.Driver, error) { return g.drv, nil }

func TestPluginsExecutionAndSafety(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	drv := &mockP115{}
	svc := NewService(st, &mockGetter{drv: drv}, logger.NewHub(50))

	// Seed every default exactly once, including subscription rules.
	list, err := st.ListPlugins()
	if err != nil {
		t.Fatal(err)
	}
	want := store.DefaultPlugins()
	if len(list) != len(want) {
		t.Fatalf("expected %d seeded plugins, got %d", len(want), len(list))
	}
	seen := make(map[string]bool)
	for _, item := range list {
		seen[item.Key] = true
	}
	for _, item := range want {
		if !seen[item.Key] {
			t.Errorf("missing seeded plugin %s", item.Key)
		}
	}
	if err := st.SavePublicWords("", ""); err != nil {
		t.Fatal(err)
	}
	if sum, err := svc.Run(context.Background(), "watcher_upload"); err != nil || sum == "" {
		t.Fatalf("watcher_upload run failed: sum=%q err=%v", sum, err)
	}
	if sum, err := svc.Run(context.Background(), "org_recognition"); err != nil || !strings.Contains(sum, "公共识别词已更新") {
		t.Fatalf("org_recognition run failed: sum=%q err=%v", sum, err)
	}
	if sum, err := svc.Run(context.Background(), "org_rename"); err != nil || !strings.Contains(sum, "重命名模板校验通过") {
		t.Fatalf("org_rename run failed: sum=%q err=%v", sum, err)
	}
	if sum, err := svc.Run(context.Background(), "org_category"); err != nil || !strings.Contains(sum, "策略校验通过") {
		t.Fatalf("org_category run failed: sum=%q err=%v", sum, err)
	}
	if sum, err := svc.Run(context.Background(), "org_wash"); err != nil || !strings.Contains(sum, "策略校验通过") {
		t.Fatalf("org_wash run failed: sum=%q err=%v", sum, err)
	}

	// 2. Test STRM string replace
	strmDir := filepath.Join(tmp, "strm")
	_ = os.MkdirAll(strmDir, 0o755)
	f1 := filepath.Join(strmDir, "a.strm")
	_ = os.WriteFile(f1, []byte("http://192.168.1.10:9527/d/abc.mkv\n"), 0o644)
	_ = st.SavePluginConfig("strm_replace", true, "", map[string]any{
		"strm_dir": strmDir,
		"old_str":  "http://192.168.1.10:9527",
		"new_str":  "http://192.168.1.100:9527",
	})
	sum, err := svc.Run(context.Background(), "strm_replace")
	if err != nil || !strings.Contains(sum, "成功替换 1 个") {
		t.Fatalf("strm_replace failed: sum=%q err=%v", sum, err)
	}
	got, _ := os.ReadFile(f1)
	if strings.TrimSpace(string(got)) != "http://192.168.1.100:9527/d/abc.mkv" {
		t.Fatalf("unexpected replaced content: %s", string(got))
	}

	// 3. Test Library Cover PNG generation
	outDir := filepath.Join(tmp, "covers")
	_ = st.SavePluginConfig("library_cover", true, "", map[string]any{
		"media_dir":    strmDir,
		"output_dir":   outDir,
		"library_name": "电影库",
	})
	if _, err := svc.Run(context.Background(), "library_cover"); err != nil {
		t.Fatalf("library_cover failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "电影库.png")); err != nil {
		t.Fatalf("expected cover png: %v", err)
	}

	// 4. Test 115 folder clean safety guard (refuse cid=0) and valid cid delete
	_ = st.SavePluginConfig("p115_clean_folder", true, "", map[string]any{"account_id": 1, "cids": "0"})
	if _, err := svc.Run(context.Background(), "p115_clean_folder"); err == nil {
		t.Fatalf("expected safety error when cid=0")
	}
	_ = st.SavePluginConfig("p115_clean_folder", true, "", map[string]any{"account_id": 1, "cids": "998877"})
	if _, err := svc.Run(context.Background(), "p115_clean_folder"); err != nil || len(drv.deleted) != 2 {
		t.Fatalf("expected 2 files deleted, got %v err=%v", drv.deleted, err)
	}

	// 5. Test 115 recycle bin clean
	if _, err := svc.Run(context.Background(), "p115_clean_recycle"); err != nil || !drv.cleaned {
		t.Fatalf("expected recycle bin cleaned, err=%v", err)
	}
}
