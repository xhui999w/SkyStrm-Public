package api

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"skystrm/internal/driver/p115"
	"skystrm/internal/store"
)

func TestParseTorrentToMagnetAndHandler(t *testing.T) {
	infoDict := "d6:lengthi1048576e4:name16:The.Odyssey.202612:piece lengthi262144e6:pieces20:01234567890123456789e"
	torrentBytes := []byte("d8:announce27:http://tracker.test/ann4:info" + infoDict + "e")
	// Fix announce length: len("http://tracker.test/ann") = 23
	torrentBytes = []byte("d8:announce23:http://tracker.test/ann4:info" + infoDict + "e")

	expectedSum := sha1.Sum([]byte(infoDict))
	expectedHash := hex.EncodeToString(expectedSum[:])

	parsed, err := parseTorrentToMagnet(torrentBytes)
	if err != nil {
		t.Fatalf("parseTorrentToMagnet failed: %v", err)
	}
	if parsed.InfoHash != expectedHash {
		t.Fatalf("info_hash=%q want %q", parsed.InfoHash, expectedHash)
	}
	if parsed.Name != "The.Odyssey.2026" {
		t.Fatalf("name=%q want The.Odyssey.2026", parsed.Name)
	}
	if !strings.HasPrefix(parsed.Magnet, "magnet:?xt=urn:btih:"+expectedHash) || !strings.Contains(parsed.Magnet, "tracker.test") {
		t.Fatalf("unexpected magnet: %s", parsed.Magnet)
	}

	// Test HTTP multipart handler
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "movie.torrent")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(torrentBytes)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/sy/transfer/torrent", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	(&Server{}).handleSYParseTorrent(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleSYParseTorrent status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp parsedTorrent
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.InfoHash != expectedHash {
		t.Fatalf("unexpected handler response: %s (%v)", rec.Body.String(), err)
	}
}

type fakeOfflineDriver struct {
	syFakeTransfers
	offlineCalls []struct {
		urls []string
		cid  string
	}
}

func (f *fakeOfflineDriver) AddOfflineTask(ctx context.Context, urls []string, saveCID string) error {
	f.offlineCalls = append(f.offlineCalls, struct {
		urls []string
		cid  string
	}{urls: append([]string(nil), urls...), cid: saveCID})
	return nil
}

func TestSYSubscriptionOfflineMagnetAndDedup(t *testing.T) {
	// 1. Validate subscription allows magnet:? and ed2k:// for 115
	mag := "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Odyssey"
	d1 := &store.SYSubscriptionDetails{Provider: "115", SourceURL: mag, AutoSave: true}
	if err := validateSYSubscriptionDetails(d1); err != nil {
		t.Fatalf("expected magnet valid for 115, got %v", err)
	}
	d2 := &store.SYSubscriptionDetails{Provider: "quark", SourceURL: mag}
	if err := validateSYSubscriptionDetails(d2); err == nil {
		t.Fatalf("expected magnet rejected for non-115 provider")
	}

	// 2. Verify offline auto-transfer uses OfflineTargetCID and deduplicates repeat submissions
	st, err := store.Open(filepath.Join(t.TempDir(), "offline.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveSYSettings(context.Background(), store.SYSettings{
		OfflineTargetCID:  "888888",
		OfflineTargetPath: "/离线下载",
	}); err != nil {
		t.Fatal(err)
	}

	drv := &fakeOfflineDriver{}
	srv := &Server{store: st}
	sub := store.SYManagedSubscription{
		SYSubscription: store.SYSubscription{ID: 7, Title: "奥德赛", Kind: "movie"},
		Details:        store.SYSubscriptionDetails{Provider: "115", AutoSave: true},
	}
	res := syResource{URL: mag, Note: "奥德赛 2026 4K REMUX"}

	// First submission succeeds
	if err := srv.submitSYOfflineAutoTransfer(context.Background(), p115.Driver(drv), sub, 1, "888888", res); err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	if len(drv.offlineCalls) != 1 || drv.offlineCalls[0].cid != "888888" {
		t.Fatalf("unexpected offline calls: %+v", drv.offlineCalls)
	}

	// Second submission with same magnet info_hash must be deduplicated
	if err := srv.submitSYOfflineAutoTransfer(context.Background(), p115.Driver(drv), sub, 1, "888888", res); err != errSYTransferClaimed {
		t.Fatalf("expected errSYTransferClaimed on duplicate magnet, got %v", err)
	}
	if len(drv.offlineCalls) != 1 {
		t.Fatalf("duplicate magnet was submitted twice!")
	}
}
