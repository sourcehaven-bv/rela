package proposer

import (
	"errors"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

const (
	// rateBurst is how many proposals one identity may make at once, and
	// ratePerSecond how many more it gets per second.
	rateBurst     = 300
	ratePerSecond = 5
	// userFactor is how much more one user gets, over all its identities.
	userFactor = 3
	// maxBuckets bounds the identities and users a [Limiter] remembers.
	maxBuckets = 10_000
	// reportEvery is how often a refusal of one identity is reported.
	reportEvery = time.Minute
)

// limit is the size of a bucket and how fast it fills.
type limit struct{ burst, perSecond float64 }

var (
	identityLimit = limit{burst: rateBurst, perSecond: ratePerSecond}
	userLimit     = limit{burst: userFactor * rateBurst, perSecond: userFactor * ratePerSecond}
	// recordLimit is for the audit records of the calls without a session.
	recordLimit = limit{burst: 20, perSecond: 1}
)

// errRate is the refusal of the [Limiter].
var errRate = errors.New("too many proposed changes in a short time; wait a minute and try again")

// Limiter bounds how fast one proposer may ask to plan a change, because each
// answer tells what an ordinary write would do. It counts per identity, and per
// user over all its identities. It is safe for concurrent use.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	limit

	tokens   float64
	seen     time.Time
	reported time.Time
}

// NewLimiter returns a Limiter. A process has one.
func NewLimiter() *Limiter { return &Limiter{buckets: map[string]*bucket{}} }

// allow takes one token of the identity of p and one of its user. When there is
// none, report says whether this refusal is the first in [reportEvery].
//
// Scheduled tasks share a system user, so they take no token of it: one task
// must not stop the others.
func (l *Limiter) allow(p proposals.Proposer, source string, now time.Time) (ok, report bool) {
	if ok, report = l.take("identity:"+p.Identity, identityLimit, now); !ok || proposals.IsSchedule(source) {
		return ok, report
	}
	return l.take("user:"+p.UserKey, userLimit, now)
}

// allowRecord takes one token for the audit record of a call without a session
// by the user with userKey, which is empty for an unknown one.
func (l *Limiter) allowRecord(userKey string, now time.Time) bool {
	ok, _ := l.take("record:"+userKey, recordLimit, now)
	return ok
}

// take takes one token of the bucket key, which has limit size.
func (l *Limiter) take(key string, size limit, now time.Time) (ok, report bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		l.makeRoom(now)
		b = &bucket{limit: size, tokens: size.burst, seen: now}
		l.buckets[key] = b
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
	return min(b.burst, b.tokens+passed*b.perSecond)
}

// makeRoom drops the buckets that are full again, which hold no information.
// When there is none, it drops the one unused for longest.
func (l *Limiter) makeRoom(now time.Time) {
	if len(l.buckets) < maxBuckets {
		return
	}
	var oldest string
	for key, b := range l.buckets {
		if b.at(now) >= b.burst {
			delete(l.buckets, key)
			continue
		}
		if have := l.buckets[oldest]; have == nil || b.seen.Before(have.seen) {
			oldest = key
		}
	}
	if len(l.buckets) >= maxBuckets {
		delete(l.buckets, oldest)
	}
}
