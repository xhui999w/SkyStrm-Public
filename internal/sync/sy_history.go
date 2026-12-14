package syncengine

import (
	"time"

	"skystrm/internal/store"
)

func (e *Engine) IsRunning(kind string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running[kind]
}

func (e *Engine) recordSYSyncRun(kind string, result *SyncResult, runErr error) {
	run := store.SYSyncRun{Kind: kind, Status: "success", FinishedAt: time.Now().Unix()}
	if runErr != nil || result == nil {
		run.Status = "failed"
	} else {
		run.Created, run.Updated = result.STRMCreated, result.STRMUpdated
	}
	if err := e.store.AddSYSyncRun(run); err != nil {
		e.log.Warn("sync", "记录同步历史失败: %v", err)
	}
}
