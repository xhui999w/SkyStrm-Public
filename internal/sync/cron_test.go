package syncengine

import (
	"testing"
	"time"
)

func TestCronParseAndNextRuns(t *testing.T) {
	sched, err := ParseCron("*/10 10-23 * * *")
	if err != nil {
		t.Fatalf("parse cron failed: %v", err)
	}
	base := time.Date(2026, 11, 26, 20, 15, 0, 0, time.Local)
	runs := sched.NextRuns(base, 5)
	if len(runs) != 5 {
		t.Fatalf("expected 5 runs, got %d", len(runs))
	}
	want := []string{
		"2026-11-26 20:20:00",
		"2026-11-26 20:30:00",
		"2026-11-26 20:40:00",
		"2026-11-26 20:50:00",
		"2026-11-26 21:00:00",
	}
	for i, w := range want {
		if got := runs[i].Format("2006-01-02 15:04:05"); got != w {
			t.Fatalf("run[%d] = %s, want %s", i, got, w)
		}
	}
}
