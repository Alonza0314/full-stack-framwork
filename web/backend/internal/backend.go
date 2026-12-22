package internal

import (
	"backend/config"
	"backend/constant"
	sysctx "backend/internal/context"
	"backend/internal/processor"
	"backend/logger"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	loggergo "github.com/Alonza0314/logger-go/v2"
	"github.com/free-ran-ue/util"
	"github.com/gin-gonic/gin"
)

type jwt struct {
	secret    string
	expiresIn time.Duration
}

type backend struct {
	router *gin.Engine
	server *http.Server

	username string
	password string

	port int

	jwt

	frontendFilePath string

	// proxies are the trusted reverse proxies (backend.trustedProxies)
	proxies trustedProxies
	// limits are the sign-in rate limits (backend.rateLimit)
	limits *rateLimits

	processor.Processor

	*logger.BackendLogger
}

func NewBackend(config *config.Config, logger *logger.BackendLogger) *backend {
	sysCtx := sysctx.NewSystemContext(&sysctx.SystemContextIE{
		DbType: config.Backend.Db.Type,
		DbPath: config.Backend.Db.Path,

		BackendLogger: logger,
	})
	if sysCtx == nil {
		logger.BckLog.Errorln("Failed to create SystemContext")
		return nil
	}

	proxies, err := parseTrustedProxies(config.Backend.TrustedProxies)
	if err != nil {
		logger.BckLog.Errorf("backend.trustedProxies: %v", err)
		return nil
	}

	b := &backend{
		router: nil,
		server: nil,

		username: config.Backend.Username,
		password: config.Backend.Password,

		port: config.Backend.Port,

		jwt: jwt{
			secret:    config.Backend.JWT.Secret,
			expiresIn: config.Backend.JWT.ExpiresIn,
		},

		frontendFilePath: config.Backend.FrontendFilePath,

		proxies: proxies,
		limits:  newRateLimits(config.Backend.RateLimit),

		Processor: *processor.NewProcessor(&processor.ProcessorIE{
			Username: config.Backend.Username,
			Password: config.Backend.Password,

			JwtSecret:           config.Backend.JWT.Secret,
			JwtExpiresIn:        config.Backend.JWT.ExpiresIn,
			JwtRefreshExpiresIn: config.Backend.JWT.RefreshLifetime(),

			SystemContext: sysCtx,

			BackendLogger: logger,
		}),

		BackendLogger: logger,
	}

	gin.DefaultWriter, gin.DefaultErrorWriter = loggergo.NewGinWriter(logger.GinLog), loggergo.NewGinWriter(logger.GinLog)

	b.router = newRouter()
	// gin trusts every proxy by default, which would let any client pick its
	// own IP (X-Forwarded-For) and dodge the rate limits: trust only the
	// configured ones (none by default)
	if err := b.router.SetTrustedProxies(proxies.strings()); err != nil {
		logger.BckLog.Errorf("backend.trustedProxies: %v", err)
		b.Processor.Release()
		return nil
	}

	b.router.UseRawPath = true
	b.router.NoRoute(b.returnPages())

	addServices(b.router, b)
	addMiddleware(b.router)

	return b
}

func (b *backend) returnPages() gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == http.MethodGet {

			destPath := filepath.Join(b.frontendFilePath, c.Request.URL.Path)
			if stat, err := os.Stat(destPath); err == nil && !stat.IsDir() {
				c.File(filepath.Clean(destPath))
				return
			}

			c.File(filepath.Clean(filepath.Join(b.frontendFilePath, "index.html")))
		} else {
			c.Next()
		}
	}
}

func (b *backend) Start() {
	b.BckLog.Infoln("Starting backend server...")

	b.server = &http.Server{
		Addr:    ":" + strconv.Itoa(b.port),
		Handler: b.router,
	}

	go func() {
		if err := b.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			b.BckLog.Errorf("Failed to start server: %s\n", err)
		}
	}()
	time.Sleep(500 * time.Millisecond)

	b.BckLog.Infof("Backend server started on port: %d", b.port)
}

func (b *backend) Stop() {
	fmt.Println()
	b.BckLog.Infoln("Stopping backend server...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := b.server.Shutdown(shutdownCtx); err != nil {
		b.BckLog.Errorf("Failed to stop backend server: %v", err)
	} else {
		b.BckLog.Infoln("Backend server stopped successfully")
	}

	b.Processor.Release()
}

func addServices(router *gin.Engine, b *backend) {
	router.RedirectTrailingSlash = false

	// security headers on every response, the static frontend included
	// (registered before any route, so every route gets it)
	router.Use(securityHeaders(b.proxies))

	apiGroup := router.Group(constant.API_PREFIX)
	// a state-changing /api request must carry the CSRF header
	apiGroup.Use(csrfHeaderMiddleware())

	// routes that need a signed-in session (the session cookie, plus the
	// CSRF token on state-changing requests) go here,
	// e.g. addRoutes(authGroup, b.getXxxRoutes())
	authGroup := apiGroup.Group("")
	authGroup.Use(addAuthMiddleware(b))

	addRoutes(apiGroup, b.getAccountRoutes())
	addRoutes(authGroup, b.getMeRoutes())
}

func addRoutes(group *gin.RouterGroup, routes util.Routes) {
	for _, route := range routes {
		switch route.Method {
		case "GET":
			group.GET(route.Pattern, route.HandlerFunc)
		case "POST":
			group.POST(route.Pattern, route.HandlerFunc)
		case "PUT":
			group.PUT(route.Pattern, route.HandlerFunc)
		case "DELETE":
			group.DELETE(route.Pattern, route.HandlerFunc)
		case "PATCH":
			group.PATCH(route.Pattern, route.HandlerFunc)
		}
	}
}

// newRouter is a plain gin engine (logger + recovery). Not util.NewGinRouter:
// that one answers every request with Access-Control-Allow-Origin: * and
// every OPTIONS preflight with 204, which would let any site call this API.
// The frontend is served from the API's own origin, so no CORS header is
// needed at all.
func newRouter() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	return router
}
