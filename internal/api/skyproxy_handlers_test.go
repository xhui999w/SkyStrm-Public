package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skystrm/internal/config"
	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/proxy"
	"skystrm/internal/store"
	"skystrm/web"
)

func TestSkyProxyAPIsAndViewerPortalIsolation(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := config.Load()
	cfg.JWTSecret = "api-test-secret"
	cfg.SecretKey = "api-test-secret"
	st.SetSecretKey(cfg.SecretKey)

	logHub := logger.NewHub(50)
	drivers := p115.NewManager(st)
	proxySvc := proxy.NewService(st, drivers, logHub)
	srv := NewServer(context.Background(), cfg, st, drivers, nil, proxySvc, nil, nil, nil, nil, logHub, web.StaticFS())
	h := srv.Handler()

	// 1. Portal page renders HTML
	req := httptest.NewRequest(http.MethodGet, "/portal", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SkyStrm") {
		t.Fatalf("expected /portal HTML 200, got %d", rec.Code)
	}

	// 2. Viewer JWT cannot access admin endpoints
	viewerTok := signViewerToken(cfg.JWTSecret, "alice", "emby_alice", time.Hour)
	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/skyproxy/stats", nil)
	reqAdmin.Header.Set("Authorization", "Bearer "+viewerTok)
	recAdmin := httptest.NewRecorder()
	h.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusUnauthorized {
		t.Fatalf("viewer token must be rejected from admin API, got %d", recAdmin.Code)
	}

	// 3. Viewer JWT can access /api/portal/me and bind/unbind lifecycle
	_ = st.UpsertEmbyUser(&model.EmbyUser{EmbyUserID: "emby_alice", Username: "alice", AllowPoolFallback: true})
	if err := srv.bindViewer115Cookie(&jwtClaims{Sub: "alice", Role: "viewer", EmbyUID: "emby_alice"}, "UID=1_A_1; CID=c; SEID=s;", "1", "wechatmini"); err != nil {
		t.Fatalf("bindViewer115Cookie failed: %v", err)
	}

	reqMe := httptest.NewRequest(http.MethodGet, "/api/portal/me", nil)
	reqMe.Header.Set("Authorization", "Bearer "+viewerTok)
	recMe := httptest.NewRecorder()
	h.ServeHTTP(recMe, reqMe)
	if recMe.Code != http.StatusOK || !strings.Contains(recMe.Body.String(), `"is_self_owned":true`) {
		t.Fatalf("unexpected /api/portal/me: %d %s", recMe.Code, recMe.Body.String())
	}

	// 4. Admin JWT can deduce path mapping and read SkyProxy stats
	adminTok := signToken(cfg.JWTSecret, "admin", time.Hour)
	body, _ := json.Marshal(map[string]string{
		"emby_path":   "/media/movies/Inception.mkv",
		"target_path": "/115/movies/Inception.mkv",
	})
	reqDed := httptest.NewRequest(http.MethodPost, "/api/skyproxy/path/deduce", bytes.NewReader(body))
	reqDed.Header.Set("Authorization", "Bearer "+adminTok)
	recDed := httptest.NewRecorder()
	h.ServeHTTP(recDed, reqDed)
	if recDed.Code != http.StatusOK || !strings.Contains(recDed.Body.String(), `"/media#/115"`) {
		t.Fatalf("unexpected path deduce response: %d %s", recDed.Code, recDed.Body.String())
	}

	// 5. Viewer unbind removes credential cleanly
	reqUnbind := httptest.NewRequest(http.MethodPost, "/api/portal/unbind", nil)
	reqUnbind.Header.Set("Authorization", "Bearer "+viewerTok)
	recUnbind := httptest.NewRecorder()
	h.ServeHTTP(recUnbind, reqUnbind)
	if recUnbind.Code != http.StatusOK {
		t.Fatalf("expected 200 on unbind, got %d", recUnbind.Code)
	}
	if _, err := st.FindSubAccountByOwner("emby_alice"); err == nil {
		t.Fatalf("expected viewer sub-account deleted on unbind")
	}
}

func TestProxyListenPortValidationAndUpstreamTest(t *testing.T) {
	if got := proxy.ParsePortFromAddr(":18096", 8095); got != 18096 {
		t.Fatalf("ParsePortFromAddr(:18096) = %d, want 18096", got)
	}
	if got := proxy.ParsePortFromAddr("0.0.0.0:9096", 8095); got != 9096 {
		t.Fatalf("ParsePortFromAddr(0.0.0.0:9096) = %d, want 9096", got)
	}
	if got := proxy.ParsePortFromAddr("invalid", 8095); got != 8095 {
		t.Fatalf("ParsePortFromAddr(invalid) = %d, want 8095", got)
	}

	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "port.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := config.Load()
	cfg.ListenAddr = ":9527"
	cfg.ProxyAddr = ":8095"
	cfg.JWTSecret = "port-test-secret"

	logHub := logger.NewHub(50)
	drivers := p115.NewManager(st)
	proxySvc := proxy.NewService(st, drivers, logHub)
	srv := NewServer(context.Background(), cfg, st, drivers, nil, proxySvc, nil, nil, nil, nil, logHub, nil)
	srv.embyClient = &http.Client{
		Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			if r.URL.Path == "/System/Info" && r.URL.Query().Get("api_key") == "good-key" {
				rec.Header().Set("Content-Type", "application/json")
				_, _ = rec.WriteString(`{"ServerName":"UGREEN-Emby","Version":"4.8.10.0"}`)
			} else {
				rec.WriteHeader(http.StatusUnauthorized)
			}
			return rec.Result(), nil
		}),
	}
	h := srv.Handler()
	adminTok := signToken(cfg.JWTSecret, "admin", time.Hour)

	// 1. Saving port equal to admin port (9527) must be rejected
	badBody, _ := json.Marshal(map[string]any{"enabled": false, "listen_port": 9527})
	reqBad := httptest.NewRequest(http.MethodPut, "/api/proxy/config", bytes.NewReader(badBody))
	reqBad.Header.Set("Authorization", "Bearer "+adminTok)
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on admin port conflict, got %d %s", recBad.Code, recBad.Body.String())
	}

	// 2. Saving valid custom port (18096, enabled=false so no socket bind in sandbox) persists and reflects in /api/invites
	okBody, _ := json.Marshal(map[string]any{
		"enabled":      false,
		"listen_port":  18096,
		"upstream_url": "http://192.168.1.100:8096",
		"api_key":      "good-key",
	})
	reqOK := httptest.NewRequest(http.MethodPut, "/api/proxy/config", bytes.NewReader(okBody))
	reqOK.Header.Set("Authorization", "Bearer "+adminTok)
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), `"listen_port":18096`) {
		t.Fatalf("expected 200 with listen_port 18096, got %d %s", recOK.Code, recOK.Body.String())
	}

	reqInv := httptest.NewRequest(http.MethodGet, "/api/invites", nil)
	reqInv.Header.Set("Authorization", "Bearer "+adminTok)
	recInv := httptest.NewRecorder()
	h.ServeHTTP(recInv, reqInv)
	if recInv.Code != http.StatusOK || !strings.Contains(recInv.Body.String(), `"proxy_addr":":18096"`) {
		t.Fatalf("expected /api/invites to reflect listen_port :18096, got %d %s", recInv.Code, recInv.Body.String())
	}

	// 3. POST /api/proxy/test verifies upstream Emby & API key
	testBody, _ := json.Marshal(map[string]string{
		"upstream_url": "http://192.168.1.100:8096",
		"api_key":      "good-key",
	})
	reqTest := httptest.NewRequest(http.MethodPost, "/api/proxy/test", bytes.NewReader(testBody))
	reqTest.Header.Set("Authorization", "Bearer "+adminTok)
	recTest := httptest.NewRecorder()
	h.ServeHTTP(recTest, reqTest)
	if recTest.Code != http.StatusOK || !strings.Contains(recTest.Body.String(), "UGREEN-Emby") {
		t.Fatalf("expected 200 with server name, got %d %s", recTest.Code, recTest.Body.String())
	}
}
