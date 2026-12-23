package api

import (
	"sync"
	"time"
)

// limiter conta tentativas por chave em janelas fixas, em memória.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	reset  time.Time
	counts map[string]int
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, counts: map[string]int{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); now.After(l.reset) {
		clear(l.counts)
		l.reset = now.Add(l.window)
	}
	l.counts[key]++
	return l.counts[key] <= l.max
}
