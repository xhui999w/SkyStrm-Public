package p115

import (
	"context"
	"sync"
	"time"
)

// RateLimiter is a simple token-bucket limiter with adaptive penalty support.
type RateLimiter struct {
	mu           sync.Mutex
	qps          float64
	tokens       float64
	burst        float64
	lastRefill   time.Time
	backoffUntil time.Time
}

func NewRateLimiter(qps float64) *RateLimiter {
	if qps <= 0 {
		qps = 2.0
	}
	burst := qps
	if burst < 1 {
		burst = 1
	}
	return &RateLimiter{
		qps:        qps,
		tokens:     burst,
		burst:      burst,
		lastRefill: time.Now(),
	}
}

func (r *RateLimiter) Wait(ctx context.Context) error {
	for {
		r.mu.Lock()
		now := time.Now()
		if now.Before(r.backoffUntil) {
			wait := time.Until(r.backoffUntil)
			r.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}

		elapsed := now.Sub(r.lastRefill).Seconds()
		r.tokens += elapsed * r.qps
		if r.tokens > r.burst {
			r.tokens = r.burst
		}
		r.lastRefill = now

		if r.tokens >= 1.0 {
			r.tokens -= 1.0
			r.mu.Unlock()
			return nil
		}

		need := (1.0 - r.tokens) / r.qps
		r.mu.Unlock()

		wait := time.Duration(need * float64(time.Second))
		if wait < 10*time.Millisecond {
			wait = 10 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// Penalize pauses requests for duration d after a 429 or risk-control signal.
func (r *RateLimiter) Penalize(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	until := time.Now().Add(d)
	if until.After(r.backoffUntil) {
		r.backoffUntil = until
	}
}
