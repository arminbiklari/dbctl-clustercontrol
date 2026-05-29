package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/wallex/dbctl/internal/api/handlers"
	apimiddleware "github.com/wallex/dbctl/internal/api/middleware"
	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	"github.com/wallex/dbctl/internal/jobs"
	"github.com/wallex/dbctl/internal/logger"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
)

// ServerConfig holds configuration for the HTTP server.
type ServerConfig struct {
	ListenAddr     string
	APIKey         string // optional API key for auth
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	IdleTimeout    time.Duration
}

// DefaultServerConfig returns sensible defaults.
func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		ListenAddr:   ":8080",
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
}

// Server is the dbctld HTTP server.
type Server struct {
	cfg      ServerConfig
	http     *http.Server
	log      *logger.Logger
}

// Dependencies bundles the shared objects needed by all handlers.
type Dependencies struct {
	Clusters   inventory.ClusterMap
	CredProv   credentials.Provider
	Factory    *mysqlclient.NodeClientFactory
	Jobs       *jobs.Manager
	Log        *logger.Logger
}

// New creates and configures the HTTP server with all routes.
func New(cfg ServerConfig, deps *Dependencies) *Server {
	r := chi.NewRouter()

	// Global middleware
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(55 * time.Second))
	r.Use(loggingMiddleware(deps.Log))

	// Optional API key auth
	if cfg.APIKey != "" {
		r.Use(apimiddleware.APIKeyAuth(cfg.APIKey))
	}

	// API v1 routes
	r.Route("/api/v1", func(r chi.Router) {
		// Health
		r.Get("/health", healthHandler)

		// Clusters
		clusterH := handlers.NewClusterHandler(deps.Clusters, deps.CredProv, deps.Factory, deps.Log)
		r.Route("/clusters", func(r chi.Router) {
			r.Get("/", clusterH.List)
			r.Get("/{cluster}", clusterH.Get)
			r.Get("/{cluster}/status", clusterH.Status)
			r.Get("/{cluster}/nodes", clusterH.ListNodes)
		})

		// Replication
		replH := handlers.NewReplicationHandler(deps.Clusters, deps.CredProv, deps.Factory, deps.Jobs, deps.Log)
		r.Route("/clusters/{cluster}/replication", func(r chi.Router) {
			r.Get("/", replH.Status)
			r.Get("/candidates", replH.Candidates)
			r.Post("/change-master", replH.ChangeMaster)
			r.Post("/change-master/dry-run", replH.ChangeMasterDryRun)
		})

		// User management
		userH := handlers.NewUserHandler(deps.Clusters, deps.CredProv, deps.Factory, deps.Log)
		r.Route("/clusters/{cluster}/users", func(r chi.Router) {
			r.Get("/", userH.List)
			r.Post("/", userH.Create)
			r.Get("/{username}/grants", userH.Grants)
			r.Delete("/{username}", userH.Drop)
			r.Post("/{username}/grants", userH.Grant)
			r.Delete("/{username}/grants", userH.Revoke)
		})

		// Jobs
		jobH := handlers.NewJobHandler(deps.Jobs)
		r.Route("/jobs", func(r chi.Router) {
			r.Get("/", jobH.List)
			r.Get("/{id}", jobH.Get)
		})
	})

	// Serve embedded web UI for all other routes
	r.Get("/*", handlers.UIHandler())
	r.Get("/", handlers.UIHandler())

	httpSrv := &http.Server{
		Addr:         cfg.ListenAddr,
		Handler:      r,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	return &Server{cfg: cfg, http: httpSrv, log: deps.Log}
}

// Start begins listening and serving. It blocks until the context is cancelled.
func (s *Server) Start(ctx context.Context) error {
	s.log.Info().Str("addr", s.cfg.ListenAddr).Msg("dbctld starting")

	errCh := make(chan error, 1)
	go func() {
		if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		s.log.Info().Msg("shutting down server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.http.Shutdown(shutCtx)
	case err := <-errCh:
		return err
	}
}

// healthHandler returns a simple JSON health response.
func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{ //nolint:errcheck
		"status":  "ok",
		"version": "0.1.0",
	})
}

// loggingMiddleware logs each request with zerolog.
func loggingMiddleware(log *logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			t := time.Now()
			next.ServeHTTP(ww, r)
			log.Info().
				Str("method", r.Method).
				Str("path", r.URL.Path).
				Int("status", ww.Status()).
				Dur("duration", time.Since(t)).
				Str("request_id", middleware.GetReqID(r.Context())).
				Msg("request")
		})
	}
}
