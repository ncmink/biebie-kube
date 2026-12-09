package grant

import (
	"sync"
	"time"
)

// Limits enforce per-grant and global concurrency.
type Limits struct {
	mu sync.Mutex

	perGrant  map[string]int
	global    int
	maxGrant  int
	maxGlobal int
}

// Phase-1 concurrency defaults.
const (
	MaxConcurrentPerGrant = 4
	MaxConcurrentGlobal   = 8
)

// NewLimits creates limiters with the Phase-1 defaults.
func NewLimits() *Limits {
	return &Limits{
		perGrant:  make(map[string]int),
		maxGrant:  MaxConcurrentPerGrant,
		maxGlobal: MaxConcurrentGlobal,
	}
}

// Acquire blocks until a slot is free or timeout.
func (l *Limits) Acquire(grantID string, deadline time.Time) bool {
	for {
		if time.Now().After(deadline) {
			return false
		}
		l.mu.Lock()
		if l.global < l.maxGlobal && l.perGrant[grantID] < l.maxGrant {
			l.global++
			l.perGrant[grantID]++
			l.mu.Unlock()
			return true
		}
		l.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
}

// Release frees a slot.
func (l *Limits) Release(grantID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.global > 0 {
		l.global--
	}
	if l.perGrant[grantID] > 0 {
		l.perGrant[grantID]--
	}
}