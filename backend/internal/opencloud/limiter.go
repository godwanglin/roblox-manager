package opencloud

import (
	"context"
	"sync"
	"time"
)

// Kind is the data store budget a request draws from. Roblox counts Open Cloud
// requests against the same per-universe budget as live game servers, so every
// data store call waits on a local bucket first.
type Kind int

const (
	KindNone   Kind = iota // not a data store call: no local limit
	KindRead               // Get entry
	KindList               // List stores / entries / revisions (smallest budget)
	KindWrite              // Create / Update / Increment entry
	KindRemove             // Delete entry
)

type Rates struct{ Read, List, Write, Remove int } // requests per minute

type bucket struct {
	mu     sync.Mutex
	tokens float64
	cap    float64
	perSec float64
	last   time.Time
}

func newBucket(perMin int) *bucket {
	if perMin <= 0 {
		perMin = 60
	}
	capacity := float64(perMin) / 12 // allow a ~5 s burst
	if capacity < 1 {
		capacity = 1
	}
	return &bucket{tokens: capacity, cap: capacity, perSec: float64(perMin) / 60, last: time.Now()}
}

func (b *bucket) wait(ctx context.Context) error {
	for {
		b.mu.Lock()
		now := time.Now()
		b.tokens += now.Sub(b.last).Seconds() * b.perSec
		if b.tokens > b.cap {
			b.tokens = b.cap
		}
		b.last = now
		if b.tokens >= 1 {
			b.tokens--
			b.mu.Unlock()
			return nil
		}
		need := time.Duration((1 - b.tokens) / b.perSec * float64(time.Second))
		b.mu.Unlock()
		t := time.NewTimer(need)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

type limiters struct {
	mu    sync.Mutex
	rates Rates
	m     map[string]*bucket // key = universe|kind
}

func (l *limiters) wait(ctx context.Context, universe string, k Kind) error {
	if k == KindNone {
		return nil
	}
	key := universe + "|" + string(rune('0'+k))
	l.mu.Lock()
	b := l.m[key]
	if b == nil {
		per := map[Kind]int{KindRead: l.rates.Read, KindList: l.rates.List, KindWrite: l.rates.Write, KindRemove: l.rates.Remove}[k]
		b = newBucket(per)
		l.m[key] = b
	}
	l.mu.Unlock()
	return b.wait(ctx)
}
