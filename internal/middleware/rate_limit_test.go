package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestRateLimitDefaultConfig(t *testing.T) {
	c := DefaultRateLimitConfig()
	if c.UploadsPerMinute != 10 {
		t.Fatalf("UploadsPerMinute = %d, want 10", c.UploadsPerMinute)
	}
	if c.UploadsPerHour != 100 {
		t.Fatalf("UploadsPerHour = %d, want 100", c.UploadsPerHour)
	}
	if c.MaxBurstMultiplier != 2 {
		t.Fatalf("MaxBurstMultiplier = %d, want 2", c.MaxBurstMultiplier)
	}
}

func TestRateLimitFirstRequestConsumesToken(t *testing.T) {
	rl := NewRateLimiterWithConfig(RateLimitConfig{
		UploadsPerMinute:   2,
		UploadsPerHour:     100,
		MaxBurstMultiplier: 1,
	})
	defer rl.Close()

	ip := "10.0.0.1"
	if !rl.Allow(ip) {
		t.Fatal("first request rejected; creation must consume a token")
	}
	if !rl.Allow(ip) {
		t.Fatal("second request rejected; burst 2 expected")
	}
	if rl.Allow(ip) {
		t.Fatal("third request allowed; limit 2/minute burst 1 must reject")
	}
}

func TestRateLimitHourBucketRate(t *testing.T) {
	// minute limit huge, hour limit tiny: rejects must come from hour bucket.
	rl := NewRateLimiterWithConfig(RateLimitConfig{
		UploadsPerMinute:   100000,
		UploadsPerHour:     2,
		MaxBurstMultiplier: 1,
	})
	defer rl.Close()

	ip := "10.0.0.2"
	if !rl.Allow(ip) || !rl.Allow(ip) {
		t.Fatal("first two requests must pass hour burst of 2")
	}
	if rl.Allow(ip) {
		t.Fatal("third request allowed; hour bucket of 2 must reject")
	}

	wait := rl.GetWaitTime(ip)
	// Correct rate: 2/hour => 1 token per 30 min. 60x bug would need
	// far more than 2 requests to drain burst, and wait would be ~30s.
	if wait < 100*time.Second {
		t.Fatalf("hour wait = %v, want >= 100s (rate looks 60x too high)", wait)
	}
}

func TestRateLimitGetWaitTimePositive(t *testing.T) {
	rl := NewRateLimiterWithConfig(RateLimitConfig{
		UploadsPerMinute:   1,
		UploadsPerHour:     100,
		MaxBurstMultiplier: 1,
	})
	defer rl.Close()

	ip := "10.0.0.3"
	if !rl.Allow(ip) {
		t.Fatal("first request rejected")
	}
	if rl.Allow(ip) {
		t.Fatal("second request allowed")
	}
	wait := rl.GetWaitTime(ip)
	if wait < time.Second {
		t.Fatalf("GetWaitTime = %v, want >= 1s for denied request", wait)
	}
	if wait > 61*time.Second {
		t.Fatalf("GetWaitTime = %v, want ~60s for 1/minute limit", wait)
	}

	if w := rl.GetWaitTime("203.0.113.99"); w != 0 {
		t.Fatalf("GetWaitTime unknown IP = %v, want 0", w)
	}
}

func TestRateLimitCloseIdempotent(t *testing.T) {
	rl := NewRateLimiter()
	rl.Close()
	rl.Close()
}

func TestRateLimitMiddlewareDenied(t *testing.T) {
	rl := NewRateLimiterWithConfig(RateLimitConfig{
		UploadsPerMinute:   2,
		UploadsPerHour:     100,
		MaxBurstMultiplier: 1,
	})
	defer rl.Close()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := rl.RateLimitMiddleware(next)

	req := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/upload", nil)
		r.RemoteAddr = "192.0.2.1:1234"
		return r
	}

	for i := 0; i < 2; i++ {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req())
		if rr.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i+1, rr.Code)
		}
	}

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req())
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("denied request: status = %d, want 429", rr.Code)
	}

	ra := rr.Header().Get("Retry-After")
	n, err := strconv.Atoi(ra)
	if err != nil || n < 1 {
		t.Fatalf("Retry-After = %q, want numeric >= 1", ra)
	}

	if got := rr.Header().Get("X-RateLimit-Limit"); got != "2/minute" {
		t.Fatalf("X-RateLimit-Limit = %q, want %q", got, "2/minute")
	}
	if got := rr.Header().Get("X-RateLimit-Done"); got != "" {
		t.Fatalf("X-RateLimit-Done = %q, want absent", got)
	}
}

func TestRateLimitMiddlewareIgnoresSpoofedXFF(t *testing.T) {
	rl := NewRateLimiterWithConfig(RateLimitConfig{
		UploadsPerMinute:   1,
		UploadsPerHour:     100,
		MaxBurstMultiplier: 1,
	})
	defer rl.Close()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := rl.RateLimitMiddleware(next)

	req := func(xff string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/upload", nil)
		r.RemoteAddr = "198.51.100.10:12345"
		r.Header.Set("X-Forwarded-For", xff)
		return r
	}

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req("1.1.1.1"))
	if rr.Code != http.StatusOK {
		t.Fatalf("first request: status = %d, want 200", rr.Code)
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req("2.2.2.2"))
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("second request with spoofed XFF: status = %d, want 429 (spoofed XFF must not create a fresh bucket)", rr.Code)
	}

	// Only one map entry must exist: spoofing must not grow the map.
	rl.mu.RLock()
	n := len(rl.limiters)
	rl.mu.RUnlock()
	if n != 1 {
		t.Fatalf("limiter map has %d entries, want 1 (XFF spoofing grew the map)", n)
	}
}

func TestCombinedLimiterExpired(t *testing.T) {
	newLimiter := func() *combinedLimiter {
		return &combinedLimiter{
			minute:      rate.NewLimiter(perSecondLimit(100, time.Minute), 100),
			hour:        rate.NewLimiter(perSecondLimit(2, time.Hour), 2),
			lastUsed:    time.Now(),
			minuteBurst: 100,
			hourBurst:   2,
		}
	}

	t.Run("idle over 1h but hour bucket not full", func(t *testing.T) {
		cl := newLimiter()
		// Drain both hourly tokens (2/hour => full refill takes 1h).
		if !cl.Allow() || !cl.Allow() {
			t.Fatal("setup: could not drain hourly burst of 2")
		}
		// Pretend last use was 61min ago; tokens() still reflects the
		// real-time drain, so the hour bucket is far from full.
		now := time.Now()
		cl.lastUsed = now.Add(-61 * time.Minute)
		if cl.expired(now, time.Hour) {
			t.Fatal("expired = true, want false: idle > TTL but hour bucket not refilled; deleting would reset hourly quota")
		}
	})

	t.Run("fully refilled and long idle is expired", func(t *testing.T) {
		cl := newLimiter()
		now := time.Now()
		cl.lastUsed = now.Add(-2 * time.Hour)
		if !cl.expired(now, time.Hour) {
			t.Fatal("expired = false, want true: buckets full and idle 2h")
		}
	})

	t.Run("within idle TTL is not expired", func(t *testing.T) {
		cl := newLimiter()
		now := time.Now()
		cl.lastUsed = now.Add(-30 * time.Minute)
		if cl.expired(now, time.Hour) {
			t.Fatal("expired = true, want false: idle 30min < TTL 1h")
		}
	})
}

func TestCleanupIdleTTL(t *testing.T) {
	// Default: 100/hour with burst 200 needs 2h to fully refill.
	if got := cleanupIdleTTL(DefaultRateLimitConfig()); got != 2*time.Hour {
		t.Fatalf("default cleanupIdleTTL = %v, want 2h", got)
	}
	// 1/hour burst 1 needs a full hour to refill; multiplier 4 needs 4h.
	cfg := RateLimitConfig{UploadsPerMinute: 1, UploadsPerHour: 1, MaxBurstMultiplier: 4}
	if got := cleanupIdleTTL(cfg.sanitize()); got != 4*time.Hour {
		t.Fatalf("cleanupIdleTTL = %v, want 4h (slowest bucket full refill)", got)
	}
}
