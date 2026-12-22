package internal

import (
	"backend/config"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSessionFlow(t *testing.T) {
	b := newTestBackend(t, nil)
	cl := newClient(t, b)

	if w := cl.do(http.MethodGet, "/api/me", "", "-"); w.Code != http.StatusUnauthorized {
		t.Fatalf("me before login: %d", w.Code)
	}
	w := cl.login("admin", "0000")
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	if body := w.Body.String(); body == "" || strings.Contains(body, cl.cookies[sessionCookie].Value) || strings.Contains(body, cl.cookies[refreshCookie].Value) {
		t.Fatalf("a token is in the body: %s", body)
	}
	for name, httpOnly := range map[string]bool{sessionCookie: true, refreshCookie: true, csrfCookie: false} {
		c := cl.cookies[name]
		if c == nil || c.HttpOnly != httpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure {
			t.Fatalf("cookie %s: %+v", name, c)
		}
	}
	if cl.cookies[refreshCookie].Path != refreshCookiePath {
		t.Fatalf("refresh cookie path %q", cl.cookies[refreshCookie].Path)
	}
	if w := cl.do(http.MethodGet, "/api/me", "", "-"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"admin"`) {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}

	// refresh: needs the account's CSRF token
	if w := cl.do(http.MethodPost, "/api/auth/refresh", "", "forged"); w.Code != http.StatusForbidden {
		t.Fatalf("refresh with a forged CSRF token: %d", w.Code)
	}
	old := cl.cookies[sessionCookie].Value
	time.Sleep(1100 * time.Millisecond) // a new iat, so a new token
	if w := cl.do(http.MethodPost, "/api/auth/refresh", "", ""); w.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", w.Code, w.Body)
	}
	if cl.cookies[sessionCookie].Value == old {
		t.Fatal("refresh kept the old access token")
	}

	// logout deletes the cookies
	if w := cl.do(http.MethodPost, "/api/logout", "", ""); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", w.Code)
	}
	if len(cl.cookies) != 0 {
		t.Fatalf("cookies after logout: %v", cl.cookies)
	}
	if w := cl.do(http.MethodGet, "/api/me", "", "-"); w.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", w.Code)
	}
}

func TestTokensAreNotInterchangeable(t *testing.T) {
	b := newTestBackend(t, nil)
	cl := newClient(t, b)
	cl.login("admin", "0000")
	// the refresh token is not a session; the access token cannot refresh
	cl.cookies[sessionCookie].Value, cl.cookies[refreshCookie].Value = cl.cookies[refreshCookie].Value, cl.cookies[sessionCookie].Value
	if w := cl.do(http.MethodGet, "/api/me", "", "-"); w.Code != http.StatusUnauthorized {
		t.Fatalf("refresh token as session: %d", w.Code)
	}
	if w := cl.do(http.MethodPost, "/api/auth/refresh", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("access token as refresh: %d", w.Code)
	}
	if _, ok := cl.cookies[refreshCookie]; ok {
		t.Fatal("a refused refresh kept the cookies")
	}
}

func TestCsrf(t *testing.T) {
	b := newTestBackend(t, nil)
	cl := newClient(t, b)
	// before sign-in: any value, but not none
	if w := cl.do(http.MethodPost, "/api/login", `{"username":"admin","password":"0000"}`, "-"); w.Code != http.StatusForbidden {
		t.Fatalf("login without the CSRF header: %d", w.Code)
	}
	cl.login("admin", "0000")
	// a cookie-carrying request with a missing or wrong token is refused
	if w := cl.do(http.MethodPost, "/api/logout", "", "-"); w.Code != http.StatusForbidden {
		t.Fatalf("logout without the header: %d", w.Code)
	}
	token := cl.cookies[csrfCookie].Value
	if !b.validCsrf("admin", token) || b.validCsrf("someone-else", token) || b.validCsrf("admin", token+"x") {
		t.Fatal("CSRF tokens are not bound to the account")
	}
}

func TestSessionCookiesSecureBehindHTTPSProxy(t *testing.T) {
	b := newTestBackend(t, func(cfg *config.Config) { cfg.Backend.TrustedProxies = []string{"10.0.0.1"} })
	cl := newClient(t, b)
	cl.remote = "10.0.0.1:5555"
	cl.headers["X-Forwarded-Proto"] = "https"
	cl.login("admin", "0000")
	for _, name := range []string{sessionCookie, refreshCookie, csrfCookie} {
		if c := cl.cookies[name]; c == nil || !c.Secure {
			t.Fatalf("cookie %s not Secure over https: %+v", name, c)
		}
	}
}
