package organizer

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockResp(code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestNormalizeAndFetchPublicWords(t *testing.T) {
	// 1. GitHub blob -> raw normalization
	got := NormalizePublicWordsURL("https://github.com/example/media-words/blob/main/words.txt")
	want := "https://raw.githubusercontent.com/example/media-words/main/words.txt"
	if got != want {
		t.Fatalf("normalize mismatch: got=%q want=%q", got, want)
	}

	// 2. Empty URL returns built-in curated list
	body, cnt, src, err := FetchPublicWords(context.Background(), "", "")
	if err != nil || cnt < 20 || !strings.Contains(body, "海贼王 => tmdb=37854") || src != "内置词库" {
		t.Fatalf("builtin fetch failed: cnt=%d src=%q err=%v", cnt, src, err)
	}

	// 3. Remote plain-text endpoint via in-memory RoundTripper
	cliTxt := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return mockResp(200, "# comment\n测试片名A => tmdb=12345\n测试片名B => 标准名B\n"), nil
	})}
	body2, cnt2, _, err := fetchPublicWordsWithClient(context.Background(), cliTxt, "https://example.test/words.txt")
	if err != nil || cnt2 != 2 || !strings.Contains(body2, "tmdb=12345") {
		t.Fatalf("remote text fetch failed: cnt=%d err=%v body=%q", cnt2, err, body2)
	}

	// 4. Remote SkyStrm-style JSON endpoint
	cliJSON := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return mockResp(200, `{"code":0,"data":["甲 => 乙","丙 => tmdb=999"]}`), nil
	})}
	body3, cnt3, _, err := fetchPublicWordsWithClient(context.Background(), cliJSON, "https://example.test/api/words")
	if err != nil || cnt3 != 2 || !strings.Contains(body3, "丙 => tmdb=999") {
		t.Fatalf("remote json fetch failed: cnt=%d err=%v body=%q", cnt3, err, body3)
	}

	// 5. HTML page rejected cleanly
	cliHTML := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return mockResp(200, "<!DOCTYPE html><html><body>Not Found</body></html>"), nil
	})}
	if _, _, _, err := fetchPublicWordsWithClient(context.Background(), cliHTML, "https://example.test/page.html"); err == nil {
		t.Fatalf("expected HTML response to be rejected")
	}
}
