package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api/handlers"
	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
)

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	ListenAddr   string
	APIKey       string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
}

// DefaultServerConfig returns sensible defaults.
func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		ListenAddr:   "0.0.0.0:8081",
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
}

// Dependencies bundles shared objects needed by all handlers.
// Passwords are []byte — they are held for the server lifetime and zeroed on shutdown.
type Dependencies struct {
	Clusters inventory.ClusterMap
	Factory  *mysqlclient.NodeClientFactory
	Jobs     *jobs.Manager
	Log      *logger.Logger
	AuditLog *audit.Logger
	Executor *query.Executor

	// Replication user credentials (from DBCTL_REPLICATION_PASSWORD env var).
	ReplicationUser string
	ReplicationPwd  []byte

	// Management (admin) user credentials (from DBCTL_MANAGEMENT_PASSWORD env var).
	ManagementUser string
	ManagementPwd  []byte
}

// Server is the dbctld HTTP server.
type Server struct {
	cfg  ServerConfig
	http *http.Server
	log  *logger.Logger
	deps *Dependencies
}

// New creates and configures the HTTP server with all routes.
func New(cfg ServerConfig, deps *Dependencies) *Server {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(55 * time.Second))
	r.Use(loggingMiddleware(deps.Log))

	if cfg.APIKey != "" {
		r.Use(apimiddleware.APIKeyAuth(cfg.APIKey))
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", healthHandler)

		clusterH := handlers.NewClusterHandler(deps.Clusters, deps.Factory, deps.ReplicationUser, deps.ReplicationPwd, deps.Log)
		metricsH := handlers.NewMetricsHandler(deps.Clusters, deps.Factory, deps.ReplicationUser, deps.ReplicationPwd, deps.Log)
		binlogH := handlers.NewBinlogHandler(deps.Clusters, deps.Factory, deps.ReplicationUser, deps.ReplicationPwd, deps.Log)
		nodeH := handlers.NewNodeHandler(deps.Clusters, deps.Factory, deps.Jobs, deps.ReplicationUser, deps.ReplicationPwd, deps.Log)
		queryH := handlers.NewQueryHandler(deps.Clusters, deps.Factory, deps.ManagementUser, deps.ManagementPwd, deps.AuditLog, deps.Executor, deps.Log)

		// All per-cluster routes live under a single "/{cluster}" subrouter.
		// Registering "/{cluster}/nodes" as both a Get and a Route on the same
		// router corrupts sibling routes (metrics/binlog), so nodes is a nested
		// subrouter here instead.
		r.Route("/clusters", func(r chi.Router) {
			r.Get("/", clusterH.List)
			r.Route("/{cluster}", func(r chi.Router) {
				r.Get("/", clusterH.Get)
				r.Get("/status", clusterH.Status)
				r.Get("/metrics", metricsH.GetMetrics)
				r.Get("/binlog/status", binlogH.GetBinlogStatus)
				r.Get("/binlog/events", binlogH.GetBinlogEvents)

				r.Route("/nodes", func(r chi.Router) {
					r.Get("/", clusterH.ListNodes)
					r.Get("/{hostname}", nodeH.GetNodeDetail)
					r.Post("/{hostname}/action", nodeH.NodeAction)
					r.Get("/{hostname}/variables", nodeH.GetVariables)
					r.Post("/{hostname}/variables", nodeH.SetVariable)
					r.Post("/{hostname}/query", queryH.ExecuteQuery)
				})
			})
		})

		replH := handlers.NewReplicationHandler(deps.Clusters, deps.Factory, deps.ReplicationUser, deps.ReplicationPwd, deps.Jobs, deps.Log)
		r.Route("/clusters/{cluster}/replication", func(r chi.Router) {
			r.Get("/", replH.Status)
			r.Get("/candidates", replH.Candidates)
			r.Post("/change-master", replH.ChangeMaster)
			r.Post("/change-master/dry-run", replH.ChangeMasterDryRun)
		})

		userH := handlers.NewUserHandler(deps.Clusters, deps.Factory, deps.ManagementUser, deps.ManagementPwd, deps.Log)
		r.Route("/clusters/{cluster}/users", func(r chi.Router) {
			r.Get("/", userH.List)
			r.Post("/", userH.Create)
			r.Get("/{username}/grants", userH.Grants)
			r.Delete("/{username}", userH.Drop)
			r.Post("/{username}/grants", userH.Grant)
			r.Delete("/{username}/grants", userH.Revoke)
		})

		jobH := handlers.NewJobHandler(deps.Jobs)
		r.Route("/jobs", func(r chi.Router) {
			r.Get("/", jobH.List)
			r.Get("/{id}", jobH.Get)
		})

		// New: Audit log endpoints
		auditH := handlers.NewAuditHandler(deps.AuditLog, deps.Log)
		r.Route("/audit", func(r chi.Router) {
			r.Get("/log", auditH.ListAuditLog)
		})

		// New: Query validation and whitelist
		r.Post("/query/validate", func(w http.ResponseWriter, r *http.Request) {
			queryH := handlers.NewQueryHandler(deps.Clusters, deps.Factory, deps.ManagementUser, deps.ManagementPwd, deps.AuditLog, deps.Executor, deps.Log)
			queryH.ValidateQuery(w, r)
		})
		r.Get("/query/whitelist", func(w http.ResponseWriter, r *http.Request) {
			queryH := handlers.NewQueryHandler(deps.Clusters, deps.Factory, deps.ManagementUser, deps.ManagementPwd, deps.AuditLog, deps.Executor, deps.Log)
			queryH.GetWhitelist(w, r)
		})
	})

	r.Get("/*", handlers.UIHandler())
	r.Get("/", handlers.UIHandler())

	httpSrv := &http.Server{
		Addr:         cfg.ListenAddr,
		Handler:      r,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	return &Server{cfg: cfg, http: httpSrv, log: deps.Log, deps: deps}
}

// Start begins serving. Blocks until ctx is cancelled.
func (s *Server) Start(ctx context.Context) error {
	s.log.Info().Str("addr", s.cfg.ListenAddr).Msg("dbctld listening")

	errCh := make(chan error, 1)
	go func() {
		if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		s.log.Info().Msg("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.http.Shutdown(shutCtx)
	case err := <-errCh:
		return err
	}
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "0.1.0"}) //nolint:errcheck
}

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
