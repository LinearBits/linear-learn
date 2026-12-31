// Command server runs Linear Learn as a standalone HTTP service backed by its
// own Postgres database and serviceauth-authenticated Core Platform HTTP ports.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/LinearBits/linear-bits/shared/clientip"
	"github.com/LinearBits/linear-bits/shared/flagsync"
	"github.com/LinearBits/linear-bits/shared/httputil"
	"github.com/LinearBits/linear-bits/shared/learncontract/httpport"
	"github.com/LinearBits/linear-bits/shared/logging"
	"github.com/LinearBits/linear-bits/shared/migrate"
	"github.com/LinearBits/linear-bits/shared/ratelimit"
	"github.com/LinearBits/linear-bits/shared/serviceauth"
	"github.com/LinearBits/linear-learn/internal/platform/config"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	mediaconfig "github.com/LinearBits/linear-learn/internal/platform/media/config"
	mediahttp "github.com/LinearBits/linear-learn/internal/platform/media/http"
)

const (
	defaultReadHeaderTimeout = 10 * time.Second
	defaultReadTimeout       = 30 * time.Second
	defaultIdleTimeout       = 120 * time.Second
	defaultShutdownTimeout   = 20 * time.Second
	globalRateBurst          = 120
	globalRateWindow         = time.Minute
)

func main() {
	if err := run(); err != nil {
		slog.Error("learn server exited with error", logging.ErrorAttr(err))
		os.Exit(1)
	}
}

func run() error {
	cfg := loadStandaloneConfig()
	logger := newLogger(cfg.LogFormat, cfg.LogLevel)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(logging.WithScope(context.Background(), logging.ScopeLearn), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if strings.TrimSpace(cfg.Core.Database.URL) == "" {
		return errors.New("DATABASE_URL is required")
	}
	if cfg.CoreAPIURL == "" || cfg.InternalServiceJWTSecret == "" {
		return errors.New("CORE_API_URL (or CORE_PLATFORM_URL) and INTERNAL_SERVICE_JWT_SECRET are required")
	}

	dbCfg := cfg.Core.Database
	if len(dbCfg.MigrationModules) == 0 {
		dbCfg.MigrationModules = migrate.LearnModules()
	}
	db, err := database.Open(ctx, dbCfg)
	if err != nil {
		return fmt.Errorf("open learn database: %w", err)
	}
	defer db.Close()

	signer, err := serviceauth.NewSigner(cfg.InternalServiceJWTSecret, cfg.LearnServiceIssuer, 0)
	if err != nil {
		return fmt.Errorf("configure serviceauth signer: %w", err)
	}
	client, err := httpport.NewClient(httpport.Config{
		BaseURL:  cfg.CoreAPIURL,
		Signer:   signer,
		Audience: cfg.CoreServiceAudience,
	})
	if err != nil {
		return fmt.Errorf("configure core httpport client: %w", err)
	}

	flagGate, err := flagsync.New(flagsync.Config{
		BaseURL:  cfg.CoreAPIURL,
		Signer:   signer,
		Scope:    logging.ScopeLearn,
		Audience: cfg.CoreServiceAudience,
		Defaults: defaultLearnFlags(),
	})
	if err != nil {
		slog.WarnContext(ctx, "learn: flagsync setup failed; falling back to defaults", "error", err)
	}

	ports := newCorePorts(client, db)
	mediaCfg, mediaStore := mediahttp.NewStore()
	app, err := buildLearnApp(ctx, db, cfg, ports, flagGate, mediaStore)
	if err != nil {
		return fmt.Errorf("build learn service: %w", err)
	}
	defer app.close()

	verifier, err := newLearnInternalVerifier(cfg)
	if err != nil {
		return fmt.Errorf("configure learn internal verifier: %w", err)
	}

	handler := buildHTTPHandler(app, cfg.Core, mediaCfg, verifier)
	srv := &http.Server{
		Addr:              ":" + cfg.Core.Port,
		Handler:           handler,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
		ReadTimeout:       defaultReadTimeout,
		MaxHeaderBytes:    1 << 20,
		IdleTimeout:       defaultIdleTimeout,
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	var workerWG sync.WaitGroup
	app.startWorkers(workerCtx, &workerWG)

	errCh := make(chan error, 1)
	go func() {
		slog.InfoContext(ctx, "learn standalone server listening", "addr", srv.Addr)
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	var runErr error
	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			runErr = fmt.Errorf("learn server failed: %w", serveErr)
		}
	case <-ctx.Done():
		slog.InfoContext(ctx, "learn server shutting down")
	}

	cancelWorkers()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), defaultShutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.WarnContext(shutdownCtx, "http shutdown error", logging.ErrorAttr(err))
		_ = srv.Close()
	}

	workersDone := make(chan struct{})
	go func() {
		workerWG.Wait()
		close(workersDone)
	}()
	select {
	case <-workersDone:
	case <-shutdownCtx.Done():
		slog.WarnContext(shutdownCtx, "learn workers did not stop before shutdown timeout")
	}
	return runErr
}

func buildHTTPHandler(
	app *learnApp,
	cfg config.Config,
	mediaCfg mediaconfig.Config,
	verifier *serviceauth.Verifier,
) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ok",
			"scope":  logging.ScopeLearn,
		})
	})
	readyHandler := func(w http.ResponseWriter, r *http.Request) {
		if app == nil || app.db == nil || app.db.Pool() == nil {
			httputil.WriteErrForRequest(w, r, http.StatusServiceUnavailable, "not_ready", "database unavailable")
			return
		}
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := app.db.Pool().Ping(pingCtx); err != nil {
			httputil.LogAndWriteErrForRequest(w, r, err, http.StatusServiceUnavailable, "database not ready")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ready",
			"scope":  logging.ScopeLearn,
		})
	}
	mux.HandleFunc("GET /readyz", readyHandler)
	mux.HandleFunc("GET /api/health", readyHandler)
	if app != nil {
		app.register(mux)
		if app.mediaStore != nil {
			mediahttp.MountStore(mux, mediaCfg, app.mediaStore)
		}
	}
	if spa := httputil.NewSPAHandler(strings.TrimSpace(os.Getenv("SPA_DIST_DIR")), "/__runner/", "/r/"); spa != nil {
		mux.Handle("/", spa)
	}

	limiter := ratelimit.NewKeyed(globalRateBurst, globalRateWindow)
	ipResolver := clientip.ResolverFromEnv()
	wrapped := logging.RequestIDMiddleware(cfg.Proxy.TrustHeaders)(
		securityHeadersMiddleware(cfg.TrustsForwardedProto(),
			originGuardMiddleware(cfg.AllowedOrigins,
				scopeMiddleware(
					authStateMiddleware(
						recoverMiddleware(
							rateLimitMiddleware(limiter, ipResolver, mux),
						),
					),
				),
			),
		),
	)
	return wrapLearnInternalRoutes(wrapped, app, verifier)
}

func securityHeadersMiddleware(trustForwardedProto bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || (trustForwardedProto && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
			w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func originGuardMiddleware(allowedOrigins []string, next http.Handler) http.Handler {
	if len(allowedOrigins) == 0 {
		return next
	}
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[strings.TrimRight(strings.ToLower(strings.TrimSpace(o)), "/")] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		origins := r.Header.Values("Origin")
		if len(origins) > 1 {
			w.Header().Add("Vary", "Origin")
			httputil.WriteErrForRequest(w, r, http.StatusForbidden, "origin_not_allowed", "origin not allowed")
			return
		}
		trimmedOrigin := ""
		if len(origins) == 1 {
			trimmedOrigin = strings.TrimSpace(origins[0])
		}
		normalized := strings.TrimRight(strings.ToLower(trimmedOrigin), "/")
		if normalized != "" {
			if _, ok := allowed[normalized]; !ok {
				w.Header().Add("Vary", "Origin")
				httputil.WriteErrForRequest(w, r, http.StatusForbidden, "origin_not_allowed", "origin not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", trimmedOrigin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions && normalized != "" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func authStateMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withRequestAuthState(r.Context(), r.Header.Get("Cookie"))))
	})
}

func scopeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(logging.WithScope(r.Context(), logging.ScopeLearn)))
	})
}

func rateLimitMiddleware(limiter *ratelimit.Keyed, resolver clientip.Resolver, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if !limiter.Allow(resolver.LimitKey(r)) {
			httputil.WriteErrForRequest(w, r, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	wrote bool
}

func (s *statusWriter) WriteHeader(code int) {
	s.wrote = true
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(p []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(p)
}

func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := s.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	return h.Hijack()
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler { //nolint:errorlint // sentinel compare on recover()
					panic(rec)
				}
				slog.ErrorContext(r.Context(), "learn http handler panic",
					"panic", rec,
					"path", r.URL.Path,
					"stack", string(debug.Stack()),
				)
				if sw.wrote {
					panic(http.ErrAbortHandler)
				}
				httputil.WriteErrForRequest(sw, r, http.StatusInternalServerError, "internal_error", "internal server error")
			}
		}()
		next.ServeHTTP(sw, r)
	})
}
