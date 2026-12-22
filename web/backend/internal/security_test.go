package internal

import (
	"backend/config"
	"backend/logger"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

const testSecret = "test-secret"

// newTestBackend is a backend on a temporary DB; edit, if given, changes the
// config first.
func newTestBackend(t *testing.T, edit func(cfg *config.Config)) *backend {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		Backend: config.BackendIE{
			Username:         "admin",
			Password:         "0000",
			JWT:              config.JWTIE{Secret: testSecret, ExpiresIn: time.Hour},
			Db:               config.DbIE{Type: "bbolt", Path: filepath.Join(t.TempDir(), "test.db")},
			FrontendFilePath: t.TempDir(),
		},
		Logger: config.LoggerIE{Level: "error"},
	}
	if edit != nil {
		edit(cfg)
	}
	b := NewBackend(cfg, logger.NewBackendLogger("error", "", true))
	if b == nil {
		t.Fatal("NewBackend returned nil")
	}
	t.Cleanup(b.Processor.Release)
	return b
}

// client is a tiny cookie-keeping browser for b's router.
type client struct {
	t       *testing.T
	b       *backend
	cookies map[string]*http.Cookie
	remote  string
	headers map[string]string
}

func newClient(t *testing.T, b *backend) *client {
	return &client{t: t, b: b, cookies: map[string]*http.Cookie{}, remote: "192.0.2.1:1234", headers: map[string]string{}}
}

// do sends a request; csrf "" sends the CSRF cookie's value (or nothing
// before sign-in), "-" sends no header, anything else is sent as is.
func (cl *client) do(method, path, body, csrf string) *httptest.ResponseRecorder {
	cl.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = cl.remote
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range cl.headers {
		req.Header.Set(k, v)
	}
	switch csrf {
	case "":
		if c := cl.cookies[csrfCookie]; c != nil {
			req.Header.Set(csrfHeader, c.Value)
		}
	case "-":
	default:
		req.Header.Set(csrfHeader, csrf)
	}
	for _, c := range cl.cookies {
		if strings.HasPrefix(path, c.Path) {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	w := httptest.NewRecorder()
	cl.b.router.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(cl.cookies, c.Name)
		} else {
			cl.cookies[c.Name] = c
		}
	}
	return w
}

func (cl *client) login(username, password string) *httptest.ResponseRecorder {
	cl.t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	return cl.do(http.MethodPost, "/api/login", string(body), "anonymous")
}

func TestNoCorsHeaders(t *testing.T) {
	b := newTestBackend(t, nil)
	cl := newClient(t, b)
	cl.headers["Origin"] = "https://evil.example"
	for _, method := range []string{http.MethodGet, http.MethodOptions} {
		w := cl.do(method, "/api/me", "", "-")
		for k := range w.Header() {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Fatalf("%s answered %s", method, k)
			}
		}
		if method == http.MethodOptions && w.Code == http.StatusNoContent {
			t.Fatal("OPTIONS preflight answered 204")
		}
	}
}

func TestSecurityHeadersEverywhere(t *testing.T) {
	b := newTestBackend(t, nil)
	cl := newClient(t, b)
	for _, path := range []string{"/api/me", "/", "/some/page"} {
		w := cl.do(http.MethodGet, path, "", "-")
		for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
			if w.Header().Get(h) == "" {
				t.Fatalf("%s: missing %s", path, h)
			}
		}
		if w.Header().Get("Strict-Transport-Security") != "" {
			t.Fatalf("%s: HSTS over plain http", path)
		}
	}
}

func TestHSTSOnlyFromTrustedProxy(t *testing.T) {
	b := newTestBackend(t, func(cfg *config.Config) { cfg.Backend.TrustedProxies = []string{"10.0.0.0/8"} })
	cl := newClient(t, b)
	cl.headers["X-Forwarded-Proto"] = "https"
	if w := cl.do(http.MethodGet, "/", "", "-"); w.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS from an untrusted peer's X-Forwarded-Proto")
	}
	cl.remote = "10.1.2.3:4444"
	if w := cl.do(http.MethodGet, "/", "", "-"); w.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("no HSTS behind a trusted proxy over https")
	}
}

func TestParseTrustedProxies(t *testing.T) {
	p, err := parseTrustedProxies([]string{"10.0.0.0/8", " 127.0.0.1 ", ""})
	if err != nil || len(p) != 2 || !p.trusts("10.9.9.9:1") || !p.trusts("127.0.0.1:2") || p.trusts("192.0.2.1:3") {
		t.Fatalf("parsed %v, %v", p, err)
	}
	if _, err := parseTrustedProxies([]string{"not-an-ip"}); err == nil {
		t.Fatal("accepted a bad entry")
	}
}
