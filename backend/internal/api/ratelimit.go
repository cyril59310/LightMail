package api

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// rateLimiter is a token bucket per user: burst requests at once, then one
// every interval.
type rateLimiter struct {
	mu       sync.Mutex
	burst    float64
	interval time.Duration
	buckets  map[int64]*bucket
	now      func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter(burst int, interval time.Duration) *rateLimiter {
	return &rateLimiter{burst: float64(burst), interval: interval, buckets: map[int64]*bucket{}, now: time.Now}
}

// allow takes a token for key, or reports how long to wait for one.
func (l *rateLimiter) allow(key int64) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= 10_000 {
			l.gcLocked(n)
		}
		b = &bucket{tokens: l.burst, last: n}
		l.buckets[key] = b
	}
	b.tokens = math.Min(l.burst, b.tokens+n.Sub(b.last).Seconds()/l.interval.Seconds())
	b.last = n
	if b.tokens < 1 {
		return false, time.Duration((1 - b.tokens) * float64(l.interval))
	}
	b.tokens--
	return true, 0
}

// gcLocked drops the buckets that are full again (as if never used).
func (l *rateLimiter) gcLocked(n time.Time) {
	for k, b := range l.buckets {
		if b.tokens+n.Sub(b.last).Seconds()/l.interval.Seconds() >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// Connection tests and discovery make the server connect to hosts the user
// chooses: bounded per user so the instance cannot be used to scan
// networks or to relay password guessing against other mail servers.
const (
	connTestBurst    = 10
	connTestInterval = 30 * time.Second
)

// allowOutbound takes a token from the user's outbound connection budget,
// answering 429 when it is spent.
func (s *Server) allowOutbound(w http.ResponseWriter, r *http.Request) bool {
	s.outboundOnce.Do(func() { s.outbound = newRateLimiter(connTestBurst, connTestInterval) })
	ok, wait := s.outbound.allow(userFrom(r).ID)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		s.Log.Warn("connection tests rate limited", "user_id", userFrom(r).ID, "ip", s.clientIP(r))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many connection tests, try again in a moment")
	}
	return ok
}
