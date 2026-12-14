package pt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNormalizeTRRPCURL(t *testing.T) {
	cases := map[string]string{
		"http://192.168.1.100:9091":                  "http://192.168.1.100:9091/transmission/rpc",
		"http://192.168.1.100:9091/":                 "http://192.168.1.100:9091/transmission/rpc",
		"http://192.168.1.100:9091/transmission":     "http://192.168.1.100:9091/transmission/rpc",
		"http://192.168.1.100:9091/transmission/rpc": "http://192.168.1.100:9091/transmission/rpc",
		"192.168.1.100:9091":                         "http://192.168.1.100:9091/transmission/rpc",
	}
	for in, want := range cases {
		if got := NormalizeTRRPCURL(in); got != want {
			t.Fatalf("NormalizeTRRPCURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTRClientSessionHandshakeAndAdd(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		user, pass, ok := r.BasicAuth()
		if !ok || user != "truser" || pass != "trpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Transmission-Session-Id") != "sid-xyz" {
			w.Header().Set("X-Transmission-Session-Id", "sid-xyz")
			w.WriteHeader(http.StatusConflict)
			return
		}
		var req trRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "session-get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"version":      "4.0.6 (38c164933e)",
					"rpc-version":  17,
					"download-dir": "/downloads",
				},
			})
		case "torrent-add":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": "success",
				"arguments": map[string]any{
					"torrent-added": map[string]any{
						"id":         1,
						"hashString": "ABCDEF0123456789ABCDEF0123456789ABCDEF01",
						"name":       "demo.mkv",
					},
				},
			})
		}
	}))
	defer srv.Close()

	cli := NewTRClient(srv.URL, "truser", "trpass")
	info, err := cli.SessionGet(context.Background())
	if err != nil {
		t.Fatalf("SessionGet failed: %v", err)
	}
	if info.Version != "4.0.6 (38c164933e)" || info.DownloadDir != "/downloads" {
		t.Fatalf("unexpected session info: %+v", info)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected 2 calls (409 handshake + retry), got %d", calls)
	}

	hash, err := cli.AddTorrentBytes(context.Background(), []byte("d8:announce1:xe"), "/downloads", true, []string{"skystrm, seed"})
	if err != nil {
		t.Fatalf("AddTorrentBytes failed: %v", err)
	}
	if hash != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Fatalf("unexpected hash: %q", hash)
	}
}
