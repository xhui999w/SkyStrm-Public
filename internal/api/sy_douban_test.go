package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"skystrm/internal/organizer"
	"skystrm/internal/store"
)

func TestSYDoubanCatalogMatchesIMDbAndKeepsUnmatchedTitles(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/find/tt1234567" || r.URL.Query().Get("external_source") != "imdb_id" {
			t.Errorf("unexpected TMDB lookup: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"movie_results":[{"id":4321,"title":"海边","release_date":"2024-01-10","poster_path":"/coast.jpg"}]}`))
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
	sub := store.SYSubscription{Title: "海岸", Kind: "movie", Day: "2026-11-30"}
	if ok, err := st.SaveSYSubscription(context.Background(), &sub, &store.SYSubscriptionDetails{TMDBID: 4321}); err != nil || !ok {
		t.Fatalf("save subscription: %v", err)
	}

	calls := 0
	source := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != syDoubanSource+"/doulist/42" {
			t.Errorf("unexpected source URL: %s", r.URL)
		}
		body := `[{"douban_id":"9876543","title":"海岸","imdb_id":"tt1234567"},{"douban_id":"8345678","title":"夜航","imdb_id":null},{"douban_id":"9876543","title":"重复"}]`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	server := &Server{store: st, orgSvc: organizer.NewService(st, nil, nil), doubanCatalog: syDoubanCatalog{client: source}}
	request := func(query string) []syCatalogItem {
		t.Helper()
		w := httptest.NewRecorder()
		server.handleSYDoubanCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog/douban?view=list&"+query, nil))
		var response struct{ Items []syCatalogItem }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK {
			t.Fatalf("catalog returned %d: %s (%v)", w.Code, w.Body, err)
		}
		return response.Items
	}
	items := request("list=https%3A%2F%2Fwww.douban.com%2Fdoulist%2F42%2F")
	if len(items) != 2 || items[0].ID != 4321 || items[0].DoubanID != "9876543" || items[0].Title != "海岸" ||
		items[0].Poster != "https://image.tmdb.org/t/p/w342/coast.jpg" || items[0].SubscribedID != sub.ID || items[0].CanShare ||
		items[1].ID != 0 || items[1].DoubanID != "8345678" || items[1].SubscribedID != 0 {
		t.Fatalf("unexpected catalog: %+v", items)
	}
	if items := request("list=42&q=8345678"); len(items) != 1 || items[0].Title != "夜航" || calls != 1 {
		t.Fatalf("search should reuse source list: %+v, %d requests", items, calls)
	}
	w := httptest.NewRecorder()
	server.handleSYDoubanCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog/douban?view=list&list=https://example.com/doulist/42", nil))
	if w.Code != http.StatusBadRequest || calls != 1 {
		t.Fatalf("unexpected external list accepted: %d, %d requests", w.Code, calls)
	}
}

func TestSYDoubanRexxarChartsFiltersAndPosterProxy(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "rexxar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rexxar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/subject_collection/movie_real_time_hotest/items":
			_, _ = w.Write([]byte(`{"total":3,"subject_collection_items":[
				{"id":"101","title":"泥面人","type":"movie","year":"2026","card_subtitle":"2026 / 美国 / 科幻 恐怖 / 导演A","cover":{"url":"https://img2.doubanio.com/view/photo/m_ratio_poster/public/p1.jpg"},"rating":{"value":7.7}},
				{"id":"102","title":"欢迎来龙餐馆","type":"movie","year":"2026","card_subtitle":"2026 / 中国大陆 / 喜剧 剧情 / 导演B","pic":{"large":"https://img3.doubanio.com/view/photo/m_ratio_poster/public/p2.jpg"},"rating":{"value":8.6}},
				{"id":"103","title":"可能的爱","type":"movie","year":"2025","card_subtitle":"2025 / 韩国 / 爱情 剧情 / 导演C","cover_url":"https://img1.doubanio.com/view/photo/s_ratio_poster/public/p3.jpg","rating":{"value":8.2}}
			]}`))
		case "/subject_collection/tv_hot/items":
			_, _ = w.Write([]byte(`{"total":1,"subject_collection_items":[
				{"id":"201","title":"两京十五日","type":"tv","year":"2026","card_subtitle":"2026 / 中国大陆 / 剧情 古装","pic":{"normal":"https://img2.doubanio.com/view/photo/s_ratio_poster/public/p4.jpg"},"rating":{"value":0}}
			]}`))
		case "/tv/recommend":
			_, _ = w.Write([]byte(`{"total":500,"items":[
				{"id":"999","title":"忽略片单","type":"playlist"},
				{"id":"301","title":"生命树","type":"tv","year":"2026","card_subtitle":"2026 / 中国大陆 / 剧情 / 导演D","pic":{"large":"https://img2.doubanio.com/view/photo/m_ratio_poster/public/p5.jpg"},"rating":{"value":8.4}}
			]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer rexxar.Close()

	server := &Server{
		store: st,
		doubanCatalog: syDoubanCatalog{
			client:     rexxar.Client(),
			rexxarBase: rexxar.URL,
		},
	}

	// Default realtime movie chart sorted by score_desc
	w := httptest.NewRecorder()
	server.handleSYDoubanCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog/douban?view=chart&kind=movie&chart=realtime&sort=score_desc", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("realtime chart returned %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Name  string          `json:"name"`
		Items []syCatalogItem `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Items) != 3 || resp.Items[0].Title != "欢迎来龙餐馆" || resp.Items[0].Score != 8.6 || !strings.Contains(resp.Items[0].Poster, "doubanio.com") {
		t.Fatalf("unexpected sorted movie chart: %+v", resp.Items)
	}

	// Filter by 华语 + 喜剧
	w = httptest.NewRecorder()
	server.handleSYDoubanCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog/douban?view=chart&kind=movie&chart=realtime&region=%E5%8D%8E%E8%AF%AD&genre=%E5%96%9C%E5%89%A7", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("filtered chart returned %d", w.Code)
	}
	resp.Items = nil
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Items) != 1 || resp.Items[0].Title != "欢迎来龙餐馆" {
		t.Fatalf("expected 1 Chinese comedy, got %+v", resp.Items)
	}

	// TV chart
	w = httptest.NewRecorder()
	server.handleSYDoubanCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog/douban?view=chart&kind=tv&chart=hot", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("tv chart returned %d", w.Code)
	}
	resp.Items = nil
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Items) != 1 || resp.Items[0].Kind != "tv" || resp.Items[0].Title != "两京十五日" {
		t.Fatalf("unexpected tv chart: %+v", resp.Items)
	}

	// TV browse recommend (filters out playlist entries & returns 500-item total pages)
	w = httptest.NewRecorder()
	server.handleSYDoubanCatalog(w, httptest.NewRequest(http.MethodGet, "/api/sy/catalog/douban?view=browse&kind=tv&sort=hot", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("tv browse recommend returned %d: %s", w.Code, w.Body.String())
	}
	resp.Items = nil
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Items) != 1 || resp.Items[0].Title != "生命树" || resp.Items[0].Score != 8.4 {
		t.Fatalf("unexpected tv browse recommend: %+v", resp.Items)
	}

	// Poster proxy rejects non-doubanio hosts
	w = httptest.NewRecorder()
	server.handleSYDoubanPoster(w, httptest.NewRequest(http.MethodGet, "/api/sy/posters/douban?url=https://example.com/view/test.jpg", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-doubanio poster URL, got %d", w.Code)
	}
}
