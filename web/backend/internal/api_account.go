package internal

import (
	"backend/internal/processor"
	"backend/model"
	"net/http"
	"strings"

	"github.com/free-ran-ue/util"
	"github.com/gin-gonic/gin"
)

// getAccountRoutes are the sign-in routes; they need no session.
func (b *backend) getAccountRoutes() util.Routes {
	return util.Routes{
		{
			Name:        "Login",
			Method:      http.MethodPost,
			Pattern:     "/login",
			HandlerFunc: withLogging("Login", b.AccLog, b.handleLogin),
		},
		{
			Name:        "RefreshSession",
			Method:      http.MethodPost,
			Pattern:     "/auth/refresh",
			HandlerFunc: withLogging("RefreshSession", b.AccLog, b.handleRefresh),
		},
		{
			Name:        "Logout",
			Method:      http.MethodPost,
			Pattern:     "/logout",
			HandlerFunc: withLogging("Logout", b.AccLog, b.handleLogout),
		},
	}
}

// getMeRoutes are behind the auth middleware: an example of a route that
// needs a signed-in session.
func (b *backend) getMeRoutes() util.Routes {
	return util.Routes{
		{
			Name:        "GetMe",
			Method:      http.MethodGet,
			Pattern:     "/me",
			HandlerFunc: withLogging("GetMe", b.AccLog, b.handleGetMe),
		},
	}
}

// handleLogin signs in and starts the session in cookies. Rate limited per
// client IP (every attempt) and per username (failed attempts): 429 with
// Retry-After beyond either.
func (b *backend) handleLogin(c *gin.Context) {
	var req model.RequestLogin
	if err := c.ShouldBindJSON(&req); err != nil {
		b.AccLog.Warnf("Invalid login request from %s: %v", c.ClientIP(), err)
		abortWithError(c, &model.ErrorDetail{HttpStatus: http.StatusBadRequest, Detail: "Invalid request"})
		return
	}

	ip := c.ClientIP()
	if ok, wait := b.limits.loginIP.allow(ip); !ok {
		b.AccLog.Warnf("Login from %s refused: too many attempts from this IP", ip)
		abortTooManyRequests(c, wait)
		return
	}
	// counted before the password is checked, so parallel guesses cannot
	// slip past the limit; taken back below unless the password was wrong
	userKey := usernameKey(req.Username)
	if ok, wait := b.limits.loginUser.allow(userKey); !ok {
		b.AccLog.Warnf("Login for %q from %s refused: too many failed attempts for this username", userKey, ip)
		abortTooManyRequests(c, wait)
		return
	}

	session, errDetail := b.Processor.Login(&req)
	if errDetail != nil {
		if errDetail.Detail != processor.ErrInvalidCredentials {
			b.limits.loginUser.undo(userKey)
		}
		b.AccLog.Warnf("Login failed for %s: %s", ip, errDetail.Detail)
		abortWithError(c, errDetail)
		return
	}
	b.limits.loginUser.reset(userKey)

	b.startSession(c, session)
	c.JSON(http.StatusOK, model.ResponseLogin{Message: "Login successful", Username: session.Subject})
}

// handleLogout ends this browser's session (deletes its cookies); it needs
// no valid session, so it always answers 204. The tokens themselves stay
// valid until they expire: there is no server-side session to revoke.
func (b *backend) handleLogout(c *gin.Context) {
	b.endSession(c)
	c.Status(http.StatusNoContent)
}

func (b *backend) handleGetMe(c *gin.Context) {
	c.JSON(http.StatusOK, model.ResponseMe{Username: strings.TrimSpace(currentSubject(c))})
}
