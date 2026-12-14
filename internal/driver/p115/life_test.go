package p115

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"skystrm/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonHTTPResp(status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestListLifeEventsPrimaryParsingChronologicalAndFallback(t *testing.T) {
	origApp, origWeb := lifeBehaviorAppURL, lifeBehaviorWebURL
	lifeBehaviorAppURL = "https://mock.proapi.test/android/behavior/detail"
	lifeBehaviorWebURL = "https://mock.webapi.test/behavior/detail"
	defer func() {
		lifeBehaviorAppURL = origApp
		lifeBehaviorWebURL = origWeb
	}()

	cli := NewClient(&model.Account{
		Mode:   model.DriverModeHybrid,
		Cookie: "UID=1_A1_1; CID=abc; SEID=def;",
	}, nil)
	cli.http = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonHTTPResp(http.StatusOK, "application/json", `{
				"state": true,
				"data": {
					"list": [
						{
							"id": "ev3",
							"type": 24,
							"file_id": 3572231145959459999,
							"parent_id": "3572231145959458679",
							"pick_code": "pc_new",
							"file_name": "The.Boy.and.the.Heron.2023.mkv",
							"file_size": "2147483648",
							"file_category": "1",
							"update_time": 1795860300
						},
						{
							"id": "ev2",
							"type": "6",
							"file_id": "3572231145959459999",
							"parent_id": 3572231145959458679,
							"pick_code": "pc_new",
							"file_name": "movie.mkv",
							"file_size": 2147483648,
							"file_category": 1,
							"create_time": "1795860200"
						},
						{
							"id": "ev1",
							"type": 17,
							"file_id": "3572231145959458679",
							"parent_id": "3572151401192621601",
							"file_name": "外语电影",
							"file_category": 0,
							"update_time": 1795860100
						},
						{
							"id": "ev0_old",
							"type": 2,
							"file_id": "111",
							"parent_id": "3572151401192621601",
							"file_name": "old.mkv",
							"file_category": 1,
							"update_time": 1795860000
						}
					]
				}
			}`), nil
		}),
	}

	events, cursor, err := cli.ListLifeEvents(context.Background(), 1795860000)
	if err != nil {
		t.Fatalf("ListLifeEvents failed: %v", err)
	}
	if cursor != 1795860300 {
		t.Fatalf("expected cursor 1795860300, got %d", cursor)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events after since cutoff, got %d: %+v", len(events), events)
	}
	// Must be reversed to chronological order (oldest -> newest)
	if events[0].ID != "ev1" || events[0].Type != EventAdd || !events[0].IsDir {
		t.Fatalf("expected first event ev1 mkdir, got %+v", events[0])
	}
	if events[1].ID != "ev2" || events[1].Type != EventMove || events[1].ParentID != "3572231145959458679" {
		t.Fatalf("expected second event ev2 move with intact 64-bit parent_id, got %+v", events[1])
	}
	if events[2].ID != "ev3" || events[2].Type != EventRename || events[2].FileID != "3572231145959459999" || events[2].Size != 2147483648 {
		t.Fatalf("expected third event ev3 rename with intact 64-bit file_id & string size, got %+v", events[2])
	}
}

func TestListLifeEventsFallbackOnNonJSONAndEmptyArrayData(t *testing.T) {
	origApp, origWeb := lifeBehaviorAppURL, lifeBehaviorWebURL
	lifeBehaviorAppURL = "https://mock.proapi.test/android/behavior/detail"
	lifeBehaviorWebURL = "https://mock.webapi.test/behavior/detail"
	defer func() {
		lifeBehaviorAppURL = origApp
		lifeBehaviorWebURL = origWeb
	}()

	cli := NewClient(&model.Account{
		Mode:   model.DriverModeCookie,
		Cookie: "UID=1_A1_1; CID=abc; SEID=def;",
	}, nil)
	cli.http = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Host, "proapi") {
				return jsonHTTPResp(http.StatusOK, "text/html", "Page not found"), nil
			}
			return jsonHTTPResp(http.StatusOK, "application/json", `{"state":true,"data":[]}`), nil
		}),
	}

	events, cursor, err := cli.ListLifeEvents(context.Background(), 1795860000)
	if err != nil {
		t.Fatalf("expected fallback to succeed on empty array data, got err: %v", err)
	}
	if len(events) != 0 || cursor != 1795860000 {
		t.Fatalf("expected 0 events and unchanged cursor, got %d / %d", len(events), cursor)
	}
}
