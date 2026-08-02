package gateway

import (
	"sync"
	"time"
)

// tokenBucket implements a lightweight per-service rate limiter with zero external deps.
type tokenBucket struct {
	mu       sync.Mutex
	rps      float64
	burst    float64
	tokens   float64
	lastTime time.Time
}

func newTokenBucket(rps float64) *tokenBucket {
	burst := rps * 2
	if burst < 1 {
		burst = 1
	}
	return &tokenBucket{
		rps:      rps,
		burst:    burst,
		tokens:   burst,
		lastTime: time.Now(),
	}
}

func (b *tokenBucket) Allow() bool {
	if b == nil || b.rps <= 0 {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(b.lastTime).Seconds()
	b.lastTime = now
	b.tokens += elapsed * b.rps
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens -= 1
	return true
}
