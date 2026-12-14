package syncengine

import (
	"testing"

	"skystrm/internal/model"
)

func TestBuildCoreSTRMURLAndEmbyPathTransform(t *testing.T) {
	cfg := &model.CoreConfig{
		STRMBaseURL: "http://192.168.1.100:9527",
		STRMFormat:  "pick_code_name",
		STRMKeepExt: true,
	}
	got := BuildCoreSTRMURL(cfg, "", "abchrb6gnrw0hhh80", "钢铁侠.2008.1080p.BluRay.X264.DTS-TnT.mkv")
	want := "http://192.168.1.100:9527/d/abchrb6gnrw0hhh80.mkv?/%E9%92%A2%E9%93%81%E4%BE%A0.2008.1080p.BluRay.X264.DTS-TnT.mkv"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	gotSp := BuildCoreSTRMURL(cfg, "", "d0io9s0lvkipzx2iq", "The Boy and the Heron.mkv")
	wantSp := "http://192.168.1.100:9527/d/d0io9s0lvkipzx2iq.mkv?/The%20Boy%20and%20the%20Heron.mkv"
	if gotSp != wantSp {
		t.Fatalf("space encoding failed: got %q, want %q", gotSp, wantSp)
	}

	cfg.STRMFormat = "pick_code"
	cfg.STRMKeepExt = false
	got2 := BuildCoreSTRMURL(cfg, "", "abchrb6gnrw0hhh80", "movie.mkv")
	if got2 != "http://192.168.1.100:9527/d/abchrb6gnrw0hhh80" {
		t.Fatalf("unexpected pick_code url: %q", got2)
	}

	u := TransformEmbyPath("/media/影视库/电影/test.strm", "/media#/mnt/share", "unix")
	if u != "/mnt/share/影视库/电影/test.strm" {
		t.Fatalf("unexpected unix transform: %q", u)
	}
	w := TransformEmbyPath("/media/影视库/电影/test.strm", "/media#Z:/share", "windows")
	if w != `Z:\share\影视库\电影\test.strm` {
		t.Fatalf("unexpected windows transform: %q", w)
	}
}
