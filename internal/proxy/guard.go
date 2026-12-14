package proxy

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// flightGroup provides lightweight zero-dependency Singleflight coalescing so burst
// concurrent requests for the same (account, file, UA) only execute once.
type flightCall struct {
	wg  sync.WaitGroup
	val any
	err error
}

type flightGroup struct {
	mu sync.Mutex
	m  map[string]*flightCall
}

func newFlightGroup() *flightGroup {
	return &flightGroup{m: make(map[string]*flightCall)}
}

func (g *flightGroup) Do(key string, fn func() (any, error)) (any, error) {
	g.mu.Lock()
	if c, ok := g.m[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err
	}
	c := &flightCall{}
	c.wg.Add(1)
	g.m[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.m, key)
		g.mu.Unlock()
		c.wg.Done()
	}()

	c.val, c.err = fn()
	return c.val, c.err
}

// boundedCache is a low-memory TTL cache capped at maxEntries so NAS RAM stays flat.
type boundedCache[T any] struct {
	mu         sync.RWMutex
	maxEntries int
	items      map[string]ttlItem[T]
}

type ttlItem[T any] struct {
	val       T
	expiresAt time.Time
}

func newBoundedCache[T any](maxEntries int) *boundedCache[T] {
	if maxEntries <= 0 {
		maxEntries = 1500
	}
	return &boundedCache[T]{
		maxEntries: maxEntries,
		items:      make(map[string]ttlItem[T]),
	}
}

func (c *boundedCache[T]) Get(key string) (T, bool) {
	var zero T
	c.mu.RLock()
	it, ok := c.items[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(it.expiresAt) {
		return zero, false
	}
	return it.val, true
}

func (c *boundedCache[T]) Set(key string, val T, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	now := time.Now()
	c.mu.Lock()
	if len(c.items) >= c.maxEntries {
		// Evict expired first; if still full, evict a small batch to bound memory.
		evicted := 0
		for k, v := range c.items {
			if now.After(v.expiresAt) {
				delete(c.items, k)
				evicted++
			}
		}
		if len(c.items) >= c.maxEntries {
			for k := range c.items {
				delete(c.items, k)
				evicted++
				if evicted >= c.maxEntries/10+1 {
					break
				}
			}
		}
	}
	c.items[key] = ttlItem[T]{val: val, expiresAt: now.Add(ttl)}
	c.mu.Unlock()
}

func (c *boundedCache[T]) Delete(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// preloadGuard detects aggressive Infuse background library scanning & tiny probe storms
// that otherwise cause 115 429 rate-limit bursts.
type preloadGuard struct {
	mu      sync.Mutex
	buckets map[string]*probeWindow
}

type probeWindow struct {
	count   int
	resetAt time.Time
}

func newPreloadGuard() *preloadGuard {
	return &preloadGuard{buckets: make(map[string]*probeWindow)}
}

// CheckProbe inspects incoming playback requests and returns (shouldBlock, reason).
// Real media playback is never blocked; only background library scanners (Infuse-Library)
// or abusive rapid HEAD/1-byte probe loops on uncached files are throttled.
func (g *preloadGuard) CheckProbe(r *http.Request, itemKey string, hasCachedURL bool) (bool, string) {
	if hasCachedURL {
		return false, ""
	}
	ua := strings.ToLower(r.UserAgent())
	// Infuse-Library performs background metadata scans across dozens of movies simultaneously.
	// Blocking uncached rapid-upload triggers for Infuse-Library prevents massive 429 storms
	// while Infuse-Direct (actual playback) always passes through freely.
	if strings.Contains(ua, "infuse-library") {
		return true, "拦截 Infuse-Library 后台预扫描，保护 115 防 429"
	}

	// Tiny probe bursts (HEAD or bytes=0-1 / bytes=0-0) repeated rapidly for same client+item
	rng := strings.TrimSpace(strings.ToLower(r.Header.Get("Range")))
	isTinyProbe := r.Method == http.MethodHead || rng == "bytes=0-0" || rng == "bytes=0-1"
	if !isTinyProbe {
		return false, ""
	}

	key := clientIPOnly(r.RemoteAddr) + "|" + itemKey
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.buckets) > 2000 {
		for k, w := range g.buckets {
			if now.After(w.resetAt) {
				delete(g.buckets, k)
			}
		}
	}
	w, ok := g.buckets[key]
	if !ok || now.After(w.resetAt) {
		g.buckets[key] = &probeWindow{count: 1, resetAt: now.Add(10 * time.Second)}
		return false, ""
	}
	w.count++
	if w.count > 12 {
		return true, "拦截高频探测/预下载请求 (防 115 429)"
	}
	return false, ""
}

func clientIPOnly(remoteAddr string) string {
	if idx := strings.LastIndex(remoteAddr, ":"); idx > 0 {
		return remoteAddr[:idx]
	}
	return remoteAddr
}

// DeducePathMapping implements SkyProxy-style one-click path mapping auto-deduction.
// Given an Emby path (e.g. "/mnt/media/电影/钢铁侠.mkv") and target cloud/local path
// (e.g. "/115/电影/钢铁侠.mkv"), it computes the longest common trailing path segments
// and returns the rule "source_prefix#target_prefix".
func DeducePathMapping(embyPath, targetPath string) (string, string, string) {
	ep := strings.ReplaceAll(strings.TrimSpace(embyPath), "\\", "/")
	tp := strings.ReplaceAll(strings.TrimSpace(targetPath), "\\", "/")
	if ep == "" || tp == "" {
		return "", "", ""
	}
	eSegs := strings.Split(ep, "/")
	tSegs := strings.Split(tp, "/")

	common := 0
	for common < len(eSegs) && common < len(tSegs) {
		if eSegs[len(eSegs)-1-common] != tSegs[len(tSegs)-1-common] {
			break
		}
		common++
	}
	if common == 0 {
		return ep, tp, ep + "#" + tp
	}
	srcPrefix := strings.Join(eSegs[:len(eSegs)-common], "/")
	dstPrefix := strings.Join(tSegs[:len(tSegs)-common], "/")
	if srcPrefix == "" {
		srcPrefix = "/"
	}
	if dstPrefix == "" {
		dstPrefix = "/"
	}
	return srcPrefix, dstPrefix, srcPrefix + "#" + dstPrefix
}

// ApplyPathMapping applies multi-line "src#dst" prefix rules to a media path.
func ApplyPathMapping(inputPath, rulesText string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(inputPath), "\\", "/")
	if norm == "" || strings.TrimSpace(rulesText) == "" {
		return norm
	}
	for _, raw := range strings.FieldsFunc(rulesText, func(r rune) bool { return r == '\n' || r == ';' }) {
		raw = strings.TrimSpace(raw)
		if raw == "" || !strings.Contains(raw, "#") {
			continue
		}
		parts := strings.SplitN(raw, "#", 2)
		src := strings.ReplaceAll(strings.TrimSpace(parts[0]), "\\", "/")
		dst := strings.ReplaceAll(strings.TrimSpace(parts[1]), "\\", "/")
		if src != "" && strings.HasPrefix(norm, src) {
			return dst + strings.TrimPrefix(norm, src)
		}
	}
	return norm
}
