package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time { return f.t }

func limitedRouter(limit RateLimit, clock *fakeClock) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	byHeader := func(c *gin.Context) string { return c.GetHeader("X-User") }
	router.Use(newRateLimiter(limit, byHeader, clock.now))
	router.POST("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	return router
}

func hit(router *gin.Engine, user string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.Header.Set("X-User", user)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRateLimiterRejectsAfterBurstWithRetryAfter(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	router := limitedRouter(RateLimit{Every: 6 * time.Second, Burst: 2}, clock)

	for i := 0; i < 2; i++ {
		if rec := hit(router, "a"); rec.Code != http.StatusOK {
			t.Fatalf("request %d inside the burst = %d, want 200", i+1, rec.Code)
		}
	}
	rec := hit(router, "a")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request over the burst = %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "6" {
		t.Errorf("Retry-After = %q, want 6", got)
	}
}

func TestRateLimiterRefillsOverTimeAndRejectionsCostNothing(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	router := limitedRouter(RateLimit{Every: 6 * time.Second, Burst: 1}, clock)

	hit(router, "a")
	for i := 0; i < 5; i++ { // hammering while blocked must not push the recovery further away
		if rec := hit(router, "a"); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("blocked request = %d, want 429", rec.Code)
		}
	}
	clock.t = clock.t.Add(6 * time.Second)
	if rec := hit(router, "a"); rec.Code != http.StatusOK {
		t.Errorf("after one refill interval = %d, want 200", rec.Code)
	}
}

func TestRateLimiterCountsKeysSeparately(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	router := limitedRouter(RateLimit{Every: time.Minute, Burst: 1}, clock)

	hit(router, "a")
	if rec := hit(router, "a"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request from a = %d, want 429", rec.Code)
	}
	if rec := hit(router, "b"); rec.Code != http.StatusOK {
		t.Errorf("first request from b = %d, want 200 (a's usage must not count against b)", rec.Code)
	}
}

func TestLimiterStoreForgetsIdleKeys(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	store := newLimiterStore(RateLimit{Every: time.Minute, Burst: 1}, clock.now)

	store.allow("old")
	clock.t = clock.t.Add(idleTTL + time.Second)
	store.allow("new")

	if _, ok := store.visitors["old"]; ok {
		t.Error("idle key was not swept")
	}
	if _, ok := store.visitors["new"]; !ok {
		t.Error("active key was swept")
	}
}
