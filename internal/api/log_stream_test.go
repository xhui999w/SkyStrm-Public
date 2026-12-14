package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skystrm/internal/logger"
)

func TestLogStreamReplaysAndDeliversNewEntries(t *testing.T) {
	hub := logger.NewHub(200)
	server := &Server{log: hub}
	hub.Info("organizer", "开始自动整理")
	httpServer := httptest.NewServer(http.HandlerFunc(server.handleLogStream))
	defer httpServer.Close()

	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatal("stream allows proxy buffering")
	}
	stream := bufio.NewScanner(response.Body)
	next := func() logger.Entry {
		t.Helper()
		for stream.Scan() {
			if data, ok := strings.CutPrefix(stream.Text(), "data: "); ok {
				var entry logger.Entry
				if err := json.Unmarshal([]byte(data), &entry); err != nil {
					t.Fatal(err)
				}
				return entry
			}
		}
		t.Fatalf("stream ended before log entry: %v", stream.Err())
		return logger.Entry{}
	}
	history := next()
	hub.Info("organizer", "已入库 [测试影片]")
	live := next()
	if history.Message != "开始自动整理" || live.Message != "已入库 [测试影片]" || live.ID != history.ID+1 {
		t.Fatalf("unexpected log entries: %+v, %+v", history, live)
	}
}
