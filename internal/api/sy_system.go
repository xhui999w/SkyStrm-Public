package api

import (
	"net/http"
	"time"
)

type sySystemMetrics struct {
	CPU       *float64 `json:"cpu"`
	Memory    *syUsage `json:"memory"`
	Disk      *syUsage `json:"disk"`
	ReadRate  *float64 `json:"receive_rate"`
	WriteRate *float64 `json:"send_rate"`
}

type syUsage struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type sySystemSample struct {
	total, idle, received, sent uint64
	hasCPU, hasNetwork          bool
}

func (s *Server) handleSYSystem(w http.ResponseWriter, r *http.Request) {
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	folder := full.LocalDir
	if folder == "" {
		folder = s.cfg.STRMRoot
	}

	first := sampleSYSystem()
	start := time.Now()
	timer := time.NewTimer(260 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-r.Context().Done():
		return
	case <-timer.C:
	}
	last := sampleSYSystem()
	seconds := time.Since(start).Seconds()
	metrics := sySystemMetrics{Memory: sySystemMemory(), Disk: syDiskUsage(folder)}
	if first.hasCPU && last.hasCPU && last.total > first.total && last.idle >= first.idle {
		total, idle := last.total-first.total, last.idle-first.idle
		if idle <= total {
			percent := 100 * float64(total-idle) / float64(total)
			metrics.CPU = &percent
		}
	}
	if first.hasNetwork && last.hasNetwork && last.received >= first.received && last.sent >= first.sent {
		receive := float64(last.received-first.received) / seconds
		send := float64(last.sent-first.sent) / seconds
		metrics.ReadRate, metrics.WriteRate = &receive, &send
	}
	writeJSON(w, http.StatusOK, metrics)
}

func makeSYUsage(total, free uint64) *syUsage {
	if total == 0 || free > total {
		return nil
	}
	return &syUsage{Used: total - free, Total: total}
}
