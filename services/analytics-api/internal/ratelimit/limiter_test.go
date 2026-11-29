package ratelimit

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiterBurstAndRefill(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	l := New(60, 2) // 1 req/sec, burst 2
	l.now = func() time.Time { return now }

	if !l.Allow("client-a") || !l.Allow("client-a") {
		t.Fatal("expected initial burst of 2 to succeed")
	}
	if l.Allow("client-a") {
		t.Fatal("expected 3rd immediate request to be rate-limited")
	}

	now = now.Add(1100 * time.Millisecond)
	if !l.Allow("client-a") {
		t.Fatal("expected request to succeed after token refill")
	}
}

func TestLimiterEnforcesHardCapacityCapUnderFlood(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	const capSize = 64
	l := NewWithCapacity(60, 1, capSize)
	l.now = func() time.Time { return now }

	// Simulate an active spoofed-IP flood well within the 15-minute TTL.
	for i := 0; i < capSize*4; i++ {
		key := fmt.Sprintf("198.51.100.%d", i)
		if !l.Allow(key) {
			t.Fatalf("expected first request for fresh key %s to succeed", key)
		}
		if l.Len() > capSize {
			t.Fatalf("limiter exceeded hard cap: len=%d cap=%d", l.Len(), capSize)
		}
	}

	if l.Len() != capSize {
		t.Fatalf("expected limiter size to stabilize at cap=%d, got %d", capSize, l.Len())
	}
}

func TestLimiterEvictsExpiredEntries(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	l := NewWithCapacity(60, 2, 10)
	l.now = func() time.Time { return now }

	l.Allow("old-1")
	l.Allow("old-2")
	now = now.Add(20 * time.Minute)

	// New insert opportunistically prunes stale tail entries.
	l.Allow("fresh")
	if l.Len() != 1 {
		t.Fatalf("expected stale entries to be pruned, got len=%d", l.Len())
	}
}
