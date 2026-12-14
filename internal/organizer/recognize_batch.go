package organizer

import (
	"context"
	"net/http"
	"sync"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
)

const (
	organizeRecognitionBatchSize = 24
	organizeRecognitionWorkers   = 4
)

type organizeTMDBRun struct {
	client   *http.Client
	base     string
	mu       sync.Mutex
	requests map[string]*organizeTMDBLookup
}

type organizeTMDBLookup struct {
	done    chan struct{}
	details *tmdbDetails
	err     error
}

func (s *Service) organizeTMDBLookup(ctx context.Context, run *organizeTMDBRun, cacheKey, apiKey, language, kind, title, year string, forcedID int) (*tmdbDetails, error, bool) {
	if run == nil {
		client, base := s.tmdbClientAndBase()
		details, err := lookupTMDBDetailed(ctx, client, base, apiKey, language, kind, title, year, forcedID)
		return details, err, true
	}
	run.mu.Lock()
	if existing := run.requests[cacheKey]; existing != nil {
		run.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err(), false
		case <-existing.done:
			return existing.details, existing.err, false
		}
	}
	request := &organizeTMDBLookup{done: make(chan struct{})}
	run.requests[cacheKey] = request
	run.mu.Unlock()

	request.details, request.err = lookupTMDBDetailed(ctx, run.client, run.base, apiKey, language, kind, title, year, forcedID)
	run.mu.Lock()
	if request.err != nil && request.err != errTMDBNoMatch {
		delete(run.requests, cacheKey)
	}
	close(request.done)
	run.mu.Unlock()
	return request.details, request.err, true
}

func organizeVideoCandidate(item p115.FileItem, minBytes int64) bool {
	return !item.IsDir && IsVideoFile(item.Name) && (minBytes <= 0 || item.Size <= 0 || item.Size >= minBytes)
}

func (s *Service) recognizeOrganizeBatch(ctx context.Context, batch []p115.FileItem, cfg *model.OrganizeConfig, tmdbRun *organizeTMDBRun, onlyFileID string, minBytes int64, workers int) []*DebugResult {
	results := make([]*DebugResult, len(batch))
	input := make(chan int, len(batch))
	for index, item := range batch {
		if organizeVideoCandidate(item, minBytes) && (onlyFileID == "" || item.FileID == onlyFileID) {
			input <- index
		}
	}
	close(input)
	var group sync.WaitGroup
	for range min(workers, len(input)) {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range input {
				if ctx.Err() != nil {
					return
				}
				name := batch[index].Name
				s.log.Info("organizer", "正在识别 [%s]", name)
				results[index], _ = s.debugFilename(ctx, name, cfg, tmdbRun)
			}
		}()
	}
	group.Wait()
	return results
}
