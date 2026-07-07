package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/alerting"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api/handlers"
	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/auth"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/team"
)

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	ListenAddr string
	APIKey     string
	// APIKeyRole and APIKeyClusters scope the static X-API-Key principal. Empty
	// values default to admin over all clusters (backward compatible).
	APIKeyRole     string
	APIKeyClusters []string
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	IdleTimeout    time.Duration

	// TLSCertFile/TLSKeyFile enable in-process HTTPS (TLS 1.3). When empty the
	// server listens over plain HTTP, which is the expected mode when TLS is
	// terminated by a fronting proxy (nginx).
	TLSCertFile string
	TLSKeyFile  string

	// AllowedOrigins is the CORS allow-list. Empty means same-origin only.
	AllowedOrigins []string

	// RateLimitRPS / RateLimitBurst bound requests per client IP.
	RateLimitRPS   float64
	RateLimitBurst int

	// WriteMode gates all write/admin MySQL operations at the middleware level.
	// When false, every non-GET handler that modifies MySQL state returns 403.
	// Default: true (write operations permitted).
	WriteMode bool

	Features FeatureFlags
}

type FeatureFlags struct {
	Observability bool `json:"observability"`
	Alerting      bool `json:"alerting"`
	Incidents     bool `json:"incidents"`
	Proxy         bool `json:"proxy"`
	Backups       bool `json:"backups"`
	NodeLifecycle bool `json:"node_lifecycle"`
	Agent         bool `json:"agent"`
	Governance    bool `json:"governance"`
}

func (f FeatureFlags) Map() map[string]bool {
	return map[string]bool{
		"observability":  f.Observability,
		"alerting":       f.Alerting,
		"incidents":      f.Incidents,
		"proxy":          f.Proxy,
		"backups":        f.Backups,
		"node_lifecycle": f.NodeLifecycle,
		"agent":          f.Agent,
		"governance":     f.Governance,
	}
}

// DefaultServerConfig returns sensible defaults.
func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		ListenAddr:     "0.0.0.0:8081",
		ReadTimeout:    15 * time.Second,
		WriteTimeout:   60 * time.Second,
		IdleTimeout:    120 * time.Second,
		RateLimitRPS:   20,
		RateLimitBurst: 40,
		WriteMode:      true,
		Features: FeatureFlags{
			Observability: true,
		},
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
	// AuditConfig controls audit middleware behaviour (log_reads, enabled flag).
	AuditConfig config.AuditConfig
	Executor    *query.Executor
	// Cipher encrypts/decrypts app-level secrets (e.g. PMM password). May be nil
	// when no encryption key is configured.
	Cipher *crypto.Cipher
	// Auth provides local user authentication (login, JWT, refresh, user CRUD).
	Auth *auth.Service
	// OIDC is the Keycloak/OIDC provider. Nil when OIDC is disabled.
	OIDC *auth.OIDCProvider
	// OIDCAutoProvision mirrors config.oidc.auto_provision for the OIDC handler.
	OIDCAutoProvision bool
	// Tasks controls the scheduled-task definitions (list/edit/run-now). Nil when
	// the collection scheduler is disabled.
	Tasks handlers.TaskController
	// Teams manages team-based cluster and schema access. Nil disables team RBAC.
	Teams *team.Service
	// AI is the Smart Performance Advisor (phase 2). Nil when ai.enabled is false —
	// the on-demand /ai-advice route is then not mounted.
	AI *ai.Advisor
	// Alerts is the beta alert evaluator/notifier used by alerting handlers.
	Alerts *alerting.Engine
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
	r.Use(apimiddleware.SecurityHeaders)
	if len(cfg.AllowedOrigins) > 0 {
		r.Use(apimiddleware.CORS(cfg.AllowedOrigins))
	}
	r.Use(middleware.Timeout(55 * time.Second))
	r.Use(loggingMiddleware(deps.Log))

	// Authentication is mandatory and fails closed: every /api request must
	// carry either a Bearer access token (interactive user) or the static
	// X-API-Key (machine client). The daemon refuses to start without an API
	// key (see cmd/dbctld/app).
	var verifier apimiddleware.TokenVerifier
	if deps.Auth != nil {
		verifier = tokenVerifier{deps.Auth}
	}
	r.Use(apimiddleware.Authenticator(cfg.APIKey, apimiddleware.Role(cfg.APIKeyRole), cfg.APIKeyClusters, verifier))

	// Rate limiting runs AFTER authentication so the bucket is keyed by the
	// authenticated principal rather than the source IP — many corporate users
	// behind one NAT egress IP must not share a single bucket. Public paths
	// (login/refresh) pass through the authenticator unauthenticated and are still
	// limited by IP, preserving brute-force protection on the login endpoint.
	if rps := cfg.RateLimitRPS; rps > 0 {
		r.Use(apimiddleware.RateLimit(rps, cfg.RateLimitBurst))
	}

	// Role tiers for authorization. The principal's role comes from the verified
	// JWT (or admin for the machine API key). These gate writes by privilege.
	adminOnly := apimiddleware.RBACMiddleware(apimiddleware.RoleAdmin)
	dbaUp := apimiddleware.RBACMiddleware(apimiddleware.RoleDBA, apimiddleware.RoleAdmin)
	opUp := apimiddleware.RBACMiddleware(apimiddleware.RoleOperator, apimiddleware.RoleDBA, apimiddleware.RoleAdmin)

	var teamAccess apimiddleware.TeamAccessProvider
	if deps.Teams != nil {
		teamAccess = deps.Teams
	}
	// clusterAccess enforces per-cluster ACL from JWT claims and team grants.
	clusterAccess := apimiddleware.ClusterAccessMiddleware(deps.Log, teamAccess)
	// schemaFilter injects the allowed-schema list for team-restricted users.
	schemaFilter := apimiddleware.SchemaFilterMiddleware(teamAccess)

	r.Route("/api/v1", func(r chi.Router) {
		if deps.AuditLog != nil {
			r.Use(apimiddleware.AuditMiddleware(deps.AuditLog, deps.AuditConfig.LogReads))
		}
		r.Use(apimiddleware.WriteModeGate(cfg.WriteMode))

		r.Get("/health", makeHealthHandler(deps.OIDC != nil))
		r.Get("/server/capabilities", makeCapabilitiesHandler(cfg.WriteMode, cfg.Features, deps.Repo))

		// ── Authentication ────────────────────────────────────────────────
		// login/refresh/logout are public (see middleware isPublicPath); me and
		// password change require a valid access token.
		if deps.Auth != nil {
			authH := handlers.NewAuthHandler(deps.Auth, deps.Log)
			r.Route("/auth", func(r chi.Router) {
				r.Post("/login", authH.Login)
				r.Post("/refresh", authH.Refresh)
				r.Post("/logout", authH.Logout)
				r.Get("/me", authH.Me)
				r.Put("/me/password", authH.ChangePassword)

				// ── OIDC / SSO ────────────────────────────────────────────
				// Mounted only when Keycloak integration is configured.
				if deps.OIDC != nil {
					oidcH := handlers.NewOIDCHandler(deps.OIDC, deps.Auth, deps.OIDCAutoProvision, deps.Log)
					r.Get("/oidc/begin", oidcH.Begin)
					r.Get("/oidc", oidcH.Callback)
				}
			})

			// ── Local user administration (admin only) ────────────────────
			accountH := handlers.NewAccountHandler(deps.Auth, deps.Log)
			r.Route("/admin/users", func(r chi.Router) {
				r.Use(adminOnly)
				r.Get("/", accountH.List)
				r.Post("/", accountH.Create)
				r.Put("/{id}", accountH.Update)
				r.Delete("/{id}", accountH.Delete)
				r.Post("/{id}/reset-password", accountH.ResetPassword)
			})
			// ── Team administration (admin only) ──────────────────────────
			if deps.Teams != nil {
				teamH := handlers.NewTeamHandler(deps.Teams, deps.Log)
				r.Get("/auth/me/teams", teamH.MyTeams)
				r.Route("/admin/teams", func(r chi.Router) {
					r.Use(adminOnly)
					r.Get("/", teamH.List)
					r.Post("/", teamH.Create)
					r.Route("/{id}", func(r chi.Router) {
						r.Get("/", teamH.Get)
						r.Put("/", teamH.Update)
						r.Delete("/", teamH.Delete)
						r.Get("/members", teamH.ListMembers)
						r.Post("/members", teamH.AddMember)
						r.Delete("/members/{user_id}", teamH.RemoveMember)
						r.Get("/cluster-access", teamH.ListClusterAccess)
						r.Put("/cluster-access/{cluster_id}", teamH.SetClusterAccess)
						r.Delete("/cluster-access/{cluster_id}", teamH.DeleteClusterAccess)
						r.Get("/schema-access", teamH.ListSchemaAccess)
						r.Put("/schema-access", teamH.SetSchemaAccess)
						r.Delete("/schema-access/{cluster_id}/{schema}", teamH.DeleteSchemaAccess)
					})
				})
			}
		}

		// ── Read handlers ──────────────────────────────────────────────────
		clusterH := handlers.NewClusterHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		metricsH := handlers.NewMetricsHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		binlogH := handlers.NewBinlogHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		semiSyncH := handlers.NewSemiSyncHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		nodeH := handlers.NewNodeHandler(deps.Repo, deps.Factory, deps.Jobs, deps.Creds, deps.Log)
		queryH := handlers.NewQueryHandler(deps.Repo, deps.Factory, deps.Creds, deps.Executor, deps.Log)
		processlistH := handlers.NewProcessListHandler(deps.Repo, deps.Factory, deps.Jobs, deps.Creds, deps.Log)
		schemaH := handlers.NewSchemaHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		slowQueryH := handlers.NewSlowQueryHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		advisorH := handlers.NewAdvisorHandler(deps.Repo, deps.Log)
		aiAdvisorH := handlers.NewAIAdvisorHandler(deps.AI, deps.Repo, deps.Log)
		queryAnalyticsH := handlers.NewQueryAnalyticsHandler(deps.Repo, deps.Log)
		observabilityH := handlers.NewObservabilityHandler()
		insightH := handlers.NewInsightHandler(deps.Repo, deps.Jobs, deps.AuditLog, deps.Log)
		jobH := handlers.NewJobHandler(deps.Jobs, deps.Repo, deps.Tasks).WithAlerts(deps.Alerts)
		alertingH := handlers.NewAlertingHandler(deps.Repo, deps.Alerts, deps.Cipher, deps.Log)
		featureGate := moduleFeatureGate(deps.Repo, cfg.Features.Map())

		// ── Admin (CRUD + credentials) handler ────────────────────────────
		adminClusterH := handlers.NewClusterAdminHandler(deps.Repo, deps.Factory, deps.Creds, deps.Vault, deps.Log)
		adminStatusH := handlers.NewAdminStatusHandler(deps.Pool, deps.Vault, deps.Log)
		settingsH := handlers.NewSettingsHandler(deps.Repo, deps.Cipher, deps.Log)

		r.With(adminOnly).Get("/admin/insights/auth", insightH.AuthMonitoring)

		r.Route("/clusters", func(r chi.Router) {
			r.Get("/", clusterH.List)
			r.With(adminOnly).Post("/", adminClusterH.CreateCluster)

			r.Route("/{cluster}", func(r chi.Router) {
				r.Use(clusterAccess)
				r.Use(schemaFilter)
				r.Get("/", clusterH.Get)
				r.With(adminOnly).Put("/", adminClusterH.UpdateCluster)
				r.With(adminOnly).Delete("/", adminClusterH.DeleteCluster)

				r.Get("/status", clusterH.Status)
				r.Get("/metrics", metricsH.GetMetrics)
				r.With(featureGate("observability")).Get("/metrics/timeseries", insightH.MetricsTimeseries)
				r.Route("/insights", func(r chi.Router) {
					r.Use(featureGate("observability"))
					r.Get("/overview", insightH.Overview)
					r.Get("/slow-queries", insightH.SlowQueries)
					r.Get("/jobs", insightH.Jobs)
					r.Get("/growth", insightH.Growth)
				})
				r.With(dbaUp).Get("/binlog/status", binlogH.GetBinlogStatus)
				r.With(dbaUp).Get("/binlog/events", binlogH.GetBinlogEvents)
				r.With(dbaUp).Get("/binlog/checkpoints", binlogH.GetCheckpoints)
				r.With(dbaUp).Get("/binlog/gtid-gap", binlogH.GetGTIDGap)
				r.Get("/semi-sync/status", semiSyncH.GetStatus)
				// Write/admin MySQL operations are admin-only AND require live DB
				// superuser credentials (X-DB-* headers); see handlers/superuser.go.
				r.With(adminOnly).Post("/semi-sync/configure", semiSyncH.Configure)

				r.Route("/nodes", func(r chi.Router) {
					r.Get("/", clusterH.ListNodes)
					r.With(adminOnly).Post("/", adminClusterH.AddNode)
					r.Get("/{hostname}", nodeH.GetNodeDetail)
					r.With(adminOnly).Put("/{hostname}", adminClusterH.UpdateNode)
					r.With(adminOnly).Delete("/{hostname}", adminClusterH.DeleteNode)
					r.With(adminOnly).Post("/{hostname}/action", nodeH.NodeAction)
					r.Get("/{hostname}/variables", nodeH.GetVariables)
					r.With(adminOnly).Post("/{hostname}/variables", nodeH.SetVariable)
					r.Get("/{hostname}/variables/history", nodeH.GetVariableHistory)
					r.With(dbaUp).Post("/{hostname}/query", queryH.ExecuteQuery)
					r.Get("/{hostname}/processlist", processlistH.GetProcessList)
					r.With(adminOnly).Post("/{hostname}/processlist/{id}/kill", processlistH.KillProcess)
					r.Get("/{hostname}/schemas", schemaH.ListSchemas)
					r.Get("/{hostname}/innodb-status", metricsH.GetInnoDBStatus)
					r.Get("/{hostname}/slow-queries", slowQueryH.GetSlowQueries)
					r.With(opUp).Post("/{hostname}/slow-queries/snapshot", slowQueryH.TakeSnapshot)
					r.With(dbaUp).Get("/{hostname}/advisor", advisorH.GetAdvice)
					r.With(dbaUp).Post("/{hostname}/ai-advice", aiAdvisorH.GetAdvice)
					r.Get("/{hostname}/ai-score", aiAdvisorH.GetScore)
					r.Get("/{hostname}/anomalies", aiAdvisorH.GetAnomalies)
					r.Get("/{hostname}/query-analytics", queryAnalyticsH.GetQueryAnalytics)
					r.Get("/{hostname}/query-analytics/timeseries", queryAnalyticsH.GetQueryAnalyticsTimeseries)
					r.Get("/{hostname}/ping", nodeH.PingNode)
					r.Route("/{hostname}/schemas/{db}/tables", func(r chi.Router) {
						r.Get("/", schemaH.ListTables)
						r.With(opUp).Post("/snapshot", schemaH.SnapshotTables)
						r.Get("/history", schemaH.GetTableHistory)
						r.Get("/{table}/indexes", schemaH.GetIndexes)
						r.Get("/{table}/ddl", schemaH.GetTableDDL)
					})
				})

				r.Get("/slow-queries/history", slowQueryH.GetHistory)
				r.Route("/reports", func(r chi.Router) {
					r.Use(featureGate("observability"))
					r.Get("/", jobH.ListClusterReports)
					r.With(opUp).Post("/run", jobH.RunClusterReport)
					r.Get("/{id}", jobH.GetClusterReport)
				})
				r.With(featureGate("incidents")).Get("/incidents", jobH.ListClusterIncidents)
				r.With(featureGate("alerting")).Get("/alerts/events", alertingH.ListEvents)
				r.With(featureGate("alerting")).Get("/alerts/notifications", alertingH.ListNotifications)
				r.Route("/alert-rules", func(r chi.Router) {
					r.Use(featureGate("alerting"))
					r.Get("/", alertingH.ListRules)
					r.With(opUp).Post("/", alertingH.UpsertRule)
					r.Route("/{id}", func(r chi.Router) {
						r.With(opUp).Put("/", alertingH.UpdateRule)
						r.With(opUp).Delete("/", alertingH.DeleteRule)
					})
				})

				r.Route("/credentials", func(r chi.Router) {
					r.With(adminOnly).Put("/", adminClusterH.SetCredentials)
					r.With(adminOnly).Get("/test", adminClusterH.TestCredentials)
				})
			})
		})

		replH := handlers.NewReplicationHandler(deps.Repo, deps.Factory, deps.Creds, deps.Jobs, deps.Log)
		r.Route("/clusters/{cluster}/replication", func(r chi.Router) {
			r.Use(clusterAccess)
			r.Get("/", replH.Status)
			r.Get("/candidates", replH.Candidates)
			r.With(adminOnly).Post("/change-master", replH.ChangeMaster)
			r.Post("/change-master/dry-run", replH.ChangeMasterDryRun)
		})

		r.Route("/clusters/{cluster}/nodes/{hostname}/replication", func(r chi.Router) {
			r.Use(clusterAccess)
			r.With(adminOnly).Post("/delay", replH.SetReplicationDelay)
			r.With(adminOnly).Post("/stop", replH.StopReplica)
			r.With(adminOnly).Post("/start", replH.StartReplica)
		})

		userH := handlers.NewUserHandler(deps.Repo, deps.Factory, deps.Creds, deps.Log)
		r.Route("/clusters/{cluster}/users", func(r chi.Router) {
			r.Use(clusterAccess)
			r.Get("/", userH.List)
			r.With(adminOnly).Post("/", userH.Create)
			r.Get("/{username}/grants", userH.Grants)
			r.With(adminOnly).Put("/{username}", userH.RenameUser)
			r.With(adminOnly).Delete("/{username}", userH.Drop)
			r.With(adminOnly).Post("/{username}/grants", userH.Grant)
			r.With(adminOnly).Delete("/{username}/grants", userH.Revoke)
			r.With(adminOnly).Put("/{username}/password", userH.ChangePassword)
			r.With(adminOnly).Put("/{username}/lock", userH.LockUser)
			r.With(adminOnly).Put("/{username}/limits", userH.SetResourceLimits)
		})

		r.Route("/jobs", func(r chi.Router) {
			// Reads are available to any authenticated principal; mutations
			// (purge history, edit/trigger scheduled tasks, delete a job) are
			// gated to operator and above so a low-privilege user — including a
			// freshly self-provisioned SSO viewer — cannot disable monitoring or
			// destroy job history.
			r.Get("/", jobH.List)
			r.With(opUp).Delete("/", jobH.PurgeJobs)
			r.Get("/scheduled", jobH.ListScheduled)
			r.Route("/scheduled/tasks", func(r chi.Router) {
				r.Get("/", jobH.ListTasks)
				r.Route("/{key}", func(r chi.Router) {
					r.With(opUp).Put("/", jobH.UpdateTask)
					r.With(opUp).Post("/run", jobH.TriggerTask)
					r.Get("/runs", jobH.ListTaskRuns)
				})
			})
			r.Get("/{id}", jobH.Get)
			r.With(opUp).Delete("/{id}", jobH.DeleteJob)
		})

		r.Route("/reports", func(r chi.Router) {
			r.Use(featureGate("observability"))
			r.With(adminOnly).Get("/", jobH.ListReports)
			r.With(adminOnly).Get("/{id}", jobH.GetReport)
		})

		r.Route("/observability", func(r chi.Router) {
			r.Use(featureGate("observability"))
			r.Get("/catalog", observabilityH.Catalog)
		})
		r.With(featureGate("alerting")).Get("/alerting/catalog", alertingH.Catalog)
		r.With(featureGate("alerting")).Get("/alerting/contact-points", alertingH.ListContactPoints)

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
			r.With(adminOnly).Put("/", settingsH.UpdatePMMSettings)
			r.With(adminOnly).Post("/test", settingsH.TestPMMConnection)
		})
		r.Route("/admin/settings/advisor", func(r chi.Router) {
			r.Get("/", settingsH.GetAdvisorSettings)
			r.With(adminOnly).Put("/", settingsH.UpdateAdvisorSettings)
		})
		r.Route("/admin/settings/modules", func(r chi.Router) {
			r.Get("/", settingsH.GetModuleSettings)
			r.With(adminOnly).Put("/", settingsH.UpdateModuleSettings)
		})
		r.Route("/admin/alerting/contact-points", func(r chi.Router) {
			r.Use(featureGate("alerting"))
			r.Use(adminOnly)
			r.Get("/", alertingH.ListContactPoints)
			r.Post("/", alertingH.UpsertContactPoint)
			r.Route("/{id}", func(r chi.Router) {
				r.Put("/", alertingH.UpdateContactPoint)
				r.Delete("/", alertingH.DeleteContactPoint)
				r.Post("/test", alertingH.TestContactPoint)
			})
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
	if cfg.TLSCertFile != "" && cfg.TLSKeyFile != "" {
		httpSrv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	}

	return &Server{cfg: cfg, http: httpSrv, log: deps.Log, deps: deps}
}

// Start begins serving. Blocks until ctx is cancelled. When TLS cert/key are
// configured it serves HTTPS (TLS 1.3 minimum); otherwise plain HTTP for
// deployments where TLS is terminated upstream.
func (s *Server) Start(ctx context.Context) error {
	tlsEnabled := s.cfg.TLSCertFile != "" && s.cfg.TLSKeyFile != ""
	s.log.Info().Str("addr", s.cfg.ListenAddr).Bool("tls", tlsEnabled).Msg("dbctld listening")

	errCh := make(chan error, 1)
	go func() {
		var err error
		if tlsEnabled {
			err = s.http.ListenAndServeTLS(s.cfg.TLSCertFile, s.cfg.TLSKeyFile)
		} else {
			err = s.http.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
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

// tokenVerifier adapts *auth.Service to the middleware's TokenVerifier
// interface, flattening verified claims into the primitive tuple the middleware
// consumes. This keeps the middleware free of an auth-package dependency.
type tokenVerifier struct{ svc *auth.Service }

func (v tokenVerifier) VerifyAccessToken(token string) (role string, clusters []string, subject string, err error) {
	c, err := v.svc.VerifyAccessToken(token)
	if err != nil {
		return "", nil, "", err
	}
	return string(c.Role), c.Clusters, c.Subject, nil
}

func makeCapabilitiesHandler(writeMode bool, features FeatureFlags, repo store.ClusterRepo) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"write_mode": writeMode,
			"features":   handlers.ModuleFeatureMap(r.Context(), repo, features.Map()),
		})
	}
}

func moduleFeatureGate(repo store.ClusterRepo, fallback map[string]bool) func(string) func(http.Handler) http.Handler {
	return func(feature string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if handlers.ModuleFeatureMap(r.Context(), repo, fallback)[feature] {
					next.ServeHTTP(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
					"error":   "module disabled",
					"feature": feature,
				})
			})
		}
	}
}

func makeHealthHandler(oidcEnabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"status":       "ok",
			"version":      "0.5.0-13",
			"oidc_enabled": oidcEnabled,
		})
	}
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
