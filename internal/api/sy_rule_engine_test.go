package api

import (
	"testing"

	"skystrm/internal/store"
)

func TestSYRuleEngineFilterAndRank(t *testing.T) {
	settings := store.SYSettings{
		DefaultRule:   "4K质量优先",
		SubPTSiteIDs:  []int64{1, 2},
		SubPTOnlyFree: false,
		Rules: []store.SYRule{
			{
				Name:           "4K质量优先",
				Resolutions:    []string{"2160p", "1080p"},
				Qualities:      []string{"remux", "dolby", "hdr", "zhsub"},
				OnlyFree:       true,
				MinSeeders:     2,
				MinSizeGB:      5,
				MaxSizeGB:      100,
				SourcePriority: "pt_first",
				SortOrder:      []string{"source", "quality", "free", "seeders"},
			},
		},
	}

	eff := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"})
	if !eff.HasRule || eff.Rule.Name != "4K质量优先" {
		t.Fatalf("expected default rule 4K质量优先, got %+v", eff)
	}
	if !eff.PTEnabled || !eff.OnlyFree {
		t.Fatalf("expected PT enabled and OnlyFree=true, got %+v", eff)
	}

	items := []syResource{
		{
			URL: "https://115cdn.com/s/abc", Provider: "115",
			Note: "沙丘2 2024 2160p HDR 中字",
		},
		{
			URL: "https://pt/not-free", Provider: "pt", PTSiteID: 1, PTPromo: "50%",
			PTSeeders: 50, PTSizeBytes: 30 << 30,
			Note: "Dune.Part.Two.2024.2160p.REMUX.DoVi.HDR.中字",
		},
		{
			URL: "https://pt/low-seed", Provider: "pt", PTSiteID: 1, PTPromo: "Free",
			PTSeeders: 1, PTSizeBytes: 30 << 30,
			Note: "Dune.Part.Two.2024.2160p.REMUX",
		},
		{
			URL: "https://pt/720p", Provider: "pt", PTSiteID: 1, PTPromo: "Free",
			PTSeeders: 30, PTSizeBytes: 10 << 30,
			Note: "Dune.Part.Two.2024.720p.WEB-DL",
		},
		{
			URL: "https://pt/1080p-free", Provider: "pt", PTSiteID: 1, PTPromo: "2xFree",
			PTSeeders: 25, PTSizeBytes: 15 << 30,
			Note: "Dune.Part.Two.2024.1080p.BluRay.中字",
		},
		{
			URL: "https://pt/4k-remux-free", Provider: "pt", PTSiteID: 2, PTPromo: "Free",
			PTSeeders: 18, PTSizeBytes: 60 << 30,
			Note: "Dune.Part.Two.2024.2160p.UHD.REMUX.Dolby.Vision.HDR10.中字",
		},
		{
			URL: "https://pt/disallowed-site", Provider: "pt", PTSiteID: 99, PTPromo: "2xFree",
			PTSeeders: 99, PTSizeBytes: 60 << 30,
			Note: "Dune.Part.Two.2024.2160p.REMUX.DoVi.中字",
		},
	}

	got := filterAndRankSYResources(items, eff, store.SYSubscriptionDetails{Provider: "115"})
	if len(got) != 3 {
		t.Fatalf("expected 3 filtered items, got %d: %+v", len(got), got)
	}
	if got[0].URL != "https://pt/4k-remux-free" {
		t.Fatalf("expected #1 to be 4k-remux-free, got %s", got[0].URL)
	}
	if got[1].URL != "https://pt/1080p-free" {
		t.Fatalf("expected #2 to be 1080p-free, got %s", got[1].URL)
	}
	if got[2].URL != "https://115cdn.com/s/abc" {
		t.Fatalf("expected #3 to be cloud 115 share, got %s", got[2].URL)
	}
}

func TestSYRuleEngineCloudFirstFallback(t *testing.T) {
	settings := store.SYSettings{
		SubPTSiteIDs:      []int64{1},
		SubSourcePriority: "cloud_first",
		SubPTOnlyFree:     true,
	}
	eff := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"})
	items := []syResource{
		{URL: "https://pt/free", Provider: "pt", PTSiteID: 1, PTPromo: "2xFree", PTSeeders: 40, Note: "生命树 2160p 杜比 中字"},
		{URL: "https://115cdn.com/s/cloud1", Provider: "115", Note: "生命树 2160p"},
	}
	got := filterAndRankSYResources(items, eff, store.SYSubscriptionDetails{Provider: "115"})
	if len(got) != 2 || got[0].URL != "https://115cdn.com/s/cloud1" {
		t.Fatalf("expected cloud link first in cloud_first mode, got %+v", got)
	}
}

func TestSYRuleEngineWorkbenchTiersAndWordBoundary(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }
	rule := store.SYRule{
		Name:            "质量优先",
		Enabled:         boolPtr(true),
		SourcePriority:  "cloud_first",
		Exclude:         "H&R, ISO, BDMV, TS, CAM",
		MinResolution:   "1080p",
		StrictTierMatch: true,
		TierItems: []store.SYPriorityTier{
			{Name: "已停用档", Enabled: boolPtr(false), Tokens: []string{"4K", "WEBDL"}},
			{Name: "4K·REMUX·音效顶配", Enabled: boolPtr(true), Tokens: []string{"4K", "REMUX", "TRUEHD", "ATMOS"}},
			{Name: "4K·HDR10+·DTSX", Enabled: boolPtr(true), Tokens: []string{"4K", "HDR10P", "DTSX"}},
			{Name: "4K·WEB-DL·60FPS", Enabled: boolPtr(true), Tokens: []string{"4K", "WEBDL", "60FPS", "!ISO"}},
			{Name: "1080P·兜底", Enabled: boolPtr(true), Tokens: []string{"1080P", "!AVI"}},
		},
	}
	if err := validateAndNormalizeSYRule(&rule); err != nil {
		t.Fatalf("validateAndNormalizeSYRule failed: %v", err)
	}
	if len(rule.PriorityTiers) != 4 {
		t.Fatalf("expected 4 active mirrored priority_tiers, got %d: %+v", len(rule.PriorityTiers), rule.PriorityTiers)
	}

	settings := store.SYSettings{
		DefaultRule: rule.Name,
		Rules:       []store.SYRule{rule},
	}
	eff := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"})

	items := []syResource{
		// Should NOT be killed by "ISO" or "TS" exclude (Episode contains iso, DTS-HD contains ts)
		{URL: "u1", Provider: "115", Note: "The.Last.of.Us.Episode.01.1080p.WEB-DL.DTS-HD.MA.mkv"},
		// Should be killed by global exclude ISO
		{URL: "u2", Provider: "115", Note: "Dune.2024.2160p.BluRay.ISO"},
		// Should be killed by MinResolution 1080p
		{URL: "u3", Provider: "115", Note: "Show.S01E01.720p.WEB-DL.H265"},
		// Should match Tier 4 (4K WEB-DL 60FPS) -> rank #3
		{URL: "u4", Provider: "115", Note: "凡人修仙传.S01E204.2160p.WEB-DL.H265.60fps-ADWeb"},
		// Should match Tier 2 (4K REMUX TrueHD Atmos) -> rank #1
		{URL: "u5", Provider: "115", Note: "Dune.2024.2160p.UHD.REMUX.TrueHD.Atmos-CHD"},
		// Should match Tier 3 (4K HDR10+ DTS:X) -> rank #2
		{URL: "u6", Provider: "115", Note: "Dune.2024.2160p.BluRay.HDR10+.DTS:X-Wiki"},
		// Should be rejected by StrictTierMatch (1080p AVI excluded by !AVI in tier 5)
		{URL: "u7", Provider: "115", Note: "Old.Movie.1080p.DivX.avi"},
	}

	kept, traces := evaluateSYResources(items, eff, store.SYSubscriptionDetails{Provider: "115"})
	if len(kept) != 4 {
		t.Fatalf("expected 4 kept items, got %d; traces=%+v", len(kept), traces)
	}
	if kept[0].URL != "u5" || kept[1].URL != "u6" || kept[2].URL != "u4" || kept[3].URL != "u1" {
		t.Fatalf("unexpected ranking order: %s, %s, %s, %s", kept[0].URL, kept[1].URL, kept[2].URL, kept[3].URL)
	}
	if traces[0].MatchedTierName != "4K·REMUX·音效顶配" || traces[0].MatchedTierIndex != 2 {
		t.Fatalf("expected trace[0] to match display tier #2 4K·REMUX·音效顶配, got %+v", traces[0])
	}

	// Verify disabled rule switch makes rule inactive
	rule.Enabled = boolPtr(false)
	effOff := resolveSYEffectiveStrategy(store.SYSettings{DefaultRule: rule.Name, Rules: []store.SYRule{rule}}, store.SYSubscriptionDetails{Provider: "115"})
	if effOff.HasRule || !effOff.RuleDisabled {
		t.Fatalf("expected disabled rule not to be active, got %+v", effOff)
	}

	// Verify new tokens & reserved music tokens
	if !syMatchMPToken("Movie.DTS-HD.MA.5.1.mkv", true, "DTSHDMA") {
		t.Fatal("expected DTSHDMA to match")
	}
	if !syMatchMPToken("Album.24bit.96kHz.FLAC", true, "HIRES") || !syMatchMPToken("Album.24bit.96kHz.FLAC", true, "LOSSLESS") {
		t.Fatal("expected reserved music tokens HIRES/LOSSLESS to match")
	}
}

func TestSYRuleEngineMovieTVDefaultsAndFineScoring(t *testing.T) {
	settings := store.SYSettings{
		DefaultRule:      "通用兜底",
		MovieDefaultRule: "电影 · 质量优先",
		TVDefaultRule:    "剧集 · 追更优先",
		Rules: []store.SYRule{
			{Name: "电影 · 质量优先", TierItems: []store.SYPriorityTier{{Name: "4K REMUX", Tokens: []string{"4K", "REMUX"}}}},
			{Name: "剧集 · 追更优先", TierItems: []store.SYPriorityTier{{Name: "4K WEB-DL", Tokens: []string{"4K", "WEBDL"}}}},
			{Name: "通用兜底", TierItems: []store.SYPriorityTier{{Name: "1080P", Tokens: []string{"1080P"}}}},
		},
	}

	effMovie := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"}, "movie")
	if !effMovie.HasRule || effMovie.Rule.Name != "电影 · 质量优先" {
		t.Fatalf("expected movie default rule, got %+v", effMovie.Rule)
	}
	effTV := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"}, "tv")
	if !effTV.HasRule || effTV.Rule.Name != "剧集 · 追更优先" {
		t.Fatalf("expected tv default rule, got %+v", effTV.Rule)
	}
	effFallback := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"})
	if !effFallback.HasRule || effFallback.Rule.Name != "通用兜底" {
		t.Fatalf("expected generic default rule fallback, got %+v", effFallback.Rule)
	}

	// Intra-tier fine-grained scoring check:
	// Both match tier 1 (4K REMUX), so fine score must decide:
	// - 特效字幕 > 普通中字
	// - DV+HDR10 > 纯 DV > HDR10
	// - TrueHD 7.1 Atmos + 10bit + PROPER + MKV > plain AAC 2.0
	items := []syResource{
		{URL: "plain", Provider: "115", Note: "Dune.2024.2160p.REMUX.HDR.AAC.2.0.mp4"},
		{URL: "mid", Provider: "115", Note: "Dune.2024.2160p.REMUX.DV.DTS-HD.MA.5.1.10bit.中字.mkv"},
		{URL: "top", Provider: "115", Note: "Dune.2024.2160p.REMUX.PROPER.DV.HDR10.TrueHD.7.1.Atmos.10bit.特效字幕.mkv"},
	}
	kept, traces := evaluateSYResources(items, effMovie, store.SYSubscriptionDetails{Provider: "115"})
	if len(kept) != 3 || kept[0].URL != "top" || kept[1].URL != "mid" || kept[2].URL != "plain" {
		t.Fatalf("unexpected fine-scoring order: %+v (traces=%+v)", kept, traces)
	}
	if traces[0].FineScore <= traces[1].FineScore || traces[1].FineScore <= traces[2].FineScore {
		t.Fatalf("expected strictly descending fine scores, got %d, %d, %d", traces[0].FineScore, traces[1].FineScore, traces[2].FineScore)
	}
}

func TestSYRuleEngineDimensionMatrixPK(t *testing.T) {
	movieRule := store.SYRule{
		Name:           "电影质量优先",
		RuleMode:       "matrix",
		SourcePriority: "cloud_first",
		DimensionRanks: []store.SYDimensionRank{
			{Key: "resolution", Name: "分辨率", Order: []string{"4K", "1080P"}, Excluded: []string{"720P"}},
			{Key: "source_quality", Name: "视频质量", Order: []string{"REMUX", "BLU", "BLURAY", "WEBDL", "WEBRIP", "HDTV"}},
			{Key: "subtitle", Name: "字幕", Order: []string{"SPECSUB", "CNSUB", "ENGSUB", "NOSUB"}},
			{Key: "visual", Name: "画面效果", Order: []string{"DV_HDR10", "DOLBY|HDR10P", "HDR", "SDR"}},
			{Key: "audio_object", Name: "音效", Order: []string{"ATMOS", "DTSX", "PLAIN_AUDIO"}},
			{Key: "audio_codec", Name: "音质", Order: []string{"TRUEHD|DTSHDMA|LPCM", "DDP", "DTS", "AC3", "AAC"}},
			{Key: "channels", Name: "声道", Order: []string{"CH71", "CH51", "CH20"}},
			{Key: "revision", Name: "修正版本", Order: []string{"PROPER", "NORMAL_VER"}},
		},
	}
	if err := validateAndNormalizeSYRule(&movieRule); err != nil {
		t.Fatalf("validate failed: %v", err)
	}
	settings := store.SYSettings{
		MovieDefaultRule: movieRule.Name,
		Rules:            []store.SYRule{movieRule},
	}
	eff := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"}, "movie")

	items := []syResource{
		// Excluded by dimension 1 (720P)
		{URL: "drop720", Provider: "115", Note: "Dune.2024.720p.BluRay.特效字幕.mkv"},
		// 4K WEB-DL (loses to 4K REMUX on dim 2)
		{URL: "webdl", Provider: "115", Note: "Dune.2024.2160p.WEB-DL.DV.HDR10.Atmos.特效字幕.mkv"},
		// 4K REMUX + 普通中字 (loses to 特效字幕 on dim 3)
		{URL: "remux_zh", Provider: "115", Note: "Dune.2024.2160p.REMUX.DV.HDR10.Atmos.TrueHD.7.1.中字.mkv"},
		// 4K REMUX + 特效字幕 + DV+HDR10 + Atmos + TrueHD 7.1 (normal version)
		{URL: "remux_spec_norm", Provider: "115", Note: "Dune.2024.2160p.REMUX.DV.HDR10.Atmos.TrueHD.7.1.特效字幕.mkv"},
		// 4K REMUX + 特效字幕 + DV+HDR10 + Atmos + TrueHD 7.1 + PROPER (wins on dim 8!)
		{URL: "remux_spec_proper", Provider: "115", Note: "Dune.2024.2160p.REMUX.PROPER.DV.HDR10.Atmos.TrueHD.7.1.特效字幕.mkv"},
	}
	kept, traces := evaluateSYResources(items, eff, store.SYSubscriptionDetails{Provider: "115"})
	if len(kept) != 4 {
		t.Fatalf("expected 4 kept items (720p excluded), got %d; traces=%+v", len(kept), traces)
	}
	want := []string{"remux_spec_proper", "remux_spec_norm", "remux_zh", "webdl"}
	for i, w := range want {
		if kept[i].URL != w {
			t.Fatalf("rank #%d: want %s, got %s (traces=%+v)", i+1, w, kept[i].URL, traces)
		}
	}
	if traces[0].MatchedSummary == "" {
		t.Fatalf("expected non-empty MatchedSummary for matrix trace, got %+v", traces[0])
	}
}

func TestSYRuleEngineQualityFirstCloudPriorityAndPTGuardrails(t *testing.T) {
	movieRule := store.SYRule{
		Name:     "电影 · 质量优先",
		RuleMode: "matrix",
		DimensionRanks: []store.SYDimensionRank{
			{Key: "resolution", Name: "分辨率", Order: []string{"4K", "1080P"}},
			{Key: "source_quality", Name: "视频质量", Order: []string{"REMUX", "WEBDL"}},
		},
	}
	settings := store.SYSettings{
		MovieDefaultRule:    movieRule.Name,
		SubSourcePriority:   "quality_first",
		SubCloudPriority:    []string{"pansou", "tg"},
		SubPTSiteIDs:        []int64{10, 20, 30},
		SubPTOnlyFree:       true,
		SubPTMinFreeHours:   6,
		SubPTNonFreeSiteIDs: []int64{10, 20},
		Rules:               []store.SYRule{movieRule},
	}
	eff := resolveSYEffectiveStrategy(settings, store.SYSubscriptionDetails{Provider: "115"}, "movie")

	// Verify strict > 6h boundary
	if syIsPTValidFree("Free", "6小时", "", 6) {
		t.Fatal("exact 6h must NOT qualify when minHours=6")
	}
	if syIsPTValidFree("Free", "", "", 6) {
		t.Fatal("unknown free remain must NOT qualify when minHours=6")
	}
	if !syIsPTValidFree("Free", "6小时10分", "", 6) {
		t.Fatal("6h10m must qualify when minHours=6")
	}
	if !syIsPTValidFree("Free", "永久", "", 6) {
		t.Fatal("永久 free must qualify when minHours=6")
	}

	items := []syResource{
		{URL: "cloud_1080", Provider: "115", Source: "pansou", Unlocked: true, Note: "Dune.2024.1080p.WEB-DL"},
		{URL: "cloud_4k_tg", Provider: "115", Source: "tg:chan1", Unlocked: true, Note: "Dune.2024.2160p.REMUX"},
		{URL: "cloud_4k_pansou", Provider: "115", Source: "pansou", Unlocked: true, Note: "Dune.2024.2160p.REMUX"},
		{URL: "pt_free_4k", Provider: "pt", PTSiteID: 30, PTPromo: "Free", PTPromoRemain: "1天2小时", PTSeeders: 20, Note: "Dune.2024.2160p.REMUX"},
		{URL: "pt_short_free_other", Provider: "pt", PTSiteID: 30, PTPromo: "Free", PTPromoRemain: "5小时", PTSeeders: 50, Note: "Dune.2024.2160p.REMUX"},
		{URL: "pt_nonfree_site20", Provider: "pt", PTSiteID: 20, PTPromo: "", PTSeeders: 50, Note: "Dune.2024.2160p.REMUX"},
		{URL: "pt_nonfree_site10", Provider: "pt", PTSiteID: 10, PTPromo: "", PTSeeders: 10, Note: "Dune.2024.2160p.REMUX"},
	}

	kept, traces := evaluateSYResources(items, eff, store.SYSubscriptionDetails{Provider: "115"})
	if len(kept) != 6 {
		t.Fatalf("expected 6 kept items (site 30 short-free rejected), got %d; traces=%+v", len(kept), traces)
	}
	want := []string{
		"cloud_4k_pansou",
		"cloud_4k_tg",
		"pt_free_4k",
		"pt_nonfree_site10",
		"pt_nonfree_site20",
		"cloud_1080",
	}
	for i, w := range want {
		if kept[i].URL != w {
			t.Fatalf("rank #%d: want %s, got %s (kept=%+v)", i+1, w, kept[i].URL, kept)
		}
	}
}
