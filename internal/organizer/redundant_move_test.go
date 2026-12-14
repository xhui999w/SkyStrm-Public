package organizer

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/store"
)

func (*redundantMoveDriver) CreateShare(context.Context, []string) (*p115.ShareResult, error) { panic("unexpected CreateShare") }

type redundantMoveDriver struct {
	*fakeOrgDriver
	batchSizes []int
	beforeMove func([]string, string) error
}

func (d *redundantMoveDriver) Move(ctx context.Context, ids []string, target string) error {
	d.batchSizes = append(d.batchSizes, len(ids))
	if d.beforeMove != nil {
		if err := d.beforeMove(ids, target); err != nil {
			return err
		}
	}
	return d.fakeOrgDriver.Move(ctx, ids, target)
}

func TestOrganizeBatchesRedundantMovesAcrossSourceFolders(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "organizer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	driver := &redundantMoveDriver{fakeOrgDriver: newFakeOrgDriver()}
	for i := range 344 {
		folderID := fmt.Sprintf("folder-%d", i/4)
		if i%4 == 0 {
			driver.files["source"] = append(driver.files["source"], p115.FileItem{FileID: folderID, Name: folderID, IsDir: true})
		}
		driver.files[folderID] = append(driver.files[folderID], p115.FileItem{
			FileID: fmt.Sprintf("file-%d", i), Name: fmt.Sprintf("image-%d.jpg", i), ParentID: folderID,
		})
	}
	cfg := store.DefaultOrganizeConfig()
	cfg.SourceCID, cfg.RedundantCID = "source", "redundant"
	service := NewService(st, nil, logger.NewHub(10))
	sum, err := service.runOrganizeWithDriver(context.Background(), cfg, driver, false, true, false, nil, nil, "library", time.Now(), "")
	if err != nil || sum.Redundant != 344 || sum.Scanned != 344 || sum.Failed != 0 {
		t.Fatalf("organize summary = %+v, err = %v", sum, err)
	}
	if want := []int{100, 100, 100, 44}; !reflect.DeepEqual(driver.batchSizes, want) {
		t.Fatalf("move batch sizes = %v, want %v", driver.batchSizes, want)
	}
	if len(driver.moved) != 344 {
		t.Fatalf("moved %d files, want 344", len(driver.moved))
	}
	for id, dest := range driver.moved {
		if dest != cfg.RedundantCID {
			t.Errorf("file %s moved to %s, want %s", id, dest, cfg.RedundantCID)
		}
	}
}

func TestOrganizeRedundantLargeBatchFallsBackToSmallerBatches(t *testing.T) {
	driver := &redundantMoveDriver{fakeOrgDriver: newFakeOrgDriver()}
	driver.beforeMove = func(ids []string, target string) error {
		if len(ids) > 50 {
			driver.files[target] = []p115.FileItem{{FileID: ids[0]}}
			return errors.New("large batch only partially moved")
		}
		return nil
	}
	files := make([]p115.FileItem, 100)
	for i := range files {
		files[i] = p115.FileItem{FileID: fmt.Sprint(i), Name: fmt.Sprintf("image-%d.jpg", i)}
	}
	service := &Service{log: logger.NewHub(10)}
	sum := &RunSummary{}
	service.moveOrganizeRedundantFiles(context.Background(), driver, "redundant", files, sum)
	if sum.Redundant != 100 || sum.Failed != 0 || len(driver.moved) != 99 || driver.moved["0"] != "" {
		t.Fatalf("large batch recovery summary = %+v, retried %d files", sum, len(driver.moved))
	}
	if want := []int{100, 50, 49}; !reflect.DeepEqual(driver.batchSizes, want) {
		t.Fatalf("move batch sizes = %v, want %v", driver.batchSizes, want)
	}
}

func TestOrganizeRedundantBatchRetriesOnlyFilesStillMissing(t *testing.T) {
	driver := &redundantMoveDriver{fakeOrgDriver: newFakeOrgDriver()}
	driver.beforeMove = func(ids []string, target string) error {
		if len(ids) > 1 {
			driver.files[target] = []p115.FileItem{{FileID: "1"}}
			return errors.New("batch response timed out")
		}
		if ids[0] != "2" {
			return fmt.Errorf("unexpected single move of %s", ids[0])
		}
		return nil
	}
	files := []p115.FileItem{{FileID: "1", Name: "cover.jpg"}, {FileID: "2", Name: "poster.jpg"}}
	service := &Service{log: logger.NewHub(10)}
	sum := &RunSummary{}
	service.moveOrganizeRedundantFiles(context.Background(), driver, "redundant", files, sum)
	if sum.Redundant != 2 || sum.Failed != 0 || driver.moved["2"] != "redundant" {
		t.Fatalf("partial batch recovery summary = %+v, single moves = %v", sum, driver.moved)
	}
	if want := []int{2, 1}; !reflect.DeepEqual(driver.batchSizes, want) {
		t.Fatalf("move batch sizes = %v, want %v", driver.batchSizes, want)
	}
}

func TestOrganizeOptionallyLeavesMetadataInSource(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "organizer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := store.DefaultOrganizeConfig()
	cfg.SourceCID, cfg.RedundantCID = "source", "redundant"
	if err := st.SaveOrganizeConfig(cfg); err != nil {
		t.Fatal(err)
	}
	service := NewService(st, nil, logger.NewHub(10))
	for _, tc := range []struct {
		name                       string
		skip                       bool
		wantSkipped, wantRedundant int
	}{
		{"default", false, 0, 5},
		{"skip metadata", true, 4, 1},
		{"disabled again", false, 0, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name != "default" {
				if err := st.SetOrganizeSkipMetadataFiles(tc.skip); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := st.GetOrganizeConfig()
			if err != nil || cfg.SkipMetadataFiles != tc.skip || cfg.SourceCID != "source" || cfg.RedundantCID != "redundant" {
				t.Fatalf("saved organizer options: %+v, err = %v", cfg, err)
			}
			driver := newFakeOrgDriver()
			driver.files["source"] = []p115.FileItem{
				{FileID: "jpg", Name: "cover.JPG"},
				{FileID: "jpeg", Name: "poster.jpeg"},
				{FileID: "png", Name: "logo.png"},
				{FileID: "nfo", Name: "movie.nfo"},
				{FileID: "subtitle", Name: "movie.srt"},
				{FileID: "movie", Name: "测试影片.2021.iso"},
			}
			sum, err := service.runOrganizeWithDriver(context.Background(), cfg, driver, false, false, false, nil, nil, "library", time.Now(), "")
			if err != nil || sum.Scanned != 6 || sum.Organized != 1 || sum.Skipped != tc.wantSkipped || sum.Redundant != tc.wantRedundant || sum.Failed != 0 {
				t.Fatalf("organize summary = %+v, err = %v", sum, err)
			}
			if driver.moved["movie"] != "library" || driver.moved["subtitle"] != "redundant" {
				t.Fatalf("unexpected video or subtitle move: %v", driver.moved)
			}
			for _, id := range []string{"jpg", "jpeg", "png", "nfo"} {
				want := "redundant"
				if tc.skip {
					want = ""
				}
				if driver.moved[id] != want {
					t.Errorf("move target of %s = %q, want %q", id, driver.moved[id], want)
				}
			}
		})
	}
}
