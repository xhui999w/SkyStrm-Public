package syncengine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendOnlyChangedSTRMPaths(t *testing.T) {
	result := &SyncResult{}
	result.recordSTRMWrite("/media/unchanged.strm", false, false)
	result.recordSTRMWrite("/media/片一.strm", true, false)
	result.recordSTRMWrite("/media/片二.strm", false, true)
	result.recordMediaUpdate("/media/旧片.strm", "Deleted")
	if len(result.mediaUpdates) != 3 || result.STRMCreated != 1 || result.STRMUpdated != 1 {
		t.Fatalf("unexpected change set: %+v", result)
	}
	updates := make([]mediaUpdate, 0, len(result.mediaUpdates))
	for path, kind := range result.mediaUpdates {
		updates = append(updates, mediaUpdate{Path: mapMediaPath(path, "/media#/mnt/movies", "unix"), UpdateType: kind})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/Library/Media/Updated" || r.Header.Get("X-Emby-Token") != "test-token" || r.Header.Get("X-Emby-Client") != "SkyStrm" {
			t.Error("incorrect notification request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var payload struct{ Updates []mediaUpdate }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Updates) != 3 {
			t.Error("incorrect notification payload", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		kinds := make(map[string]string)
		for _, update := range payload.Updates {
			kinds[update.Path] = update.UpdateType
		}
		if kinds["/mnt/movies/片一.strm"] != "Created" || kinds["/mnt/movies/片二.strm"] != "Modified" || kinds["/mnt/movies/旧片.strm"] != "Deleted" {
			t.Error("wrong paths or change types", kinds)
		}
		w.Header().Set("X-Reel-Skipped-Paths", "1")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	if skipped, err := sendMediaUpdates(context.Background(), server.Client(), server.URL, "test-token", updates); err != nil || skipped != 1 {
		t.Fatal(skipped, err)
	}
	if got := mapMediaPath("/media2/movie.strm", "/media#/mnt/movies", "unix"); got != "/media2/movie.strm" {
		t.Fatal("mapping crossed a directory boundary", got)
	}
}
