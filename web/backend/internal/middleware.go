package internal

import (
	"backend/internal/processor"
	"github.com/gin-gonic/gin"
)

func addMiddleware(g *gin.Engine) {
	g.Use(middlewareExample)
}

func middlewareExample(c *gin.Context) {
	// do something before request

	c.Next()
}

// addAuthMiddleware lets only a signed-in session through: a valid access
// token in the session cookie (401 otherwise) and, for a state-changing
// request, the account's CSRF token (403). Handlers behind it read the
// username with currentSubject(c).
func addAuthMiddleware(b *backend) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(sessionCookie)
		if err != nil || token == "" {
			abortWithError(c, errUnauthorized("Not signed in"))
			return
		}
		subject, errDetail := b.tokenSubject(token, processor.TokenTypeAccess)
		if errDetail == nil && !b.Processor.AccountExists(subject) {
			errDetail = errUnauthorized("Invalid token: unknown account")
		}
		if errDetail == nil {
			errDetail = b.checkCsrf(c, subject)
		}
		if errDetail != nil {
			abortWithError(c, errDetail)
			return
		}
		c.Set(subjectKey, subject)
		c.Next()
	}
}

// currentSubject is the signed-in username. Only call it from handlers
// behind the auth middleware.
func currentSubject(c *gin.Context) string {
	return c.GetString(subjectKey)
}
