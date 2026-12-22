package internal

import (
	"backend/config"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestLimiterWindow(t *testing.T) {
	l := newLimiter(2, time.Minute)
	now := time.Unix(1000, 0)
	l.now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		if ok, _ := l.allow("k"); !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if ok, wait := l.allow("k"); ok || wait != time.Minute {
		t.Fatalf("third attempt: %v, wait %v", ok, wait)
	}
	now = now.Add(time.Minute)
	if ok, _ := l.allow("k"); !ok {
		t.Fatal("refused after the window")
	}
}

func TestLimiterConcurrentAllow(t *testing.T) {
	l := newLimiter(5, time.Minute)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := l.allow("k"); ok {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 5 {
		t.Fatalf("%d allowed, want 5", allowed)
	}
}

func TestLoginRateLimitPerUsername(t *testing.T) {
	b := newTestBackend(t, func(cfg *config.Config) {
		cfg.Backend.RateLimit = config.RateLimitIE{LoginFailuresPerUsername: 3, LoginPerIP: 100}
	})
	cl := newClient(t, b)
	for i := 0; i < 3; i++ {
		if w := cl.login("Admin", "wrong"); w.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d", i+1, w.Code)
		}
	}
	// even the right password is refused now, for any spelling of the name
	w := cl.login("admin", "0000")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("after 3 failures: %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestLoginSuccessResetsFailures(t *testing.T) {
	b := newTestBackend(t, func(cfg *config.Config) {
		cfg.Backend.RateLimit = config.RateLimitIE{LoginFailuresPerUsername: 3, LoginPerIP: 100}
	})
	cl := newClient(t, b)
	cl.login("admin", "wrong")
	cl.login("admin", "wrong")
	if w := cl.login("admin", "0000"); w.Code != http.StatusOK {
		t.Fatalf("login: %d", w.Code)
	}
	cl.login("admin", "wrong")
	cl.login("admin", "wrong")
	if w := cl.login("admin", "0000"); w.Code != http.StatusOK {
		t.Fatalf("failures were not reset by the success: %d", w.Code)
	}
}

func TestLoginRateLimitPerIP(t *testing.T) {
	b := newTestBackend(t, func(cfg *config.Config) {
		cfg.Backend.RateLimit = config.RateLimitIE{LoginPerIP: 2}
		cfg.Backend.TrustedProxies = []string{"10.0.0.1"}
	})
	cl := newClient(t, b)
	cl.login("admin", "0000")
	cl.login("admin", "0000")
	if w := cl.login("admin", "0000"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("third attempt from one IP: %d", w.Code)
	}
	// an untrusted peer cannot pick another IP with X-Forwarded-For
	cl.headers["X-Forwarded-For"] = "198.51.100.7"
	if w := cl.login("admin", "0000"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed X-Forwarded-For: %d", w.Code)
	}
	// behind the trusted proxy each client counts alone
	other := newClient(t, b)
	other.remote = "10.0.0.1:1"
	other.headers["X-Forwarded-For"] = "198.51.100.8"
	if w := other.login("admin", "0000"); w.Code != http.StatusOK {
		t.Fatalf("another client behind the proxy: %d", w.Code)
	}
}

func TestRateLimitDefaults(t *testing.T) {
	if got := (config.RateLimitIE{LoginPerIP: 7}).WithDefaults(); got.LoginPerIP != 7 || got.LoginFailuresPerUsername != config.DefaultRateLimit.LoginFailuresPerUsername {
		t.Fatalf("defaults: %+v", got)
	}
}
