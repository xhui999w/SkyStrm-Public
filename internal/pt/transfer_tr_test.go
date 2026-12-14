package pt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"skystrm/internal/model"
	"skystrm/internal/store"
)

func TestTransferJobToTR_SuccessAndNeverDeletesFiles(t *testing.T) {
	origStop, origPoll, origTimeout := trStopWait, trVerifyPollInterval, trVerifyTimeout
	trStopWait = 5 * time.Millisecond
	trVerifyPollInterval = 5 * time.Millisecond
	trVerifyTimeout = 2 * time.Second
	defer func() {
		trStopWait = origStop
		trVerifyPollInterval = origPoll
		trVerifyTimeout = origTimeout
	}()

	var mu sync.Mutex
	var qbEvents []string
	var trEvents []string
	var qbDeleteFilesParam string
	var trAddPaused bool
	var trAddDir string
	verifyPolls := 0

	fakeTorrent := []byte("d8:announce18:http://tracker/ann4:infod4:name8:demo.mkveee")
	hash := "0123456789abcdef0123456789abcdef01234567"

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]QBTorrentInfo{{
				Hash:        hash,
				Name:        "demo.mkv",
				Progress:    1.0,
				SavePath:    "/qbittorrent/tv",
				ContentPath: "/qbittorrent/tv/demo.mkv",
			}})
		case "/api/v2/torrents/export":
			qbEvents = append(qbEvents, "export")
			_, _ = w.Write(fakeTorrent)
		case "/api/v2/torrents/stop":
			qbEvents = append(qbEvents, "stop")
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/start":
			qbEvents = append(qbEvents, "start")
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			qbDeleteFilesParam = r.FormValue("deleteFiles")
			qbEvents = append(qbEvents, "delete:"+qbDeleteFilesParam)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()

	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("X-Transmission-Session-Id") != "sid-1" {
			w.Header().Set("X-Transmission-Session-Id", "sid-1")
			w.WriteHeader(http.StatusConflict)
			return
		}
		var req trRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		trEvents = append(trEvents, req.Method)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "torrent-add":
			trAddPaused, _ = req.Arguments["paused"].(bool)
			trAddDir, _ = req.Arguments["download-dir"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrent-added": map[string]any{"id": 10, "hashString": hash},
				},
			})
		case "torrent-verify":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		case "torrent-get":
			verifyPolls++
			status := 2 // checking on first poll
			pct := 0.5
			if verifyPolls >= 2 {
				status = 0 // stopped after verify complete
				pct = 1.0
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrents": []TRTorrentInfo{{
						ID:              10,
						HashString:      hash,
						Name:            "demo.mkv",
						Status:          status,
						PercentDone:     pct,
						RecheckProgress: pct,
					}},
				},
			})
		case "torrent-start":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		}
	}))
	defer trSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfg, _ := st.GetPTConfig()
	cfg.QBURL = qbSrv.URL
	cfg.QBSavePath = "/qbittorrent"
	cfg.TREnabled = true
	cfg.TRURL = trSrv.URL
	cfg.TRSavePath = "/downloads"
	cfg.TRLabels = "skystrm"
	cfg.AutoTransferToTR = true
	if err := st.SavePTConfig(cfg); err != nil {
		t.Fatalf("SavePTConfig: %v", err)
	}

	job := &model.PTDownloadJob{
		Title:       "demo.mkv",
		TorrentHash: hash,
		Status:      "seeding",
		Progress:    1.0,
		SavePath:    "/qbittorrent/tv",
	}
	if err := st.CreatePTDownloadJob(job); err != nil {
		t.Fatalf("CreatePTDownloadJob: %v", err)
	}

	svc := NewService(st, nil, nil)
	svc.runTransferJobToTR(context.Background(), job.ID)

	got, err := st.GetPTDownloadJob(job.ID)
	if err != nil {
		t.Fatalf("GetPTDownloadJob: %v", err)
	}
	if got.SeedingClient != "tr" || got.TRTransferStatus != "done" {
		t.Fatalf("expected seeding_client=tr & tr_transfer_status=done, got client=%q status=%q msg=%q",
			got.SeedingClient, got.TRTransferStatus, got.TRTransferMsg)
	}
	if !trAddPaused {
		t.Fatalf("expected TR torrent-add with paused=true")
	}
	if trAddDir != "/downloads/tv" {
		t.Fatalf("expected mapped TR dir /downloads/tv, got %q", trAddDir)
	}
	if qbDeleteFilesParam != "false" {
		t.Fatalf("CRITICAL: expected qB deleteFiles=false to preserve files, got %q", qbDeleteFilesParam)
	}
	if strings.Join(qbEvents, ",") != "export,stop,delete:false" {
		t.Fatalf("unexpected qB event order: %v", qbEvents)
	}
	if strings.Join(trEvents, ",") != "torrent-add,torrent-set-location,torrent-verify,torrent-get,torrent-get,torrent-start" {
		t.Fatalf("unexpected TR event order: %v", trEvents)
	}
}

func TestTransferJobToTR_VerifyFailureRollsBackSafely(t *testing.T) {
	origStop, origPoll, origTimeout := trStopWait, trVerifyPollInterval, trVerifyTimeout
	trStopWait = 5 * time.Millisecond
	trVerifyPollInterval = 5 * time.Millisecond
	trVerifyTimeout = 2 * time.Second
	defer func() {
		trStopWait = origStop
		trVerifyPollInterval = origPoll
		trVerifyTimeout = origTimeout
	}()

	var mu sync.Mutex
	var qbEvents []string
	var trRemoveDeleteData *bool

	fakeTorrent := []byte("d8:announce18:http://tracker/ann4:infod4:name8:demo.mkveee")
	hash := "fedcba9876543210fedcba9876543210fedcba98"

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]QBTorrentInfo{{
				Hash:     hash,
				Name:     "demo.mkv",
				Progress: 1.0,
				SavePath: "/downloads",
			}})
		case "/api/v2/torrents/export":
			qbEvents = append(qbEvents, "export")
			_, _ = w.Write(fakeTorrent)
		case "/api/v2/torrents/stop":
			qbEvents = append(qbEvents, "stop")
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/start":
			qbEvents = append(qbEvents, "start")
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/delete":
			qbEvents = append(qbEvents, "delete")
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer qbSrv.Close()

	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var req trRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "torrent-add":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrent-added": map[string]any{"id": 11, "hashString": hash},
				},
			})
		case "torrent-get":
			// Simulate TR not finding local files (0% verified)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrents": []TRTorrentInfo{{
						ID:          11,
						HashString:  hash,
						Status:      0,
						PercentDone: 0.0,
					}},
				},
			})
		case "torrent-remove":
			b, _ := req.Arguments["delete-local-data"].(bool)
			trRemoveDeleteData = &b
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success"})
		}
	}))
	defer trSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test_fail.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfg, _ := st.GetPTConfig()
	cfg.QBURL = qbSrv.URL
	cfg.QBSavePath = "/downloads"
	cfg.TREnabled = true
	cfg.TRURL = trSrv.URL
	cfg.TRSavePath = "/downloads"
	_ = st.SavePTConfig(cfg)

	job := &model.PTDownloadJob{
		Title:       "demo.mkv",
		TorrentHash: hash,
		Status:      "seeding",
		Progress:    1.0,
		SavePath:    "/downloads",
	}
	_ = st.CreatePTDownloadJob(job)

	svc := NewService(st, nil, nil)
	svc.runTransferJobToTR(context.Background(), job.ID)

	got, _ := st.GetPTDownloadJob(job.ID)
	if got.SeedingClient != "qb" || got.TRTransferStatus != "failed" {
		t.Fatalf("expected rollback to qb + status=failed, got client=%q status=%q msg=%q",
			got.SeedingClient, got.TRTransferStatus, got.TRTransferMsg)
	}
	if !strings.Contains(got.TRTransferMsg, "校验未通过") {
		t.Fatalf("expected helpful failure message, got %q", got.TRTransferMsg)
	}
	if trRemoveDeleteData == nil || *trRemoveDeleteData {
		t.Fatalf("CRITICAL: expected TR rollback remove with delete-local-data=false, got %v", trRemoveDeleteData)
	}
	if strings.Join(qbEvents, ",") != "export,stop,start" {
		t.Fatalf("expected qB rollback sequence export,stop,start (NO delete!), got %v", qbEvents)
	}
}
