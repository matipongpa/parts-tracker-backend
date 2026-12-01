package httpx

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// KeyFunc picks who a request is counted against, e.g. the client IP or the signed-in username.
// An empty key means "cannot tell who this is"; such requests share one bucket so they cannot dodge the limit.
type KeyFunc func(c *gin.Context) string

// RateLimit is a token bucket per key: a burst of Burst requests, then one more every Every.
type RateLimit struct {
	Every time.Duration
	Burst int
}

// idleTTL is how long an untouched key is remembered. A key idle this long has a full bucket again,
// so forgetting it changes nothing for the caller and keeps the map from growing without bound.
const idleTTL time.Duration = 10 * time.Minute

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type limiterStore struct {
	mu        sync.Mutex
	visitors  map[string]*visitor
	limit     RateLimit
	now       func() time.Time
	lastSweep time.Time
}

func newLimiterStore(limit RateLimit, now func() time.Time) *limiterStore {
	return &limiterStore{visitors: map[string]*visitor{}, limit: limit, now: now, lastSweep: now()}
}

// allow takes one token for key. When none is left it returns how long until one is.
func (s *limiterStore) allow(key string) (bool, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.sweep(now)
	v, ok := s.visitors[key]
	if !ok {
		v = &visitor{limiter: rate.NewLimiter(rate.Every(s.limit.Every), s.limit.Burst)}
		s.visitors[key] = v
	}
	v.lastSeen = now

	res := v.limiter.ReserveN(now, 1)
	if delay := res.DelayFrom(now); delay > 0 {
		res.CancelAt(now) // a rejected request must not spend a token, or retries would never recover
		return false, delay
	}
	return true, 0
}

// sweep drops idle keys. It runs at most once per idleTTL so allow stays O(1) on the hot path.
func (s *limiterStore) sweep(now time.Time) {
	if now.Sub(s.lastSweep) < idleTTL {
		return
	}
	s.lastSweep = now
	for key, v := range s.visitors {
		if now.Sub(v.lastSeen) >= idleTTL {
			delete(s.visitors, key)
		}
	}
}

// NewRateLimiter returns middleware that answers 429 with a Retry-After header once a key
// has used up its bucket. State is in memory, so each server process counts on its own.
func NewRateLimiter(limit RateLimit, key KeyFunc) gin.HandlerFunc {
	return newRateLimiter(limit, key, time.Now)
}

func newRateLimiter(limit RateLimit, key KeyFunc, now func() time.Time) gin.HandlerFunc {
	store := newLimiterStore(limit, now)
	return func(c *gin.Context) {
		ok, retryAfter := store.allow(key(c))
		if ok {
			c.Next()
			return
		}
		seconds := int(math.Ceil(retryAfter.Seconds()))
		c.Header("Retry-After", strconv.Itoa(max(seconds, 1)))
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "Too many requests, try again later"})
	}
}

// ClientIPKey counts requests per client IP. Put it on public routes, where there is no user yet.
func ClientIPKey(c *gin.Context) string { return c.ClientIP() }
