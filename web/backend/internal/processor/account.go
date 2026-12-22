package processor

import (
	"backend/model"
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/free-ran-ue/util"
)

// TokenTypeClaim tells the two kinds of sign-in JWT apart: an access token
// (TokenTypeAccess, the session cookie, short-lived) or a refresh token
// (TokenTypeRefresh, only good for POST /api/auth/refresh).
const (
	TokenTypeClaim   = "typ"
	TokenTypeAccess  = "access"
	TokenTypeRefresh = "refresh"
)

func errUnauthorized(detail string) *model.ErrorDetail {
	return &model.ErrorDetail{HttpStatus: http.StatusUnauthorized, Detail: detail}
}

// ErrInvalidCredentials is the Detail of a wrong username or password (the
// only failure the per-username rate limit counts).
const ErrInvalidCredentials = "Invalid username or incorrect password"

func (p *Processor) Login(req *model.RequestLogin) (*model.Session, *model.ErrorDetail) {
	p.ProcLog.Debugf("Processing login for username: %s", req.Username)

	// constant time, so the answer's timing does not hint at the credentials
	userOK := subtle.ConstantTimeCompare([]byte(req.Username), []byte(p.username)) == 1
	passOK := subtle.ConstantTimeCompare([]byte(req.Password), []byte(p.password)) == 1
	if !userOK || !passOK {
		return nil, errUnauthorized(ErrInvalidCredentials)
	}
	return p.issueSession(p.username)
}

// RefreshSession issues a new session for the subject of a valid refresh
// token, as long as that account still exists (the configured username).
func (p *Processor) RefreshSession(subject string) (*model.Session, *model.ErrorDetail) {
	if subtle.ConstantTimeCompare([]byte(subject), []byte(p.username)) != 1 {
		return nil, errUnauthorized("Invalid token: unknown account")
	}
	return p.issueSession(subject)
}

// AccountExists reports whether subject (from a valid access token) is
// still the configured account.
func (p *Processor) AccountExists(subject string) bool {
	return subtle.ConstantTimeCompare([]byte(subject), []byte(p.username)) == 1
}

// RefreshExpiresIn is the refresh token lifetime (the refresh and CSRF
// cookies live as long).
func (p *Processor) RefreshExpiresIn() time.Duration {
	return p.jwtRefreshExpiresIn
}

// issueSession signs an access token and a refresh token for subject.
func (p *Processor) issueSession(subject string) (*model.Session, *model.ErrorDetail) {
	access, err := util.CreateJWT(p.jwtSecret, subject, p.jwtExpiresIn, map[string]any{TokenTypeClaim: TokenTypeAccess})
	if err != nil {
		p.ProcLog.Errorf("Failed to create JWT for %s: %v", subject, err)
		return nil, &model.ErrorDetail{HttpStatus: http.StatusInternalServerError, Detail: "Failed to create JWT"}
	}
	refresh, err := util.CreateJWT(p.jwtSecret, subject, p.jwtRefreshExpiresIn, map[string]any{TokenTypeClaim: TokenTypeRefresh})
	if err != nil {
		p.ProcLog.Errorf("Failed to create refresh JWT for %s: %v", subject, err)
		return nil, &model.ErrorDetail{HttpStatus: http.StatusInternalServerError, Detail: "Failed to create JWT"}
	}
	return &model.Session{Subject: subject, AccessToken: access, RefreshToken: refresh}, nil
}
