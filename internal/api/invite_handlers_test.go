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

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEmbyInviteLifecycleSignupRenewRevokeAndExpiry(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "invite.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := config.Load()
	cfg.JWTSecret = "invite-test-secret"
	cfg.SecretKey = "invite-test-secret"
	st.SetSecretKey(cfg.SecretKey)

	// Fake upstream Emby API (in-process, zero socket binding)
	var createdUsers []string
	var deletedUsers []string
	var lastPolicy map[string]any
	embyMux := http.NewServeMux()
	embyMux.HandleFunc("/Library/MediaFolders", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Items": []map[string]any{
				{"Id": "lib_movies", "Name": "电影库", "CollectionType": "movies"},
				{"Id": "lib_tv", "Name": "剧集库", "CollectionType": "tvshows"},
			},
		})
	})
	embyMux.HandleFunc("/Users/New", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"Name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		uid := "emby_uid_" + body.Name
		createdUsers = append(createdUsers, uid)
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": uid, "Name": body.Name, "Policy": map[string]any{}})
	})
	embyMux.HandleFunc("/Users/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deletedUsers = append(deletedUsers, strings.TrimPrefix(r.URL.Path, "/Users/"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/Password") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/Policy") {
			_ = json.NewDecoder(r.Body).Decode(&lastPolicy)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	_ = st.SaveProxyConfig(&model.ProxyConfig{
		Enabled:          true,
		UpstreamURL:      "http://emby.local",
		UpstreamType:     "emby",
		APIKey:           "admin-api-key",
		EnableSelfPortal: true,
	})

	logHub := logger.NewHub(100)
	drivers := p115.NewManager(st)
	proxySvc := proxy.NewService(st, drivers, logHub)
	srv := NewServer(context.Background(), cfg, st, drivers, nil, proxySvc, nil, nil, nil, nil, logHub, web.StaticFS())
	srv.embyClient = &http.Client{Transport: rtFunc(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		embyMux.ServeHTTP(rec, req)
		return rec.Result(), nil
	})}
	h := srv.Handler()
	adminTok := signToken(cfg.JWTSecret, "admin", time.Hour)

	// 1. Signup page renders HTML
	reqPage := httptest.NewRequest(http.MethodGet, "/emby-signup", nil)
	recPage := httptest.NewRecorder()
	h.ServeHTTP(recPage, reqPage)
	if recPage.Code != http.StatusOK || !strings.Contains(recPage.Body.String(), "邀请码") {
		t.Fatalf("expected /emby-signup 200 HTML, got %d", recPage.Code)
	}

	// 2. Fetch libraries from Emby
	reqLib := httptest.NewRequest(http.MethodGet, "/api/invites/libraries", nil)
	reqLib.Header.Set("Authorization", "Bearer "+adminTok)
	recLib := httptest.NewRecorder()
	h.ServeHTTP(recLib, reqLib)
	if recLib.Code != http.StatusOK || !strings.Contains(recLib.Body.String(), "lib_movies") {
		t.Fatalf("unexpected libraries response: %d %s", recLib.Code, recLib.Body.String())
	}

	// 3. Generate 2 one-time invite codes (selected library)
	genBody, _ := json.Marshal(map[string]any{
		"count":               2,
		"valid_days":          7,
		"note":                "朋友测试",
		"library_scope":       "selected",
		"library_ids":         []string{"lib_movies"},
		"library_names":       []string{"电影库"},
		"allow_pool_fallback": true,
	})
	reqGen := httptest.NewRequest(http.MethodPost, "/api/invites/generate", bytes.NewReader(genBody))
	reqGen.Header.Set("Authorization", "Bearer "+adminTok)
	recGen := httptest.NewRecorder()
	h.ServeHTTP(recGen, reqGen)
	if recGen.Code != http.StatusOK {
		t.Fatalf("generate failed: %d %s", recGen.Code, recGen.Body.String())
	}
	var genRes struct {
		Codes []struct {
			ID       int64  `json:"id"`
			Code     string `json:"code"`
			CodeTail string `json:"code_tail"`
		} `json:"codes"`
	}
	_ = json.Unmarshal(recGen.Body.Bytes(), &genRes)
	if len(genRes.Codes) != 2 {
		t.Fatalf("expected 2 codes, got %d", len(genRes.Codes))
	}

	// Verify plaintext code is NOT stored in DB
	storedInv, _ := st.GetEmbyInvite(genRes.Codes[0].ID)
	if storedInv.CodeHash == genRes.Codes[0].Code || strings.Contains(storedInv.CodeHash, "-") {
		t.Fatalf("invite code must be hashed, not stored plaintext")
	}

	// 3b. Preview invite validity before signup
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/portal/invite-preview?code="+genRes.Codes[0].Code, nil)
	recPrev := httptest.NewRecorder()
	h.ServeHTTP(recPrev, reqPrev)
	if recPrev.Code != http.StatusOK || !strings.Contains(recPrev.Body.String(), `"valid":true`) || !strings.Contains(recPrev.Body.String(), `"valid_days":7`) {
		t.Fatalf("unexpected invite preview: %d %s", recPrev.Code, recPrev.Body.String())
	}

	// 4. Viewer signs up with Invite #1
	signBody, _ := json.Marshal(map[string]string{
		"invite_code": genRes.Codes[0].Code,
		"username":    "xiangwei",
		"password":    "pass1234",
	})
	reqSign := httptest.NewRequest(http.MethodPost, "/api/portal/signup", bytes.NewReader(signBody))
	recSign := httptest.NewRecorder()
	h.ServeHTTP(recSign, reqSign)
	if recSign.Code != http.StatusOK {
		t.Fatalf("signup failed: %d %s", recSign.Code, recSign.Body.String())
	}
	if len(createdUsers) != 1 || createdUsers[0] != "emby_uid_xiangwei" {
		t.Fatalf("expected Emby user created, got %v", createdUsers)
	}
	if lastPolicy["EnableAllFolders"] != false {
		t.Fatalf("expected selected library policy EnableAllFolders=false, got %v", lastPolicy)
	}

	// 5. Re-using the same invite code MUST fail (one-time code)
	recSign2 := httptest.NewRecorder()
	h.ServeHTTP(recSign2, httptest.NewRequest(http.MethodPost, "/api/portal/signup", bytes.NewReader(signBody)))
	if recSign2.Code != http.StatusBadRequest {
		t.Fatalf("reusing invite must fail with 400, got %d", recSign2.Code)
	}

	// 6. Renew Invite #1 (+30 days)
	renewBody, _ := json.Marshal(map[string]any{"add_days": 30})
	reqRenew := httptest.NewRequest(http.MethodPost, "/api/invites/1/renew", bytes.NewReader(renewBody))
	reqRenew.Header.Set("Authorization", "Bearer "+adminTok)
	recRenew := httptest.NewRecorder()
	h.ServeHTTP(recRenew, reqRenew)
	if recRenew.Code != http.StatusOK || !strings.Contains(recRenew.Body.String(), "续期 +30 天") {
		t.Fatalf("renew failed: %d %s", recRenew.Code, recRenew.Body.String())
	}

	// 7. Revoke Invite #1 -> deletes upstream Emby user & local records
	reqRev := httptest.NewRequest(http.MethodPost, "/api/invites/1/revoke", nil)
	reqRev.Header.Set("Authorization", "Bearer "+adminTok)
	recRev := httptest.NewRecorder()
	h.ServeHTTP(recRev, reqRev)
	if recRev.Code != http.StatusOK || len(deletedUsers) != 1 || deletedUsers[0] != "emby_uid_xiangwei" {
		t.Fatalf("revoke should delete Emby user: code=%d deleted=%v body=%s", recRev.Code, deletedUsers, recRev.Body.String())
	}

	// 8. Expiry Reconciler cleans up an overdue invite automatically
	past := time.Now().Add(-2 * time.Hour)
	expInv := &model.EmbyInvite{
		CodeHash:   hashInviteCode("EXPI-REDC-ODE1-2345"),
		CodeTail:   "ODE1-2345",
		Status:     "active",
		EmbyUserID: "emby_uid_old",
		Username:   "olduser",
		ValidDays:  1,
		ExpiresAt:  &past,
	}
	_ = st.CreateEmbyInvite(expInv)
	cleaned := srv.ReconcileExpiredInvites(context.Background())
	if cleaned != 1 {
		t.Fatalf("expected 1 expired invite cleaned, got %d", cleaned)
	}
	reloaded, _ := st.GetEmbyInvite(expInv.ID)
	if reloaded.Status != "expired" {
		t.Fatalf("expected status=expired, got %s", reloaded.Status)
	}
}
