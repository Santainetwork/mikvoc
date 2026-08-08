package middleware

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// RateLimiter provides per-IP rate limiting for upload endpoints.
type RateLimiter struct {
	mu        sync.RWMutex
	limiters  map[string]*combinedLimiter
	config    RateLimitConfig
	idleTTL   time.Duration
	stopCh    chan struct{}
	closeOnce sync.Once
}

// RateLimitConfig defines rate limiting parameters.
type RateLimitConfig struct {
	UploadsPerMinute   int
	UploadsPerHour     int
	MaxBurstMultiplier int
}

// DefaultRateLimitConfig returns standard rate limits for upload endpoints.
func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		UploadsPerMinute:   10,
		UploadsPerHour:     100,
		MaxBurstMultiplier: 2,
	}
}

// sanitize clamps non-positive limits to 1 (fail-closed minimum) and a
// non-positive burst multiplier to 1, so misconfiguration cannot panic
// rate.NewLimiter or silently disable enforcement.
func (c RateLimitConfig) sanitize() RateLimitConfig {
	if c.UploadsPerMinute <= 0 {
		c.UploadsPerMinute = 1
	}
	if c.UploadsPerHour <= 0 {
		c.UploadsPerHour = 1
	}
	if c.MaxBurstMultiplier <= 0 {
		c.MaxBurstMultiplier = 1
	}
	return c
}

// perSecondLimit converts "events per period" into a rate.Limit (events/sec).
func perSecondLimit(events int, period time.Duration) rate.Limit {
	if events <= 0 {
		return 0
	}
	return rate.Limit(float64(events) / period.Seconds())
}

// NewRateLimiter creates a new rate limiter with default configuration.
func NewRateLimiter() *RateLimiter {
	return NewRateLimiterWithConfig(DefaultRateLimitConfig())
}

// NewRateLimiterWithConfig creates a rate limiter with custom configuration.
func NewRateLimiterWithConfig(config RateLimitConfig) *RateLimiter {
	cfg := config.sanitize()
	rl := &RateLimiter{
		limiters: make(map[string]*combinedLimiter),
		config:   cfg,
		idleTTL:  cleanupIdleTTL(cfg),
		stopCh:   make(chan struct{}),
	}
	go rl.cleanup()
	return rl
}

// Close stops the cleanup goroutine. Safe to call multiple times.
func (rl *RateLimiter) Close() {
	rl.closeOnce.Do(func() {
		close(rl.stopCh)
	})
}

// Allow checks if the request from given IP should be allowed.
func (rl *RateLimiter) Allow(ip string) bool {
	if ip == "" || ip == "unknown" {
		ip = "anonymous"
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	limiter, exists := rl.limiters[ip]
	if !exists {
		minute := rate.NewLimiter(perSecondLimit(rl.config.UploadsPerMinute, time.Minute), rl.config.UploadsPerMinute*rl.config.MaxBurstMultiplier)
		hour := rate.NewLimiter(perSecondLimit(rl.config.UploadsPerHour, time.Hour), rl.config.UploadsPerHour*rl.config.MaxBurstMultiplier)
		limiter = &combinedLimiter{
			minute:      minute,
			hour:        hour,
			lastUsed:    time.Now(),
			minuteBurst: float64(minute.Burst()),
			hourBurst:   float64(hour.Burst()),
		}
		rl.limiters[ip] = limiter
	}

	return limiter.Allow()
}

// Cleanup removes expired entries to prevent memory leaks.
func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-rl.stopCh:
			return
		case <-ticker.C:
			rl.mu.Lock()
			now := time.Now()
			for ip, limiter := range rl.limiters {
				limiter.mu.Lock()
				isExpired := limiter.expired(now, rl.idleTTL)
				limiter.mu.Unlock()

				if isExpired {
					delete(rl.limiters, ip)
				}
			}
			rl.mu.Unlock()
		}
	}
}

// combinedLimiter combines minute and hour rate limits using an AND approach.
type combinedLimiter struct {
	mu          sync.Mutex
	minute      *rate.Limiter
	hour        *rate.Limiter
	lastUsed    time.Time
	minuteBurst float64
	hourBurst   float64
}

// expired reports whether the limiter may be deleted. Callers must hold
// cl.mu. A limiter is only forgettable after it has been idle longer than
// idleTTL AND both token buckets have fully refilled; deleting earlier
// would reset the slower bucket's quota.
func (cl *combinedLimiter) expired(now time.Time, idleTTL time.Duration) bool {
	if now.Sub(cl.lastUsed) <= idleTTL {
		return false
	}
	return cl.minute.Tokens() >= cl.minuteBurst && cl.hour.Tokens() >= cl.hourBurst
}

// cleanupIdleTTL is the minimum idle time before a limiter can be
// forgotten: at least one hour, and at least the full refill time of the
// slowest bucket (burst capacity at the configured rate).
func cleanupIdleTTL(cfg RateLimitConfig) time.Duration {
	ttl := time.Hour
	refill := func(events int, period time.Duration) time.Duration {
		if events <= 0 {
			return 0
		}
		return time.Duration(float64(events*cfg.MaxBurstMultiplier) / (float64(events) / period.Seconds()) * float64(time.Second))
	}
	if m := refill(cfg.UploadsPerMinute, time.Minute); m > ttl {
		ttl = m
	}
	if h := refill(cfg.UploadsPerHour, time.Hour); h > ttl {
		ttl = h
	}
	return ttl
}

// rateLimitClientIP derives the client address from the direct peer only.
// X-Forwarded-For is intentionally not trusted here: a spoofed header must
// not create a fresh rate-limit bucket.
func rateLimitClientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func (cl *combinedLimiter) Allow() bool {
	cl.mu.Lock()
	defer cl.mu.Unlock()

	cl.lastUsed = time.Now()

	// Check both buckets without consuming, so a rejected request does not
	// burn a token from the other bucket.
	if cl.minute.Tokens() < 1 || cl.hour.Tokens() < 1 {
		return false
	}
	return cl.minute.Allow() && cl.hour.Allow()
}

// waitFor returns the time until the limiter accumulates one full token,
// without mutating limiter state.
func waitFor(l *rate.Limiter) time.Duration {
	tokens := l.Tokens()
	if tokens >= 1 {
		return 0
	}
	need := 1 - tokens
	perSec := float64(l.Limit())
	if perSec <= 0 {
		return time.Hour
	}
	return time.Duration(need/perSec*float64(time.Second)) + time.Nanosecond
}

// GetWaitTime calculates how long to wait before next allowed request.
func (rl *RateLimiter) GetWaitTime(ip string) time.Duration {
	if ip == "" || ip == "unknown" {
		ip = "anonymous"
	}

	rl.mu.RLock()
	limiter, exists := rl.limiters[ip]
	rl.mu.RUnlock()

	if !exists {
		return 0
	}

	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	wait := waitFor(limiter.minute)
	if hw := waitFor(limiter.hour); hw > wait {
		wait = hw
	}
	if wait < time.Second {
		wait = time.Second
	}
	return wait
}

// RateLimitMiddleware wraps HTTP handlers with rate limiting.
func (rl *RateLimiter) RateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := rateLimitClientIP(r)

		if !rl.Allow(ip) {
			waitTime := rl.GetWaitTime(ip)

			w.Header().Set("Retry-After", formatRetryAfter(waitTime))
			w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d/minute", rl.config.UploadsPerMinute))
			w.Header().Set("X-RateLimit-Remaining", "0")

			if r.Method == http.MethodPost {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				w.Write([]byte(`{"error":"rate_limit_exceeded","message":"Too many requests. Please try again later."}`))
				return
			}

			http.Error(w, "429 Too Many Requests", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// UploadEndpointLimiter specifically handles upload endpoint rate limiting.
func (rl *RateLimiter) UploadEndpointLimiter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only apply to POST requests on template endpoints
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}

		path := r.URL.Path
		if !isTemplatePath(path) {
			next.ServeHTTP(w, r)
			return
		}

		ip := rateLimitClientIP(r)
		if !rl.Allow(ip) {
			retryAfter := int(rl.GetWaitTime(ip).Seconds())
			if retryAfter < 1 {
				retryAfter = 1
			}

			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d/minute", rl.config.UploadsPerMinute))

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(fmt.Sprintf(`{"error":"upload_rate_limit_exceeded","message":"You have exceeded the upload limit. Please try again in %d seconds."}`, retryAfter)))
			return
		}

		next.ServeHTTP(w, r)
	})
}

func isTemplatePath(path string) bool {
	return path == "/template" ||
		strings.HasPrefix(path, "/template/") ||
		path == "/hotspot/upload" ||
		strings.HasPrefix(path, "/hotspot/upload/") ||
		path == "/assets/logo" ||
		path == "/assets/background"
}

func formatRetryAfter(duration time.Duration) string {
	seconds := int(duration.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds)
}

// RateLimiterStats returns current rate limit statistics for monitoring.
func (rl *RateLimiter) RateLimiterStats(ip string) map[string]interface{} {
	rl.mu.RLock()
	defer rl.mu.RUnlock()

	stats := make(map[string]interface{})
	stats["ip"] = ip

	if limiter, exists := rl.limiters[ip]; exists {
		limiter.mu.Lock()
		defer limiter.mu.Unlock()

		minuteTokens := float64(limiter.minute.Tokens())
		hourTokens := float64(limiter.hour.Tokens())

		stats["minute_remaining"] = minuteTokens
		stats["hour_remaining"] = hourTokens
		stats["has_limiter"] = true
	} else {
		stats["has_limiter"] = false
	}

	return stats
}
