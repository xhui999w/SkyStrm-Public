package organizer

import (
	"context"
	"path/filepath"
	"testing"

	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
)

func TestParseAndRender(t *testing.T) {
	m1 := ParseMediaFilename("Inception.2010.2160p.BluRay.x265.HDR.mkv")
	if m1.MediaType != "movie" || m1.Title != "Inception" || m1.Year != "2010" || m1.Resolution != "2160P" {
		t.Fatalf("unexpected movie parse: %+v", m1)
	}
	gotM := RenderTemplate("{title} ({year})/{title} ({year}){ext}", m1)
	if gotM != "Inception (2010)/Inception (2010).mkv" {
		t.Fatalf("unexpected movie template: %s", gotM)
	}

	m2 := ParseMediaFilename("三体.2023.S01E05.1080p.WEB-DL.mp4")
	if m2.MediaType != "tv" || m2.Title != "三体" || m2.Year != "2023" || m2.Season != 1 || m2.Episode != 5 {
		t.Fatalf("unexpected tv parse: %+v", m2)
	}
	gotTV := RenderTemplate("{title} ({year})/Season {season2}/{title} - S{season2}E{episode2}{ext}", m2)
	if gotTV != "三体 (2023)/Season 01/三体 - S01E05.mp4" {
		t.Fatalf("unexpected tv template: %s", gotTV)
	}
}

func TestAdvancedTemplateAndExtraction(t *testing.T) {
	file := "钢铁侠.2008.2160p.UHD.BluRay.x265.10bit.HDR.TrueHD.7.1-TnT.mkv"
	vars, forcedID, mt := ExtractRichVars(file, "钢铁侠 => tmdb=1726", "", "WiKi")
	if mt != "movie" || forcedID != 1726 {
		t.Fatalf("expected movie + forced tmdb 1726, got mt=%s id=%d", mt, forcedID)
	}
	if vars["first_letter"] != "G" || vars["resource_pix"] != "2160p" || vars["resource_type"] != "BluRay" || vars["resource_team"] != "TnT" {
		t.Fatalf("unexpected rich vars: %+v", vars)
	}

	dirRule := "{first_letter}-{title}-{year}-[tmdb={tmdb_id}]"
	if got := RenderAdvancedTemplate(dirRule, vars); got != "G-钢铁侠-2008-[tmdb=1726]" {
		t.Fatalf("dir render = %q", got)
	}

	fileRule := "{title}.{year}<.{resource_pix}><.{fps}><.{resource_type}><.{resource_effect}><-{resource_team}>"
	if got := RenderAdvancedTemplate(fileRule, vars); got != "钢铁侠.2008.2160p.BluRay.HDR-TnT" {
		t.Fatalf("file render = %q", got)
	}

	// Test ternary, string methods, named blocks, and [[ ]] escaping
	vars["resource_pix"] = "4k"
	vars["resource_effect"] = "DV.HDR"
	vars["season_num"] = "1"
	if got := RenderAdvancedTemplate("Season {season_num:02d}", vars); got != "Season 01" {
		t.Fatalf("season pad = %q", got)
	}
	if got := RenderAdvancedTemplate("{'2160p' if resource_pix=='4k' else resource_pix} {resource_effect.replace('.', ' ')} {resource_effect.lower()} [[tag]]", vars); got != "2160p DV HDR dv.hdr {tag}" {
		t.Fatalf("advanced expr = %q", got)
	}
	if got := RenderAdvancedTemplate("<?{{tag}}{resource_pix}>{title}-{tag}", vars); got != "钢铁侠-4k" {
		t.Fatalf("silent named block = %q", got)
	}
}

func TestYAMLPolicies(t *testing.T) {
	catPol, err := ParseCategoryPolicy(store.DefaultCategoryYAML)
	if err != nil {
		t.Fatal(err)
	}
	mAnime := catPol.Match("movie", []string{"16"}, []string{"JP"}, "ja")
	if mAnime == nil || mAnime.Name != "动画电影" {
		t.Fatalf("expected 动画电影, got %+v", mAnime)
	}
	tvJP := catPol.Match("tv", []string{"16"}, []string{"JP"}, "ja")
	if tvJP == nil || tvJP.Name != "日番" {
		t.Fatalf("expected 日番, got %+v", tvJP)
	}
	tvCN := catPol.Match("tv", []string{"18"}, []string{"CN"}, "zh")
	if tvCN == nil || tvCN.Name != "国产剧" {
		t.Fatalf("expected 国产剧, got %+v", tvCN)
	}

	washPol, err := ParseWashPolicy(store.DefaultWashYAML)
	if err != nil {
		t.Fatal(err)
	}
	act, _, _ := washPol.Evaluate("movie",
		map[string]string{"resource_pix": "2160p", "resource_type": "Remux", "resource_effect": "DV.HDR"},
		map[string]string{"resource_pix": "1080p", "resource_type": "WEB-DL"},
	)
	if act != "replace" {
		t.Fatalf("expected replace when 2160p Remux DV beats 1080p WEB-DL, got %s", act)
	}
	act2, _, _ := washPol.Evaluate("movie",
		map[string]string{"resource_pix": "1080p", "resource_type": "WEB-DL"},
		map[string]string{"resource_pix": "2160p", "resource_type": "Remux", "resource_effect": "DV"},
	)
	if act2 != "skip" {
		t.Fatalf("expected skip when lower quality arrives, got %s", act2)
	}
}

func TestDebugFilename(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "org.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := NewService(st, nil, logger.NewHub(50))
	cfg := store.DefaultOrganizeConfig()
	cfg.CustomWords = "钢铁侠 => tmdb=1726"

	res, err := svc.DebugFilename(context.Background(), "钢铁侠.2008.2160p.UHD.BluRay.x265.10bit.HDR.TrueHD.7.1-TnT.mkv", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.RenderedDir != "G-钢铁侠-2008-[tmdb=1726]" {
		t.Fatalf("unexpected rendered dir: %s", res.RenderedDir)
	}

	// Test missing year & TMDB ID never produces broken "--[tmdb=]" folder name
	resNoTMDB, err := svc.DebugFilename(context.Background(), "The.Boy.and.the.Heron.CAM.mkv", store.DefaultOrganizeConfig())
	if err != nil {
		t.Fatal(err)
	}
	if resNoTMDB.RenderedDir != "T-The Boy and the Heron" {
		t.Fatalf("expected clean dir without empty --[tmdb=], got %q", resNoTMDB.RenderedDir)
	}
	// Legacy template without <...> wrappers must also be sanitized cleanly
	legacyCfg := store.DefaultOrganizeConfig()
	legacyCfg.MovieDirRule = "{first_letter}-{title}-{year}-[tmdb={tmdb_id}]"
	resLegacy, err := svc.DebugFilename(context.Background(), "The.Boy.and.the.Heron.CAM.mkv", legacyCfg)
	if err != nil {
		t.Fatal(err)
	}
	if resLegacy.RenderedDir != "T-The Boy and the Heron" {
		t.Fatalf("expected legacy template sanitized cleanly, got %q", resLegacy.RenderedDir)
	}
	if !isTMDBBearerToken("eyJhbGciOiJIUzI1NiJ9.payload.sig") || isTMDBBearerToken("1234567890abcdef1234567890abcdef") {
		t.Fatalf("unexpected isTMDBBearerToken classification")
	}

	// Test custom enabled TMDB info cache override (custom title + category genre_ids)
	_ = st.SaveOrganizeCache(&model.OrganizeCache{
		MediaType: "movie",
		TMDBID:    568442,
		Title:     "Super Simple Songs - Red Yellow Green Blue",
		Year:      "2018",
		GenreIDs:  "16",
		Enabled:   true,
	})
	cfg.CustomWords = "Red Yellow => tmdb=568442"
	res2, err := svc.DebugFilename(context.Background(), "Red.Yellow.1080p.mkv", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Vars["title"] != "Super Simple Songs - Red Yellow Green Blue" || res2.CategoryName != "动画电影" {
		t.Fatalf("expected custom cache override, got title=%q cat=%q", res2.Vars["title"], res2.CategoryName)
	}
}
