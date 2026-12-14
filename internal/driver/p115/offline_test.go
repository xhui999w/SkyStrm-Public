package p115

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skystrm/internal/model"
)

func TestAddOfflineTaskViaCookie(t *testing.T) {
	var gotSignReq bool
	var gotEndpoint string
	var gotForm map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ct") == "offline" && r.URL.Query().Get("ac") == "space" {
			gotSignReq = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"state":true,"sign":"sig_abc123","time":1796579100}`))
			return
		}
		if r.URL.Path == "/web/lixian/" {
			gotEndpoint = r.URL.RawQuery
			_ = r.ParseForm()
			gotForm = map[string]string{
				"url":        r.Form.Get("url"),
				"wp_path_id": r.Form.Get("wp_path_id"),
				"uid":        r.Form.Get("uid"),
				"sign":       r.Form.Get("sign"),
				"time":       r.Form.Get("time"),
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"state":true,"info_hash":"23b224068cad70e0fdc21834cc27d2"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	prevBase := lixianBase
	lixianBase = srv.URL
	defer func() { lixianBase = prevBase }()

	cli := NewClient(&model.Account{
		ID:           1,
		Mode:         model.DriverModeHybrid,
		Cookie:       "UID=9876543_A1_1700000; CID=abc; SEID=def;",
		RateLimitQPS: 10,
	}, nil)
	cli.http = srv.Client()

	magnet := "magnet:?xt=urn:btih:23b224068cad70e0fdc21834cc27d21111111111"
	if err := cli.AddOfflineTask(context.Background(), []string{magnet}, "3312862217285882113"); err != nil {
		t.Fatalf("AddOfflineTask via cookie failed: %v", err)
	}
	if !gotSignReq {
		t.Fatal("expected offline sign request")
	}
	if !strings.Contains(gotEndpoint, "ac=add_task_url") {
		t.Fatalf("expected add_task_url endpoint, got %s", gotEndpoint)
	}
	if gotForm["url"] != magnet || gotForm["wp_path_id"] != "3312862217285882113" || gotForm["uid"] != "9876543" || gotForm["sign"] != "sig_abc123" || gotForm["time"] != "1796579100" {
		t.Fatalf("unexpected form submitted: %+v", gotForm)
	}
}

func TestAddOfflineTaskViaCookieAlreadyExistsAndError(t *testing.T) {
	mode := "exists"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("ac") == "space" {
			_, _ = w.Write([]byte(`{"state":true,"sign":"sig_ok","time":"1796579101"}`))
			return
		}
		if mode == "exists" {
			_, _ = w.Write([]byte(`{"state":false,"errcode":10008,"error_msg":"任务已存在"}`))
			return
		}
		_, _ = w.Write([]byte(`{"state":false,"errcode":10004,"error_msg":"链接格式错误"}`))
	}))
	defer srv.Close()

	prevBase := lixianBase
	lixianBase = srv.URL
	defer func() { lixianBase = prevBase }()

	cli := NewClient(&model.Account{
		ID:           1,
		Mode:         model.DriverModeCookie,
		Cookie:       "UID=12345_A1_1; CID=a; SEID=b;",
		RateLimitQPS: 10,
	}, nil)
	cli.http = srv.Client()

	if err := cli.AddOfflineTask(context.Background(), []string{"magnet:?xt=urn:btih:1111"}, "0"); err != nil {
		t.Fatalf("expected errcode 10008 to be treated as success, got: %v", err)
	}

	mode = "err"
	err := cli.AddOfflineTask(context.Background(), []string{"magnet:?xt=urn:btih:bad"}, "0")
	if err == nil || !strings.Contains(err.Error(), "链接格式错误") {
		t.Fatalf("expected real 115 error_msg surfaced, got: %v", err)
	}
}
