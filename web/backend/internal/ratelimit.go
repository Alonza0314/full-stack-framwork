package internal

import (
	"backend/config"
	"backend/model"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// maxLimiterKeys caps the keys one limiter tracks, so a flood of distinct
// usernames or IPs cannot grow memory without bound. Expired keys are swept
// first; when the cap is still reached, new keys are not tracked (the
// limiter fails open for them) rather than evicting keys that are counting.
const maxLimiterKeys = 100_000

// limiter is an in-memory fixed-window counter per key (client IP,
// username): a window starts at a key's first hit and lasts
// `window`; once `limit` hits are in it, the key is blocked until the
// window ends. One process only: with several instances each counts alone.
type limiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	entries   map[string]*limiterEntry
	lastSweep time.Time
	now       func() time.Time
}

type limiterEntry struct {
	count   int
	resetAt time.Time
}

func newLimiter(limit int, window time.Duration) *limiter {
	return &limiter{
		limit:   limit,
		window:  window,
		entries: map[string]*limiterEntry{},
		now:     time.Now,
	}
}

// sweep drops expired keys, at most once per window (the caller holds mu).
// Lazy: it runs on the limiter's own calls, no goroutine needed.
func (l *limiter) sweep(now time.Time, force bool) {
	if !force && now.Sub(l.lastSweep) < l.window {
		return
	}
	for k, e := range l.entries {
		if !now.Before(e.resetAt) {
			delete(l.entries, k)
		}
	}
	l.lastSweep = now
}

// live returns key's entry if its window is still open (the caller holds mu).
func (l *limiter) live(key string, now time.Time) *limiterEntry {
	e, ok := l.entries[key]
	if !ok {
		return nil
	}
	if !now.Before(e.resetAt) {
		delete(l.entries, key)
		return nil
	}
	return e
}

// blockedLocked reports whether key has used up its window, and how long
// until it may try again (the caller holds mu).
func (l *limiter) blockedLocked(key string, now time.Time) (bool, time.Duration) {
	if e := l.live(key, now); e != nil && e.count >= l.limit {
		return true, e.resetAt.Sub(now)
	}
	return false, 0
}

// hitLocked counts one attempt for key (the caller holds mu).
func (l *limiter) hitLocked(key string, now time.Time) {
	if e := l.live(key, now); e != nil {
		e.count++
		return
	}
	if len(l.entries) >= maxLimiterKeys {
		l.sweep(now, true)
		if len(l.entries) >= maxLimiterKeys {
			return
		}
	}
	l.entries[key] = &limiterEntry{count: 1, resetAt: now.Add(l.window)}
}

// allow counts an attempt and reports whether it is within the limit, in
// one step (concurrent attempts cannot slip past the limit); an attempt
// over the limit is not counted and the wait is returned.
func (l *limiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now, false)
	if blocked, wait := l.blockedLocked(key, now); blocked {
		return false, wait
	}
	l.hitLocked(key, now)
	return true, 0
}

// undo takes back one attempt counted by allow, for an outcome that did not
// count as a failure (e.g. a request refused before the password was
// checked).
func (l *limiter) undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.live(key, l.now()); e != nil && e.count > 0 {
		e.count--
	}
}

// reset forgets key (e.g. a successful sign-in clears its failures).
func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// rateLimits are the limiters of the sign-in endpoint.
type rateLimits struct {
	loginIP   *limiter // every login attempt, per client IP
	loginUser *limiter // failed logins, per lowercased username (counted up front, taken back unless the password was wrong)
}

func newRateLimits(cfg config.RateLimitIE) *rateLimits {
	cfg = cfg.WithDefaults()
	return &rateLimits{
		loginIP:   newLimiter(cfg.LoginPerIP, cfg.LoginIPWindow),
		loginUser: newLimiter(cfg.LoginFailuresPerUsername, cfg.LoginFailureWindow),
	}
}

// usernameKey is the per-username limiter key: "Admin" and "admin" share
// one counter.
func usernameKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// retryAfterSeconds rounds a wait up to whole seconds (at least 1).
func retryAfterSeconds(wait time.Duration) int {
	return max(1, int(math.Ceil(wait.Seconds())))
}

func errTooManyRequests() *model.ErrorDetail {
	return &model.ErrorDetail{
		HttpStatus: http.StatusTooManyRequests,
		Detail:     "Too many attempts; try again later",
	}
}

// abortTooManyRequests answers 429 with Retry-After.
func abortTooManyRequests(c *gin.Context, wait time.Duration) {
	c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(wait)))
	abortWithError(c, errTooManyRequests())
}
