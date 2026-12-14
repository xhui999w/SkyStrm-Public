package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"skystrm/internal/model"
	"skystrm/internal/store"
)

func TestSYEmbyLibraryMatchingRules(t *testing.T) {
	// Movie exact title + year match (Douban without TMDB ID)
	if !syEmbyItemMatches(
		syCatalogItem{Kind: "movie", Title: "欢迎来龙餐馆", Date: "2026"},
		syEmbySearchItem{Name: "欢迎来龙餐馆", Type: "Movie", ProductionYear: 2026, ProviderIds: map[string]string{"Tmdb": "1391021"}},
		false,
	) {
		t.Fatal("expected 欢迎来龙餐馆 to match")
	}

	// Movie remake with far year should not false-match
	if syEmbyItemMatches(
		syCatalogItem{Kind: "movie", Title: "沙丘", Date: "2021-10-22"},
		syEmbySearchItem{Name: "沙丘", Type: "Movie", ProductionYear: 1984},
		false,
	) {
		t.Fatal("expected 1984 remake not to match 2021 movie")
	}

	// TV Season 2 on Douban (2024) should match Series in Reel (2019)
	if !syEmbyItemMatches(
		syCatalogItem{Kind: "tv", Title: "庆余年 第二季", Date: "2024"},
		syEmbySearchItem{Name: "庆余年", Type: "Series", ProductionYear: 2019, ProviderIds: map[string]string{"Tmdb": "95725"}},
		true,
	) {
		t.Fatal("expected TV season 2 to match parent Series in Reel")
	}

	// TMDB ID mismatch must be rejected even if title matches
	if syEmbyItemMatches(
		syCatalogItem{ID: 999999, Kind: "movie", Title: "重名电影", Date: "2024"},
		syEmbySearchItem{Name: "重名电影", Type: "Movie", ProductionYear: 2024, ProviderIds: map[string]string{"Tmdb": "123456"}},
		false,
	) {
		t.Fatal("expected mismatched TMDB ID not to match")
	}

	// TMDB ID match succeeds even if localized title differs
	if !syEmbyItemMatches(
		syCatalogItem{ID: 1391021, Kind: "movie", Title: "龙餐馆", Date: "2026"},
		syEmbySearchItem{Name: "欢迎来龙餐馆", Type: "Movie", ProductionYear: 2026, ProviderIds: map[string]string{"Tmdb": "1391021"}},
		false,
	) {
		t.Fatal("expected exact TMDB ID match to succeed")
	}

	// Pinyin initial prefix in Reel folder-derived title (e.g. "X-小城良方") should match Douban item "小城良方"
	if !syEmbyItemMatches(
		syCatalogItem{Kind: "tv", Title: "小城良方", Date: "2026"},
		syEmbySearchItem{Name: "X-小城良方", Type: "Series", ProductionYear: 2026, ProviderIds: map[string]string{"Tmdb": "285625"}},
		false,
	) {
		t.Fatal("expected X-小城良方 to match 小城良方")
	}

	// Repeated-letter pinyin prefix like "A-A计划" should match "A计划"
	if !syEmbyItemMatches(
		syCatalogItem{Kind: "movie", Title: "A计划", Date: "1983"},
		syEmbySearchItem{Name: "A-A计划", Type: "Movie", ProductionYear: 1983, ProviderIds: map[string]string{"Tmdb": "21519"}},
		false,
	) {
		t.Fatal("expected A-A计划 to match A计划")
	}

	// Unscraped folder name with pinyin prefix + year + tmdb tag should match
	if !syEmbyItemMatches(
		syCatalogItem{Kind: "tv", Title: "小城良方", Date: "2026"},
		syEmbySearchItem{Name: "X-小城良方-2026-[tmdb=285625]", Type: "Series", ProductionYear: 2026},
		false,
	) {
		t.Fatal("expected folder-style name X-小城良方-2026-[tmdb=285625] to match 小城良方")
	}

	// Real English hyphenated title "X-Men" must NOT falsely match "Men"
	if syEmbyItemMatches(
		syCatalogItem{Kind: "movie", Title: "Men", Date: "2000"},
		syEmbySearchItem{Name: "X-Men", Type: "Movie", ProductionYear: 2000},
		false,
	) {
		t.Fatal("expected X-Men not to falsely match Men")
	}
}

func TestEnrichSYCatalogUsesReelAndCaches(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "reel-lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var hits atomic.Int32
	reel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Items" || r.URL.Query().Get("api_key") != "secret-key" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		term := r.URL.Query().Get("SearchTerm")
		typ := r.URL.Query().Get("IncludeItemTypes")
		var items []syEmbySearchItem
		switch {
		case typ == "Movie" && term == "欢迎来龙餐馆":
			items = []syEmbySearchItem{{
				ID: "m1", Name: "欢迎来龙餐馆", Type: "Movie", ProductionYear: 2026,
				ProviderIds: map[string]string{"Tmdb": "1391021"},
			}}
		case typ == "Series" && term == "庆余年":
			items = []syEmbySearchItem{{
				ID: "s1", Name: "庆余年", Type: "Series", ProductionYear: 2019,
				ProviderIds: map[string]string{"Tmdb": "95725"},
			}}
		case typ == "Movie" && term == "Interstellar":
			items = []syEmbySearchItem{{
				ID: "m2", Name: "星际穿越", OriginalTitle: "Interstellar", Type: "Movie", ProductionYear: 2014,
				ProviderIds: map[string]string{"Tmdb": "157336"},
			}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": items, "TotalRecordCount": len(items)})
	}))
	defer reel.Close()

	if err := st.SaveProxyConfig(&model.ProxyConfig{
		UpstreamURL: reel.URL,
		APIKey:      "secret-key",
	}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{store: st, embyClient: reel.Client()}
	input := []syCatalogItem{
		{DoubanID: "1", Kind: "movie", Title: "欢迎来龙餐馆", Date: "2026"},
		{DoubanID: "2", Kind: "tv", Title: "庆余年 第二季", Date: "2024"},
		{ID: 157336, Kind: "movie", Title: "星际效应", OriginalTitle: "Interstellar", Date: "2014-11-05"},
		{DoubanID: "3", Kind: "movie", Title: "完全未入库的片", Date: "2025"},
	}

	enriched, err := srv.enrichSYCatalog(context.Background(), append([]syCatalogItem(nil), input...), "")
	if err != nil {
		t.Fatalf("enrichSYCatalog: %v", err)
	}
	if len(enriched) != 4 {
		t.Fatalf("expected 4 items, got %d", len(enriched))
	}
	if !enriched[0].InLibrary || !enriched[1].InLibrary || !enriched[2].InLibrary || enriched[3].InLibrary {
		t.Fatalf("unexpected InLibrary flags: %+v", enriched)
	}
	firstCalls := hits.Load()
	if firstCalls == 0 {
		t.Fatal("expected Reel HTTP queries on cold cache")
	}

	// Second call with status=in should hit memory cache with zero new Reel requests
	inOnly, err := srv.enrichSYCatalog(context.Background(), append([]syCatalogItem(nil), input...), "in")
	if err != nil {
		t.Fatalf("enrichSYCatalog(in): %v", err)
	}
	if len(inOnly) != 3 {
		t.Fatalf("expected 3 in-library items, got %d", len(inOnly))
	}
	if hits.Load() != firstCalls {
		t.Fatalf("expected cache hit with 0 new requests, got %d -> %d", firstCalls, hits.Load())
	}

	// Clearing cache should trigger fresh lookup
	srv.embyLibCache.Clear()
	_, err = srv.enrichSYCatalog(context.Background(), append([]syCatalogItem(nil), input[:1]...), "")
	if err != nil {
		t.Fatalf("enrichSYCatalog after clear: %v", err)
	}
	if hits.Load() <= firstCalls {
		t.Fatalf("expected fresh Reel query after cache clear")
	}
}
