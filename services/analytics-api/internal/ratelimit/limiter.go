package ratelimit

import (
	"container/list"
	"sync"
	"time"
)

const (
	defaultMaxEntries = 10000
	defaultTTL        = 15 * time.Minute
	maxOpportunistic  = 4
)

type entry struct {
	key      string
	tokens   float64
	lastSeen time.Time
}

// Limiter implements a strictly bounded, O(1) LRU per-key token bucket rate limiter.
// Memory usage is capped at maxEntries even under spoofed-IP or botnet floods.
type Limiter struct {
	mu         sync.Mutex
	buckets    map[string]*list.Element
	order      *list.List // front = most recently seen, back = least recently seen
	ratePerSec float64
	burst      float64
	maxEntries int
	ttl        time.Duration
	now        func() time.Time
}

// New creates a Limiter allowing perMinute requests/min with the given burst size
// and a default hard cap of 10,000 tracked keys.
func New(perMinute, burst int) *Limiter {
	return NewWithCapacity(perMinute, burst, defaultMaxEntries)
}

// NewWithCapacity creates a Limiter with an explicit maximum number of tracked keys.
func NewWithCapacity(perMinute, burst, maxEntries int) *Limiter {
	if perMinute <= 0 {
		perMinute = 1
	}
	if burst <= 0 {
		burst = 1
	}
	if maxEntries <= 0 {
		maxEntries = defaultMaxEntries
	}
	return &Limiter{
		buckets:    make(map[string]*list.Element),
		order:      list.New(),
		ratePerSec: float64(perMinute) / 60.0,
		burst:      float64(burst),
		maxEntries: maxEntries,
		ttl:        defaultTTL,
		now:        time.Now,
	}
}

// Allow reports whether a request from key is permitted right now.
func (l *Limiter) Allow(key string) bool {
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if elem, ok := l.buckets[key]; ok {
		b := elem.Value.(*entry)
		l.order.MoveToFront(elem)

		elapsed := now.Sub(b.lastSeen).Seconds()
		if elapsed > 0 {
			b.tokens += elapsed * l.ratePerSec
			if b.tokens > l.burst {
				b.tokens = l.burst
			}
		}
		b.lastSeen = now

		if b.tokens < 1.0 {
			return false
		}
		b.tokens -= 1.0
		return true
	}

	// Opportunistically expire a few stale tail entries in O(1) amortized time.
	for i := 0; i < maxOpportunistic; i++ {
		back := l.order.Back()
		if back == nil {
			break
		}
		b := back.Value.(*entry)
		if now.Sub(b.lastSeen) <= l.ttl {
			break
		}
		l.removeElementLocked(back)
	}

	// Enforce hard capacity cap via O(1) LRU eviction to prevent OOM DoS.
	for len(l.buckets) >= l.maxEntries {
		back := l.order.Back()
		if back == nil {
			break
		}
		l.removeElementLocked(back)
	}

	b := &entry{
		key:      key,
		tokens:   l.burst - 1.0,
		lastSeen: now,
	}
	elem := l.order.PushFront(b)
	l.buckets[key] = elem
	return true
}

// Len returns the current number of tracked keys.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

func (l *Limiter) removeElementLocked(elem *list.Element) {
	b := elem.Value.(*entry)
	delete(l.buckets, b.key)
	l.order.Remove(elem)
}
