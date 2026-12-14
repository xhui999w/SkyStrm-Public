package pt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"skystrm/internal/model"
	"skystrm/internal/store"
)

func TestPollAndProcessJobs_RemovesManuallyDeletedQBDownloads(t *testing.T) {
	keptHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	deletedHash := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			// Only keptHash exists in qB; deletedHash was manually deleted in qB even though it shares the same title!
			_ = json.NewEncoder(w).Encode([]QBTorrentInfo{{
				Hash:     keptHash,
				Name:     "Same Title S02 1080p",
				Progress: 0.35,
			}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "pt_poll_test.db"))
	if err != nil {
		t.Fatalf("open temp store: %v", err)
	}
	defer st.Close()

	if err := st.SavePTConfig(&model.PTConfig{QBURL: qbSrv.URL}); err != nil {
		t.Fatalf("save pt config: %v", err)
	}

	keptJob := &model.PTDownloadJob{
		SiteName:      "M-Team",
		Title:         "Same Title S02 1080p",
		TorrentHash:   keptHash,
		Status:        "downloading",
		Progress:      0.20,
		SeedingClient: "qb",
	}
	if err := st.CreatePTDownloadJob(keptJob); err != nil {
		t.Fatalf("create kept job: %v", err)
	}

	deletedJob := &model.PTDownloadJob{
		SiteName:      "OurBits",
		Title:         "Same Title S02 1080p",
		TorrentHash:   deletedHash,
		Status:        "downloading",
		Progress:      0.13,
		SeedingClient: "qb",
	}
	if err := st.CreatePTDownloadJob(deletedJob); err != nil {
		t.Fatalf("create deleted job: %v", err)
	}

	freshJob := &model.PTDownloadJob{
		SiteName:      "HDHome",
		Title:         "Just Pushed Torrent",
		TorrentHash:   "cccccccccccccccccccccccccccccccccccccccc",
		Status:        "queued",
		Progress:      0,
		SeedingClient: "qb",
	}
	if err := st.CreatePTDownloadJob(freshJob); err != nil {
		t.Fatalf("create fresh job: %v", err)
	}

	svc := NewService(st, nil, nil)
	if err := svc.PollAndProcessJobs(context.Background()); err != nil {
		t.Fatalf("PollAndProcessJobs: %v", err)
	}

	jobs, err := st.ListPTDownloadJobs("", 20)
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	byID := map[int64]model.PTDownloadJob{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	if _, exists := byID[deletedJob.ID]; exists {
		t.Fatalf("expected manually deleted downloading job #%d to be removed, but it still exists", deletedJob.ID)
	}
	gotKept, exists := byID[keptJob.ID]
	if !exists {
		t.Fatalf("expected active qB job #%d to remain", keptJob.ID)
	}
	if gotKept.Progress < 0.34 {
		t.Fatalf("expected active qB job progress updated to 0.35, got %v", gotKept.Progress)
	}
	if _, exists := byID[freshJob.ID]; !exists {
		t.Fatalf("expected freshly pushed 0%% queued job #%d within grace period to remain", freshJob.ID)
	}
}

func TestPollAndProcessJobs_AutoImportsExternalQBTorrents(t *testing.T) {
	extHash := "dddddddddddddddddddddddddddddddddddddddd"

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]QBTorrentInfo{{
				Hash:        extHash,
				Name:        "地理8分钟.S04.2025.1080P.WEB-DL.H264.AAC-PigoWeb",
				Size:        1024 * 1024 * 500,
				Progress:    1.0,
				SavePath:    "/download",
				ContentPath: "/download/地理8分钟.S04.2025.1080P.WEB-DL.H264.AAC-PigoWeb",
				Tracker:     "https://tracker.piggo.me/announce?passkey=test",
			}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "pt_ext_import_test.db"))
	if err != nil {
		t.Fatalf("open temp store: %v", err)
	}
	defer st.Close()

	if err := st.SavePTConfig(&model.PTConfig{
		QBURL:               qbSrv.URL,
		AutoUploadEnabled:   false, // verify import -> seeding transition cleanly without 115 network call
		DefaultMinSeedHours: 24,
	}); err != nil {
		t.Fatalf("save pt config: %v", err)
	}
	_ = st.SavePTSite(&model.PTSite{
		Name:         "猪猪 (PigGo)",
		Domain:       "piggo.me",
		BaseURL:      "https://piggo.me",
		SiteType:     "nexusphp",
		MinSeedHours: 24,
		Enabled:      true,
	})

	svc := NewService(st, nil, nil)
	if err := svc.PollAndProcessJobs(context.Background()); err != nil {
		t.Fatalf("first PollAndProcessJobs: %v", err)
	}
	// Second poll must NOT create duplicate
	if err := svc.PollAndProcessJobs(context.Background()); err != nil {
		t.Fatalf("second PollAndProcessJobs: %v", err)
	}

	jobs, err := st.ListPTDownloadJobs("", 20)
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("expected 1 auto-imported job without duplicates, got %d", len(jobs))
	}
	if jobs[0].SiteName != "猪猪 (PigGo)" || jobs[0].Status != "seeding" || jobs[0].Progress < 0.999 {
		t.Fatalf("unexpected imported job state: %+v", jobs[0])
	}
}
