package logger

import (
	"fmt"
	"log"
	"sync"
	"time"
)

type Entry struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Module    string    `json:"module"`
	Message   string    `json:"message"`
}

type Hub struct {
	mu      sync.RWMutex
	maxSize int
	nextID  int64
	entries []Entry
	subs    map[chan Entry]struct{}
}

func NewHub(maxSize int) *Hub {
	if maxSize <= 0 {
		maxSize = 500
	}
	return &Hub{
		maxSize: maxSize,
		entries: make([]Entry, 0, maxSize),
		subs:    make(map[chan Entry]struct{}),
	}
}

func (h *Hub) Log(level, module, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	h.mu.Lock()
	h.nextID++
	e := Entry{
		ID:        h.nextID,
		Timestamp: time.Now(),
		Level:     level,
		Module:    module,
		Message:   msg,
	}
	if len(h.entries) >= h.maxSize {
		h.entries = append(h.entries[1:], e)
	} else {
		h.entries = append(h.entries, e)
	}
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
	h.mu.Unlock()

	log.Printf("[%s] [%s] %s", level, module, msg)
}

func (h *Hub) Info(module, format string, args ...any)  { h.Log("INFO", module, format, args...) }
func (h *Hub) Warn(module, format string, args ...any)  { h.Log("WARN", module, format, args...) }
func (h *Hub) Error(module, format string, args ...any) { h.Log("ERROR", module, format, args...) }

func (h *Hub) Recent(limit int) []Entry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if limit <= 0 || limit > len(h.entries) {
		limit = len(h.entries)
	}
	out := make([]Entry, limit)
	copy(out, h.entries[len(h.entries)-limit:])
	return out
}

func (h *Hub) Subscribe() (chan Entry, func()) {
	ch := make(chan Entry, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		close(ch)
		h.mu.Unlock()
	}
}
