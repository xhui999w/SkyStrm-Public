package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

func TestSYCatalogChartsAndMixedPublicList(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "fixture" {
			t.Error("missing TMDB credential")
		}
		switch r.URL.Path {
		case "/3/tv/on_the_air":
			_, _ = w.Write([]byte(`{"results":[{"id":9,"name":"灯塔"}],"total_pages":4}`))
		case "/4/list/42":
			if r.URL.Query().Get("page") != "2" {
				t.Error("missing list page")
			}
			_, _ = w.Write([]byte(`{"name":"片单测试","total_pages":3,"results":[{"id":9,"media_type":"movie","title":"海边"},{"id":9,"media_type":"tv","name":"灯塔"},{"id":10,"media_type":"movie","title":"隐藏内容","adult":true}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer tmdb.Close()
	core, err := st.GetCoreConfig()
	if err != nil {
		t.Fatal(err)
	}
	core.TMDBAPIDomain, core.TMDBAPIKey = tmdb.URL, "fixture"
	if err := st.SaveCoreConfig(core); err != nil {
		t.Fatal(err)
	}
	sub := store.SYSubscription{Title: "灯塔", Day: "2026-11-30", Kind: "tv"}
	if ok, err := st.SaveSYSubscription(context.Background(), &sub, &store.SYSubscriptionDetails{TMDBID: 9}); err != nil || !ok {
		t.Fatalf("save subscription: %v", err)
	}
	server := &Server{store: st, orgSvc: organizer.NewService(st, nil, nil)}
	for _, check := range []struct {
		query       string
		name        string
		page, pages int
		kinds       []string
	}{
		{"kind=tv&chart=current", "", 1, 4, []string{"tv"}},
		{"list_id=42&page=2", "片单测试", 2, 3, []string{"movie", "tv"}},
	} {
		w := httptest.NewRecorder()
		server.handleSYCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog?"+check.query, nil))
		var result struct {
			Name        string
			Items       []syCatalogItem
			Page, Pages int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK ||
			result.Name != check.name || result.Page != check.page || result.Pages != check.pages || len(result.Items) != len(check.kinds) {
			t.Fatalf("%s: %d %s (%v)", check.query, w.Code, w.Body, err)
		}
		for index, item := range result.Items {
			var wantID int64
			if check.kinds[index] == "tv" {
				wantID = sub.ID
			}
			if item.Kind != check.kinds[index] || item.SubscribedID != wantID || item.CanShare {
				t.Fatalf("unexpected catalog item: %+v", item)
			}
		}
	}
	w := httptest.NewRecorder()
	server.handleSYCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog?list_id=-1", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid list ID: %d %s", w.Code, w.Body)
	}
}

func TestSYSeasonCalendarUsesEpisodeAiringAndLocalSTRM(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/tv/2354/season/2" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"episodes":[{"episode_number":3,"air_date":"2026-12-03"},{"episode_number":2,"air_date":"2026-12-01"},{"episode_number":1,"air_date":"2026-12-01"},{"episode_number":4,"air_date":null}]}`))
	}))
	defer tmdb.Close()
	core, err := st.GetCoreConfig()
	if err != nil {
		t.Fatal(err)
	}
	core.TMDBAPIDomain, core.TMDBAPIKey = tmdb.URL, "fixture"
	if err := st.SaveCoreConfig(core); err != nil {
		t.Fatal(err)
	}
	full := store.DefaultFullSyncConfig()
	full.LocalDir = root
	if err := st.SaveFullSyncConfig(full); err != nil {
		t.Fatal(err)
	}
	series := store.SYSubscription{Title: "灯塔", Kind: "tv", Day: "2026-11-15"}
	details := &store.SYSubscriptionDetails{TMDBID: 2354, Season: 2, Provider: "115"}
	if ok, err := st.SaveSYSubscription(ctx, &series, details); err != nil || !ok {
		t.Fatalf("save subscription: %v", err)
	}
	for _, episode := range []string{"S02E01", "S01E02"} {
		strm := filepath.Join(root, episode+".strm")
		index := &model.FileIndex{TaskID: syncengine.FullSyncTaskID, AccountID: 1, FileID: episode, FileCategory: "video", Name: episode + ".mkv", LocalSTRM: strm}
		if err := st.UpsertFileIndex(index); err != nil {
			t.Fatal(err)
		}
		record := &model.OrganizeRecord{FileID: episode, Title: series.Title, TMDBID: details.TMDBID, MediaType: series.Kind, Status: "done"}
		if err := st.AddOrganizeRecord(record); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(strm, []byte("https://example.test/video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	server := &Server{store: st, orgSvc: organizer.NewService(st, nil, nil)}
	item := store.SYManagedSubscription{SYSubscription: series, Details: *details}
	airings, err := server.refreshSYSeason(ctx, item, time.Now())
	if err != nil || len(airings) != 3 {
		t.Fatalf("refresh season: %+v, %v", airings, err)
	}
	available, err := server.sySeasonInLibrary(ctx, root, item)
	if err != nil {
		t.Fatal(err)
	}
	missing := missingSYAirings(airings, available, "2026-12-01")
	if len(missing) != 1 || !missing[2] {
		t.Fatalf("expected only episode 2 missing: %+v", missing)
	}
	w := httptest.NewRecorder()
	server.handleSYCalendar(w, httptest.NewRequest(http.MethodGet, "/api/sy/calendar?from=2026-12-01", nil))
	var calendar []struct {
		Episode   string `json:"episode"`
		InLibrary bool   `json:"in_library"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &calendar); err != nil || w.Code != http.StatusOK ||
		len(calendar) != 3 || calendar[0].Episode != "S02E01" || !calendar[0].InLibrary || calendar[1].InLibrary {
		t.Fatalf("expected per-episode calendar states: %d, %s, %v", w.Code, w.Body, err)
	}
	details.Season = 3
	if ok, err := st.SaveSYSubscription(ctx, &series, details); err != nil || !ok {
		t.Fatalf("change season: %v", err)
	}
	if ok, err := st.SetSYSeasonSchedule(ctx, item, time.Now().UnixMilli(), airings); err != nil || ok {
		t.Fatalf("stale refresh accepted after changing season: %v, %v", ok, err)
	}
}

func TestSYShareRequiresSubscribedEpisodeAndWrittenSTRM(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	full := store.DefaultFullSyncConfig()
	full.LocalDir = root
	full.RemoteCID = "100"
	if err := st.SaveFullSyncConfig(full); err != nil {
		t.Fatal(err)
	}
	server := &Server{store: st}
	call := func(method string, id int64, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/sy/subscriptions/share", strings.NewReader(body))
		r.SetPathValue("id", strconv.FormatInt(id, 10))
		w := httptest.NewRecorder()
		server.handleSYShare(w, r)
		return w
	}
	require := func(w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code {
			t.Fatalf("got HTTP %d, want %d; body %s", w.Code, code, w.Body)
		}
	}

	series := store.SYSubscription{Title: "灯塔", Kind: "tv", Day: "2026-11-29", Episode: "S01E03"}
	details := &store.SYSubscriptionDetails{TMDBID: 2354, Provider: "115"}
	ctx := context.Background()
	if ok, err := st.SaveSYSubscription(ctx, &series, details); err != nil || !ok {
		t.Fatalf("save: %v", err)
	}
	require(call(http.MethodGet, series.ID+1, ""), http.StatusNotFound)
	require(call(http.MethodGet, series.ID, ""), http.StatusConflict)

	for _, episode := range []string{"S01E02", "S01E03"} {
		strm := filepath.Join(root, "灯塔 "+episode+".strm")
		if err := st.UpsertFileIndex(&model.FileIndex{
			TaskID: syncengine.FullSyncTaskID, AccountID: 1, FileID: episode, FileCategory: "video",
			Name: "灯塔 " + episode + ".mkv", LocalSTRM: strm,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddOrganizeRecord(&model.OrganizeRecord{FileID: episode, Title: series.Title, TMDBID: details.TMDBID, MediaType: series.Kind, Status: "done"}); err != nil {
			t.Fatal(err)
		}

		require(call(http.MethodGet, series.ID, ""), http.StatusConflict)
		if err := os.WriteFile(strm, []byte("https://examples.invalid/strm"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	require(call(http.MethodGet, series.ID, ""), http.StatusOK)
	indexed, err := st.ListSYIndexedMedia(ctx, syncengine.FullSyncTaskID)
	if err != nil || len(indexed) != 2 || indexed[0].IndexedAt.IsZero() {
		t.Fatalf("expected two timestamped media-index entries, got %v, %v", indexed, err)
	}
	require(call(http.MethodPut, series.ID, `{"url":"https://example.test/s/mock"}`), http.StatusBadRequest)
	require(call(http.MethodPut, series.ID, `{"url":"https://115.com/s/syfixture"}`), http.StatusOK)

	items, err := st.ListSYManagedSubscriptions(ctx)
	if err != nil || len(items) != 1 || items[0].Details.PublishURL == "" {
		t.Fatalf("expected persisted share link, got %d items, err %v", len(items), err)
	}
	series.Episode = "S01E02"
	if ok, err := st.SaveSYSubscription(ctx, &series, nil); err != nil || !ok {
		t.Fatalf("edit: %v", err)
	}
	result := call(http.MethodGet, series.ID, "")
	require(result, http.StatusOK)
	var share struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &share); err != nil || share.URL != "" {
		t.Fatalf("old episode's share link retained after edit: %v", err)
	}
}

func TestSYResourceProviderAcceptsWrappedAndDirectResults(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		t.Run(strconv.FormatBool(wrapped), func(t *testing.T) {
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/api/search" || q.Get("kw") != "灯塔" || q.Get("channels") != "verified_channel" || q.Get("src") != "tg" {
					t.Errorf("incorrect provider request: %s", r.URL)
				}
				if r.Header.Get("Authorization") != "Bearer synthetic-token" {
					t.Error("configured token missing")
				}
				const raw = `{"merged_by_type":{"115":[{"url":"https://115.com/s/abc","note":"灯塔","source":"tg:verified_channel","images":["https://unrelated.example/cover.jpg","https://image.tmdb.org/t/p/w500/track.jpg?tag=123","https://image.tmdb.org/t/p/w500/cover.jpg","https://image.tmdb.org/t/p/w500/extra.jpg"]},{"url":"https://unrelated.example/s/abc","source":"tg:verified_channel"}]}}`
				if wrapped {
					w.Write([]byte(`{"code":0,"data":` + raw + "}"))
				} else {
					w.Write([]byte(raw))
				}
			}))
			defer provider.Close()
			items, err := new(Server).searchSYResources(context.Background(), store.SYSettings{
				SearchURL: provider.URL, SearchToken: "synthetic-token",
			}, "灯塔", "115", []string{"verified_channel"}, false)
			if err != nil || len(items) != 1 || items[0].Provider != "115" {
				t.Fatalf("search returned %v, %v", items, err)
			}
			if images := items[0].Images; len(images) != 1 || images[0] != "https://image.tmdb.org/t/p/w342/cover.jpg" {
				t.Fatalf("unexpected resource images: %v", images)
			}
		})
	}
}

type syFakeTransfers struct {
	p115.Driver
	calls    int
	err      error
	received []p115.FileItem
	share    map[string][]p115.FileItem
}

func (d *syFakeTransfers) ReceiveShareFile(context.Context, string, string, string, string) (string, error) {
	d.calls++
	return "", d.err
}

func (d *syFakeTransfers) ListFiles(context.Context, string) ([]p115.FileItem, error) {
	return d.received, nil
}

func (d *syFakeTransfers) ListShareFiles(_ context.Context, _, _, cid string) ([]p115.FileItem, error) {
	return d.share[cid], nil
}

func TestSYTransferDoesNotRepeatAConfirmedReceive(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{store: st}
	d := &syFakeTransfers{}
	ctx := context.Background()
	file := p115.FileItem{FileID: "200", Name: "影片.mp4", Size: 100}
	if _, err := s.trackSYIngest(ctx, d, store.SYManagedSubscription{}, 1, "100", "share", "verify", file, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.trackSYIngest(ctx, d, store.SYManagedSubscription{}, 1, "100", "share", "verify", file, 0); err != errSYTransferClaimed || d.calls != 1 {
		t.Fatalf("second request: %v, total receives: %d", err, d.calls)
	}
}

func TestSYIngestRejectionRetriesAndProgressFollowsFile(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{store: st}
	ctx := context.Background()
	sub := store.SYManagedSubscription{SYSubscription: store.SYSubscription{ID: 12}, Details: store.SYSubscriptionDetails{Season: 1}}
	file := p115.FileItem{FileID: "200", Name: "示例 S01E02.mp4", Size: 100, SHA1: "abcdef"}
	d := &syFakeTransfers{err: &p115.ShareReceiveRejected{Message: "explicit fixture rejection"}}
	job, err := s.trackSYIngest(ctx, d, sub, 1, "100", "share", "1234", file, 2)
	if err == nil {
		t.Fatal("expected rejection")
	}
	readJob := func() store.SYIngestTransfer {
		t.Helper()
		item, err := st.GetSYIngestTransfer(ctx, job.ID, sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	job = readJob()
	if job.State != "rejected" {
		t.Fatalf("got %s", job.State)
	}
	d.err = nil
	d.received = []p115.FileItem{{FileID: "999", Name: file.Name, Size: 100, SHA1: "wrong"}, {FileID: "300", Name: file.Name, Size: 100, SHA1: file.SHA1}}
	if err := s.receiveSYIngest(ctx, d, job, true); err != nil {
		t.Fatal(err)
	}
	job = readJob()
	if job.State != "saved" || job.ReceivedID != "300" || d.calls != 2 {
		t.Fatalf("state=%s id=%s calls=%d", job.State, job.ReceivedID, d.calls)
	}
	if err := s.receiveSYIngest(ctx, d, job, true); !errors.Is(err, errSYTransferClaimed) {
		t.Fatalf("confirmed receipt retried: %v", err)
	}
	if err := st.AddOrganizeRecord(&model.OrganizeRecord{FileID: "300", Status: "failed", ErrorMsg: "temporary organizer failure"}); err != nil {
		t.Fatal(err)
	}
	view, err := s.syIngestFile(ctx, root, job)
	if err != nil || view.Stage != "organize_failed" || view.Retry != "organize" {
		t.Fatalf("%+v: %v", view, err)
	}
	if err := st.AddOrganizeRecord(&model.OrganizeRecord{FileID: "300", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	view, err = s.syIngestFile(ctx, root, job)
	if err != nil || view.Stage != "organized" || view.Retry != "sync" {
		t.Fatalf("%+v: %v", view, err)
	}
	strm := filepath.Join(root, "测试.strm")
	if err := os.WriteFile(strm, []byte("https://example.test/"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertFileIndex(&model.FileIndex{TaskID: syncengine.FullSyncTaskID, AccountID: 1, FileID: "300", FileCategory: "video", LocalSTRM: strm}); err != nil {
		t.Fatal(err)
	}
	view, err = s.syIngestFile(ctx, root, job)
	if err != nil || view.Stage != "strm" || view.Retry != "" {
		t.Fatalf("%+v: %v", view, err)
	}
}

func TestSYSeasonPackOnlyTransfersUnambiguousMissingEpisodes(t *testing.T) {
	d := &syFakeTransfers{share: map[string][]p115.FileItem{
		"0": {{FileID: "100", Name: "Season 1", IsDir: true}},
		"100": {
			{FileID: "201", Name: "灯塔.S01E01.mp4"}, {FileID: "202", Name: "灯塔.S01E02.mp4"},
			{FileID: "203", Name: "灯塔.S01E03-E04.mp4"}, {FileID: "204", Name: "灯塔.S01E04.720p.mkv"},
			{FileID: "205", Name: "灯塔.S01E04.1080p.mkv"}, {FileID: "206", Name: "灯塔.S01E05.mp4"},
			{FileID: "207", Name: "灯塔.S02E03.mp4"}, {FileID: "208", Name: "灯塔.S01E03.srt"},
			{FileID: "209", Name: "灯塔.S01E06.mp4"},
		},
	}}
	ctx := context.Background()
	missing := map[int]bool{2: true, 3: true, 4: true, 5: true}
	plan, err := syPlanSeasonPack(ctx, d, "share", "", 1, missing)
	if err != nil || len(plan) != 3 || plan[0].Episode != 2 || plan[1].Status != "ambiguous" || plan[2].Episode != 5 {
		t.Fatalf("incorrect plan %+v: %v", plan, err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{store: st}
	sub := store.SYManagedSubscription{SYSubscription: store.SYSubscription{ID: 24}, Details: store.SYSubscriptionDetails{Season: 1}}
	d.err = errors.New("ambiguous remote result")
	if n := s.syApplySeasonPlan(ctx, d, sub, 1, "110", "share", "", plan[:1], missing); n != 0 {
		t.Fatal("ambiguous transfer recorded as successful")
	}
	d.err = nil
	if n := s.syApplySeasonPlan(ctx, d, sub, 1, "110", "share", "", plan, missing); n != 1 || d.calls != 2 || plan[2].Status != "saved" {
		t.Fatalf("expected pending E02 to be skipped and E05 saved; saved=%d calls=%d plan=%+v", n, d.calls, plan)
	}
}
