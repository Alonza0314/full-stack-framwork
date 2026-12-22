package internal

import (
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/gin-gonic/gin"
)

// contentSecurityPolicy fits the built SPA:
//   - scripts only from this origin (Vite emits module files, no inline script)
//   - styles from this origin plus inline ones (React style props)
//   - fonts from this origin and data: (self-host fonts, e.g. @fontsource)
//   - images from this origin, data: and blob:
//   - API calls to this origin only ('self' covers same-origin ws:/wss: too)
//   - never framed, no plugins, no <base> or form posts elsewhere
//
// Loading anything from another origin (a CDN, analytics, ...) means adding
// it here.
var contentSecurityPolicy = strings.Join([]string{
	"default-src 'self'",
	"script-src 'self'",
	"style-src 'self' 'unsafe-inline'",
	"font-src 'self' data:",
	"img-src 'self' data: blob:",
	"connect-src 'self'",
	"media-src 'self' blob:",
	"worker-src 'self' blob:",
	"manifest-src 'self'",
	"object-src 'none'",
	"base-uri 'self'",
	"form-action 'self'",
	"frame-ancestors 'none'",
}, "; ")

// hstsValue: one year; no includeSubDomains / preload, which would bind
// every other site on the operator's domain to HTTPS too.
const hstsValue = "max-age=31536000"

// trustedProxies is the parsed backend.trustedProxies.
type trustedProxies []netip.Prefix

// parseTrustedProxies accepts IPs ("10.0.0.1", "::1") and CIDRs
// ("172.16.0.0/12"), like gin's SetTrustedProxies.
func parseTrustedProxies(entries []string) (trustedProxies, error) {
	out := make(trustedProxies, 0, len(entries))
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy %q: %v", entry, err)
			}
			out = append(out, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q: %v", entry, err)
		}
		out = append(out, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
	}
	return out, nil
}

// strings returns the prefixes as gin's SetTrustedProxies takes them; nil
// (trust nobody) when there are none.
func (t trustedProxies) strings() []string {
	if len(t) == 0 {
		return nil
	}
	out := make([]string, len(t))
	for i, prefix := range t {
		out[i] = prefix.String()
	}
	return out
}

// trusts reports whether the TCP peer remoteAddr ("ip:port") is a trusted proxy.
func (t trustedProxies) trusts(remoteAddr string) bool {
	if len(t) == 0 {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range t {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// isHTTPS reports whether the client reached us over HTTPS: TLS on this
// connection, or X-Forwarded-Proto: https from a trusted proxy.
func (t trustedProxies) isHTTPS(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	if !t.trusts(c.Request.RemoteAddr) {
		return false
	}
	proto := c.GetHeader("X-Forwarded-Proto")
	if i := strings.IndexByte(proto, ','); i >= 0 {
		// several proxies: the first one is the one the client talked to
		proto = proto[:i]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// securityHeaders sets the security headers on every response (API and
// the static frontend). HSTS only goes out over HTTPS, so plain-http
// local runs are never pinned to HTTPS.
func securityHeaders(proxies trustedProxies) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		if proxies.isHTTPS(c) {
			h.Set("Strict-Transport-Security", hstsValue)
		}
		c.Next()
	}
}
