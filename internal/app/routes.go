package app

import (
	"fmt"
	"net/http"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// MaxRequestBody is the largest request body the API reads: the largest upload the
// contract allows (25 MiB) with room for growth. Handlers narrow it; see the
// package documentation.
const MaxRequestBody = 32 << 20

// newRouter builds the router with the process-wide middleware and the routes that
// belong to no domain.
func (a *App) newRouter() (*httpx.Router, error) {
	cfg := a.deps.Config
	// The web application calls the API from its own origin through its proxy.
	crossOrigin, err := httpx.CrossOrigin(cfg.PublicWebOrigin)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	router := httpx.NewRouter(
		httpx.RouterOptions{Logger: a.deps.Logger, TrustedProxies: cfg.TrustedProxies},
		httpx.RequestID,
		httpx.AccessLog,
		httpx.Recover,
		httpx.SecurityHeaders(cfg.CookieSecure),
		crossOrigin,
		httpx.RateLimit(a.deps.Limiter, ratelimit.APIDefault, httpx.KeyByIP),
		httpx.MaxBody(MaxRequestBody),
		a.deps.Auth.Authenticate,
		authn.VerifyCSRF,
	)

	router.Handle("GET /healthz", a.health)
	router.Handle("GET /readyz", a.ready)
	if files := a.deps.LocalFiles; files != nil {
		// The file-system storage driver has no server of its own.
		router.Handle("GET "+platform.FilesPath+"/", httpx.Adapt(http.StripPrefix(platform.FilesPath, files)))
	}
	return router, nil
}
