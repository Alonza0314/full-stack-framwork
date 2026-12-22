package config

import "time"

type Config struct {
	Backend BackendIE `yaml:"backend" valid:"required"`
	Logger  LoggerIE  `yaml:"logger" valid:"required"`
}

type BackendIE struct {
	Username string `yaml:"username" valid:"required"`
	Password string `yaml:"password" valid:"required"`

	Port int `yaml:"port" valid:"required"`

	JWT JWTIE `yaml:"jwt" valid:"required"`

	Db DbIE `yaml:"db" valid:"required"`

	FrontendFilePath string `yaml:"frontendFilePath" valid:"required"`

	// TrustedProxies lists the reverse proxies (IPs or CIDRs) whose
	// X-Forwarded-For / X-Real-IP (client IP for the rate limits) and
	// X-Forwarded-Proto (HSTS, Secure cookies) are believed. Empty: none,
	// the client IP is the TCP peer.
	TrustedProxies []string `yaml:"trustedProxies"`

	RateLimit RateLimitIE `yaml:"rateLimit"`
}

// RateLimitIE configures the in-memory sign-in rate limits. A zero (or
// missing) field takes its default (see WithDefaults).
type RateLimitIE struct {
	// POST /api/login: every attempt per client IP
	LoginPerIP    int           `yaml:"loginPerIP"`
	LoginIPWindow time.Duration `yaml:"loginIPWindow"`
	// POST /api/login: failed attempts per username (a success resets it)
	LoginFailuresPerUsername int           `yaml:"loginFailuresPerUsername"`
	LoginFailureWindow       time.Duration `yaml:"loginFailureWindow"`
}

// DefaultRateLimit is used for every field left at zero.
var DefaultRateLimit = RateLimitIE{
	LoginPerIP:               20,
	LoginIPWindow:            time.Minute,
	LoginFailuresPerUsername: 5,
	LoginFailureWindow:       15 * time.Minute,
}

// WithDefaults returns r with every zero or negative field replaced by its
// DefaultRateLimit value.
func (r RateLimitIE) WithDefaults() RateLimitIE {
	d := DefaultRateLimit
	pickInt := func(v, def int) int {
		if v > 0 {
			return v
		}
		return def
	}
	pickDur := func(v, def time.Duration) time.Duration {
		if v > 0 {
			return v
		}
		return def
	}
	return RateLimitIE{
		LoginPerIP:               pickInt(r.LoginPerIP, d.LoginPerIP),
		LoginIPWindow:            pickDur(r.LoginIPWindow, d.LoginIPWindow),
		LoginFailuresPerUsername: pickInt(r.LoginFailuresPerUsername, d.LoginFailuresPerUsername),
		LoginFailureWindow:       pickDur(r.LoginFailureWindow, d.LoginFailureWindow),
	}
}

type JWTIE struct {
	Secret string `yaml:"secret" valid:"required"`
	// ExpiresIn is the access token (session cookie) lifetime: keep it short,
	// the page renews it with the refresh token
	ExpiresIn time.Duration `yaml:"expiresIn" valid:"required"`
	// RefreshExpiresIn is how long a sign-in lasts without signing in again.
	// Missing or zero: DefaultRefreshExpiresIn
	RefreshExpiresIn time.Duration `yaml:"refreshExpiresIn"`
}

// DefaultRefreshExpiresIn is the refresh token lifetime when none is set.
const DefaultRefreshExpiresIn = 30 * 24 * time.Hour

// RefreshLifetime is RefreshExpiresIn, or its default when not set.
func (j JWTIE) RefreshLifetime() time.Duration {
	if j.RefreshExpiresIn > 0 {
		return j.RefreshExpiresIn
	}
	return DefaultRefreshExpiresIn
}

type DbIE struct {
	Type string `yaml:"type" valid:"required"`
	Path string `yaml:"path"`
}

type LoggerIE struct {
	Level string `yaml:"level" valid:"required"`
}
