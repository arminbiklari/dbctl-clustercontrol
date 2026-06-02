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
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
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
type Dependencies struct {
	Repo     store.ClusterRepo
	Pool     *store.Pool
	Factory  *mysqlclient.NodeClientFactory
	Creds    credentials.Provider
	Vault    *vaultpkg.Client
	Jobs     *jobs.Manager
	Log      *logger.Logger
	AuditLog *audit.Logger
	Executor *query.Executor
	// Cipher encrypts/decrypts app-level secrets (e.g. PMM password). May be nil
	// when no encryption key is configured.
	Cipher *crypto.Cipher
	// Tasks controls the scheduled-task definitions (list/edit/run-now). Nil when
	// the collection scheduler is disabled.
	Tasks handlers.TaskController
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

		// ── Read handlers ──────────────────────────────────────────────────
		clusterH := handlers.NewClusterHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		metricsH := handlers.NewMetricsHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		binlogH := handlers.NewBinlogHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		nodeH := handlers.NewNodeHandler(deps.Repo, deps.Factory, deps.Jobs, deps.Creds, deps.Log)
		queryH := handlers.NewQueryHandler(deps.Repo, deps.Factory, deps.Creds, deps.AuditLog, deps.Executor, deps.Log)
		processlistH := handlers.NewProcessListHandler(deps.Repo, deps.Factory, deps.Jobs, deps.Creds, deps.Log)
		schemaH := handlers.NewSchemaHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		slowQueryH := handlers.NewSlowQueryHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		advisorH := handlers.NewAdvisorHandler(deps.Repo, deps.Factory, deps.Creds, deps.Cipher, deps.Log)

		// ── Admin (CRUD + credentials) handler ────────────────────────────
		adminClusterH := handlers.NewClusterAdminHandler(deps.Repo, deps.Factory, deps.Creds, deps.Vault, deps.Log)
		adminStatusH := handlers.NewAdminStatusHandler(deps.Pool, deps.Vault, deps.Log)
		settingsH := handlers.NewSettingsHandler(deps.Repo, deps.Cipher, deps.Log)

		r.Route("/clusters", func(r chi.Router) {
			r.Get("/", clusterH.List)
			r.Post("/", adminClusterH.CreateCluster)

			r.Route("/{cluster}", func(r chi.Router) {
				r.Get("/", clusterH.Get)
				r.Put("/", adminClusterH.UpdateCluster)
				r.Delete("/", adminClusterH.DeleteCluster)

				r.Get("/status", clusterH.Status)
				r.Get("/metrics", metricsH.GetMetrics)
				r.Get("/binlog/status", binlogH.GetBinlogStatus)
				r.Get("/binlog/events", binlogH.GetBinlogEvents)

				r.Route("/nodes", func(r chi.Router) {
					r.Get("/", clusterH.ListNodes)
					r.Post("/", adminClusterH.AddNode)
					r.Get("/{hostname}", nodeH.GetNodeDetail)
					r.Put("/{hostname}", adminClusterH.UpdateNode)
					r.Delete("/{hostname}", adminClusterH.DeleteNode)
					r.Post("/{hostname}/action", nodeH.NodeAction)
					r.Get("/{hostname}/variables", nodeH.GetVariables)
					r.Post("/{hostname}/variables", nodeH.SetVariable)
					r.Get("/{hostname}/variables/history", nodeH.GetVariableHistory)
					r.Post("/{hostname}/query", queryH.ExecuteQuery)
					r.Get("/{hostname}/processlist", processlistH.GetProcessList)
					r.Post("/{hostname}/processlist/{id}/kill", processlistH.KillProcess)
					r.Get("/{hostname}/schemas", schemaH.ListSchemas)
					r.Get("/{hostname}/innodb-status", metricsH.GetInnoDBStatus)
					r.Get("/{hostname}/slow-queries", slowQueryH.GetSlowQueries)
					r.Post("/{hostname}/slow-queries/snapshot", slowQueryH.TakeSnapshot)
					r.Get("/{hostname}/advisor", advisorH.GetAdvice)
					r.Route("/{hostname}/schemas/{db}/tables", func(r chi.Router) {
						r.Get("/", schemaH.ListTables)
						r.Post("/snapshot", schemaH.SnapshotTables)
						r.Get("/history", schemaH.GetTableHistory)
						r.Get("/{table}/indexes", schemaH.GetIndexes)
						r.Get("/{table}/ddl", schemaH.GetTableDDL)
					})
				})

				r.Get("/slow-queries/history", slowQueryH.GetHistory)

				r.Route("/credentials", func(r chi.Router) {
					r.Put("/", adminClusterH.SetCredentials)
					r.Get("/test", adminClusterH.TestCredentials)
				})
			})
		})

		replH := handlers.NewReplicationHandler(deps.Repo, deps.Factory, deps.Creds, deps.Jobs, deps.Log)
		r.Route("/clusters/{cluster}/replication", func(r chi.Router) {
			r.Get("/", replH.Status)
			r.Get("/candidates", replH.Candidates)
			r.Post("/change-master", replH.ChangeMaster)
			r.Post("/change-master/dry-run", replH.ChangeMasterDryRun)
		})

		r.Route("/clusters/{cluster}/nodes/{hostname}/replication", func(r chi.Router) {
			r.Post("/delay", replH.SetReplicationDelay)
			r.Post("/stop", replH.StopReplica)
			r.Post("/start", replH.StartReplica)
		})

		userH := handlers.NewUserHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		r.Route("/clusters/{cluster}/users", func(r chi.Router) {
			r.Get("/", userH.List)
			r.Post("/", userH.Create)
			r.Get("/{username}/grants", userH.Grants)
			r.Delete("/{username}", userH.Drop)
			r.Post("/{username}/grants", userH.Grant)
			r.Delete("/{username}/grants", userH.Revoke)
			r.Put("/{username}/password", userH.ChangePassword)
		})

		jobH := handlers.NewJobHandler(deps.Jobs, deps.Repo, deps.Tasks)
		r.Route("/jobs", func(r chi.Router) {
			r.Get("/", jobH.List)
			r.Get("/scheduled", jobH.ListScheduled)
			r.Route("/scheduled/tasks", func(r chi.Router) {
				r.Get("/", jobH.ListTasks)
				r.Put("/{key}", jobH.UpdateTask)
				r.Post("/{key}/run", jobH.TriggerTask)
			})
			r.Get("/{id}", jobH.Get)
		})

		r.Route("/reports", func(r chi.Router) {
			r.Get("/", jobH.ListReports)
			r.Get("/{id}", jobH.GetReport)
		})

		auditH := handlers.NewAuditHandler(deps.AuditLog, deps.Log)
		r.Route("/audit", func(r chi.Router) {
			r.Get("/log", auditH.ListAuditLog)
		})

		r.Post("/query/validate", func(w http.ResponseWriter, r *http.Request) {
			queryH.ValidateQuery(w, r)
		})
		r.Get("/query/whitelist", func(w http.ResponseWriter, r *http.Request) {
			queryH.GetWhitelist(w, r)
		})

		// ── Admin status ───────────────────────────────────────────────────
		r.Get("/admin/status", adminStatusH.GetStatus)

		// ── Application settings (PMM integration) ────────────────────────
		r.Route("/admin/settings/pmm", func(r chi.Router) {
			r.Get("/", settingsH.GetPMMSettings)
			r.Put("/", settingsH.UpdatePMMSettings)
			r.Post("/test", settingsH.TestPMMConnection)
		})
		r.Route("/admin/settings/advisor", func(r chi.Router) {
			r.Get("/", settingsH.GetAdvisorSettings)
			r.Put("/", settingsH.UpdateAdvisorSettings)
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
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "0.2.0"}) //nolint:errcheck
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
