package proposer

import (
	"errors"
	"sync"
	"time"
)

const (
	// rateBurst is how many proposals one identity may make at once, and
	// ratePerSecond how many more it gets per second.
	rateBurst     = 300
	ratePerSecond = 5
	// maxBuckets bounds the identities a [Limiter] remembers.
	maxBuckets = 10_000
	// reportEvery is how often a refusal of one identity is reported.
	reportEvery = time.Minute
)

// errRate is the refusal of the [Limiter].
var errRate = errors.New("too many proposed changes in a short time; wait a minute and try again")

// Limiter bounds how fast one proposer may ask to plan a change, because each
// answer tells what an ordinary write would do. It is safe for concurrent use.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens   float64
	seen     time.Time
	reported time.Time
}

// NewLimiter returns a Limiter. A process has one.
func NewLimiter() *Limiter { return &Limiter{buckets: map[string]*bucket{}} }

// allow takes one token of identity. When it has none, report says whether
// this refusal is the first in [reportEvery].
func (l *Limiter) allow(identity string, now time.Time) (ok, report bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[identity]
	if b == nil {
		l.makeRoom(now)
		b = &bucket{tokens: rateBurst, seen: now}
		l.buckets[identity] = b
	}
	b.tokens = b.at(now)
	if now.After(b.seen) {
		b.seen = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, false
	}
	if !b.reported.IsZero() && now.Sub(b.reported) < reportEvery {
		return false, false
	}
	b.reported = now
	return false, true
}

// at returns the tokens b has at now.
func (b *bucket) at(now time.Time) float64 {
	passed := max(0, now.Sub(b.seen).Seconds())
	return min(rateBurst, b.tokens+passed*ratePerSecond)
}

// makeRoom drops the buckets that are full again, which hold no information.
// When there is none, it drops the one unused for longest.
func (l *Limiter) makeRoom(now time.Time) {
	if len(l.buckets) < maxBuckets {
		return
	}
	var oldest string
	for identity, b := range l.buckets {
		if b.at(now) >= rateBurst {
			delete(l.buckets, identity)
			continue
		}
		if have := l.buckets[oldest]; have == nil || b.seen.Before(have.seen) {
			oldest = identity
		}
	}
	if len(l.buckets) >= maxBuckets {
		delete(l.buckets, oldest)
	}
}
