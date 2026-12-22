package internal

import (
	"backend/internal/processor"
	"backend/model"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/free-ran-ue/util"
	"github.com/gin-gonic/gin"
)

// The browser session lives in cookies, never in JavaScript:
//   - sessionCookie: the access token (a short-lived JWT), HttpOnly, so a
//     script (an XSS) can't read it.
//   - refreshCookie: the refresh token (a long-lived JWT), HttpOnly and
//     only sent to refreshCookiePath, which trades it for a new pair.
//   - csrfCookie: the CSRF token, readable by the page. Every POST / PUT /
//     PATCH / DELETE under /api sends it back in the csrfHeader; another
//     site can neither read the cookie nor set the header.
//
// All are SameSite=Strict, and Secure when the client came over HTTPS (TLS
// here or X-Forwarded-Proto from a trusted proxy), so a plain http local run
// still works. The CSRF cookie lives as long as the refresh token: it is
// also how the page knows a session may exist (web/frontend/src/auth/session.ts).
//
// Rename the cookies for your project (and csrfCookieName in the frontend).
const (
	sessionCookie = "system_session"
	refreshCookie = "system_refresh"
	csrfCookie    = "system_csrf"
	csrfHeader    = "X-CSRF-Token"

	// the refresh cookie's path: the browser sends it to the refresh route
	// only
	refreshCookiePath = "/api/auth"

	// subjectKey is where the auth middleware stores the signed-in username
	subjectKey = "subject"
)

func errUnauthorized(detail string) *model.ErrorDetail {
	return &model.ErrorDetail{HttpStatus: http.StatusUnauthorized, Detail: detail}
}

func errCsrf() *model.ErrorDetail {
	return &model.ErrorDetail{
		HttpStatus: http.StatusForbidden,
		Detail:     "Missing or invalid CSRF token (send the " + csrfCookie + " cookie's value in the " + csrfHeader + " header)",
	}
}

// abortWithError answers e as {"message": ...} and stops the chain.
func abortWithError(c *gin.Context, e *model.ErrorDetail) {
	c.AbortWithStatusJSON(e.HttpStatus, model.ResponseMessage{Message: e.Detail})
}

// unsafeMethod reports whether method changes state, so it needs the CSRF
// header.
func unsafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// csrfToken is a random nonce plus an HMAC of it bound to the subject, so a
// token minted for one account never passes for another.
func (b *backend) csrfToken(subject string) string {
	nonce := make([]byte, 18)
	if _, err := rand.Read(nonce); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	n := base64.RawURLEncoding.EncodeToString(nonce)
	return n + "." + b.csrfMac(subject, n)
}

func (b *backend) csrfMac(subject, nonce string) string {
	mac := hmac.New(sha256.New, []byte(b.jwt.secret))
	mac.Write([]byte("csrf\x00" + subject + "\x00" + nonce))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// validCsrf reports whether token was minted by csrfToken for subject.
func (b *backend) validCsrf(subject, token string) bool {
	nonce, sum, ok := strings.Cut(token, ".")
	if !ok || nonce == "" || sum == "" {
		return false
	}
	return hmac.Equal([]byte(sum), []byte(b.csrfMac(subject, nonce)))
}

// csrfMatches reports whether the request sends its CSRF cookie back in the
// header (double submit), returning the token.
func csrfMatches(c *gin.Context) (string, bool) {
	header := c.GetHeader(csrfHeader)
	cookie, err := c.Cookie(csrfCookie)
	if header == "" || err != nil || cookie == "" {
		return "", false
	}
	return cookie, subtle.ConstantTimeCompare([]byte(header), []byte(cookie)) == 1
}

// csrfHeaderMiddleware runs on every /api route: a state-changing request
// must carry the CSRF header (any value before sign-in). An HTML form on
// another site can't set a header, and a script on another site would need
// a CORS preflight this server never grants. Signed-in requests are checked
// further, against the cookie and the account, in the auth middleware.
func csrfHeaderMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if unsafeMethod(c.Request.Method) && strings.TrimSpace(c.GetHeader(csrfHeader)) == "" {
			abortWithError(c, errCsrf())
			return
		}
		c.Next()
	}
}

// checkCsrf is the signed-in check: header and cookie match and the token
// belongs to subject.
func (b *backend) checkCsrf(c *gin.Context, subject string) *model.ErrorDetail {
	if !unsafeMethod(c.Request.Method) {
		return nil
	}
	token, ok := csrfMatches(c)
	if !ok || !b.validCsrf(subject, token) {
		return errCsrf()
	}
	return nil
}

// setCookie writes one session cookie; maxAge < 0 deletes it.
func (b *backend) setCookie(c *gin.Context, name, value, path string, maxAge time.Duration, httpOnly bool) {
	cookie := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		HttpOnly: httpOnly,
		Secure:   b.proxies.isHTTPS(c),
		SameSite: http.SameSiteStrictMode,
	}
	if maxAge < 0 {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(0, 0)
	} else {
		cookie.MaxAge = int(maxAge / time.Second)
		cookie.Expires = time.Now().Add(maxAge)
	}
	http.SetCookie(c.Writer, cookie)
}

// startSession puts a freshly issued session in the cookies: the access
// token, the refresh token and a new CSRF token for its subject.
func (b *backend) startSession(c *gin.Context, s *model.Session) {
	refreshFor := b.Processor.RefreshExpiresIn()
	b.setCookie(c, sessionCookie, s.AccessToken, "/", b.jwt.expiresIn, true)
	b.setCookie(c, refreshCookie, s.RefreshToken, refreshCookiePath, refreshFor, true)
	b.setCookie(c, csrfCookie, b.csrfToken(s.Subject), "/", refreshFor, false)
}

// endSession deletes the session cookies.
func (b *backend) endSession(c *gin.Context) {
	b.setCookie(c, sessionCookie, "", "/", -1, true)
	b.setCookie(c, refreshCookie, "", refreshCookiePath, -1, true)
	b.setCookie(c, csrfCookie, "", "/", -1, false)
}

// tokenSubject validates a sign-in JWT of kind typ (processor.TokenTypeAccess
// or TokenTypeRefresh) and returns its subject.
func (b *backend) tokenSubject(token, typ string) (string, *model.ErrorDetail) {
	claims, err := util.ValidateJWT(token, b.jwt.secret)
	if err != nil {
		return "", errUnauthorized("Invalid token: " + err.Error())
	}
	if got, _ := claims[processor.TokenTypeClaim].(string); got != typ {
		return "", errUnauthorized("Invalid token: not an " + typ + " token")
	}
	subject, _ := claims["sub"].(string)
	if subject == "" {
		return "", errUnauthorized("Invalid token: missing subject")
	}
	return subject, nil
}

// handleRefresh trades the refresh cookie for a new session (POST
// /api/auth/refresh): 401 when it is missing, invalid or expired, 403
// without the account's CSRF token.
func (b *backend) handleRefresh(c *gin.Context) {
	token, err := c.Cookie(refreshCookie)
	if err != nil || strings.TrimSpace(token) == "" {
		abortWithError(c, errUnauthorized("No refresh token"))
		return
	}
	subject, errDetail := b.tokenSubject(token, processor.TokenTypeRefresh)
	if errDetail == nil {
		errDetail = b.checkCsrf(c, subject)
	}
	if errDetail == nil {
		var session *model.Session
		if session, errDetail = b.Processor.RefreshSession(subject); errDetail == nil {
			b.startSession(c, session)
			c.JSON(http.StatusOK, model.ResponseLogin{Message: "Session renewed", Username: session.Subject})
			return
		}
	}
	if errDetail.HttpStatus == http.StatusUnauthorized {
		// a dead refresh token: drop the cookies so the browser stops trying
		b.endSession(c)
	}
	abortWithError(c, errDetail)
}
