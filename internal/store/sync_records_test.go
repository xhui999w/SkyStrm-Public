package store

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"skystrm/internal/model"
)

func TestQuerySyncRecordsByTime(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "records.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().In(time.FixedZone("CST", 8*60*60))
	for _, record := range []model.FileIndex{
		{FileID: "01", Name: "Older", CreatedAt: now.Add(-10 * 24 * time.Hour)},
		{FileID: "02", Name: "Newer", CreatedAt: now.Add(-3 * time.Hour)},
		{FileID: "03", Name: "Newest", CreatedAt: now.Add(-time.Hour)},
	} {
		record.TaskID = 1
		record.AccountID = 1
		if err := db.UpsertFileIndex(&record); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		query model.SyncRecordQuery
		want  []string
	}{
		{model.SyncRecordQuery{Days: 7, Sort: "latest"}, []string{"03", "02"}},
		{model.SyncRecordQuery{Days: 7, Sort: "oldest"}, []string{"02", "03"}},
		{model.SyncRecordQuery{}, []string{"02", "03", "01"}},
	} {
		page, err := db.QuerySyncRecords(tc.query)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(page.Items))
		for _, item := range page.Items {
			got = append(got, item.FileID)
		}
		if !reflect.DeepEqual(got, tc.want) || page.Total != int64(len(tc.want)) {
			t.Errorf("query %+v: got %v, total %d, want %v", tc.query, got, page.Total, tc.want)
		}
	}
}
