// Package scheduler runs the background tasks that keep PostgreSQL populated with
// MySQL state (so the UI reads cluster status, metrics, and trends from PostgreSQL
// instead of querying MySQL live) and that maintain the store itself (retention
// cleanup, report generation).
//
// Work is expressed as Tasks. A Task is one of:
//   - NodeCollector: gathers per-node MySQL data. The scheduler owns connection
//     management — on each cycle it opens at most one connection per
//     (node, credential-kind) and shares it among all due collectors of that kind,
//     so overlapping collectors never duplicate connections.
//   - Maintenance: runs once per cycle against PostgreSQL only (cleanup, reports).
//
// Every task is identified by a unique Key(). Schedules (enabled flag + interval)
// are persisted in scheduled_task_definitions and resolved on each loop iteration,
// so edits made through the API take effect without a restart. Each task execution
// is recorded as a scheduled_job_run row that the Tasks UI surfaces.
//
// The package depends only on the narrow Repo interface plus the MySQL client
// factory, credential provider, and logger — all injected — so it can later be
// lifted into a standalone service.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// ErrTaskRunning is returned by TriggerNow when the task is already executing.
var ErrTaskRunning = errors.New("task already running")

// ErrUnknownTask is returned when a key matches no registered task.
var ErrUnknownTask = errors.New("unknown task")

// CredKind selects which MySQL credentials a collector's connection uses.
// Collectors that share a CredKind also share the per-node connection within a cycle.
type CredKind int

const (
	CredReplication CredKind = iota
	CredManagement
	CredMonitor // read-only monitoring user (SELECT on perf_schema + PROCESS + REPLICATION CLIENT)
)

// Task types, surfaced to the UI for grouping/iconography.
const (
	TypeCollection = "collection"
	TypeMonitoring = "monitoring"
	TypeCleanup    = "cleanup"
	TypeReport     = "report"
)

// Run accumulates the row count and execution log for one task execution.
type Run struct {
	rows   int64
	logMu  sync.Mutex
	logBuf strings.Builder
}

// AddRows records n rows written. Safe for concurrent use.
func (r *Run) AddRows(n int64) { atomic.AddInt64(&r.rows, n) }

// Rows returns the rows written so far.
func (r *Run) Rows() int64 { return atomic.LoadInt64(&r.rows) }

// Log appends a line to the run's execution log. Safe for concurrent use.
func (r *Run) Log(line string) {
	r.logMu.Lock()
	if r.logBuf.Len() > 0 {
		r.logBuf.WriteByte('\n')
	}
	r.logBuf.WriteString(line)
	r.logMu.Unlock()
}

// LogOutput returns the full log captured so far.
func (r *Run) LogOutput() string {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	return r.logBuf.String()
}

// Task is the common unit the scheduler drives. The scheduler resolves the
// effective interval and enabled flag from the persisted definition; DefaultInterval
// is only the seed value used the first time the task is registered.
type Task interface {
	Key() string
	DisplayName() string
	Description() string
	Type() string
	DefaultInterval() time.Duration
}

// NodeCollector is a Task that gathers per-node MySQL data using a connection the
// scheduler supplies (and shares with other collectors of the same CredKind).
type NodeCollector interface {
	Task
	Cred() CredKind
	// RunNode is invoked once per node. When the connection could not be
	// established client is nil and connErr explains why — collectors that record
	// reachability should persist an unreachable sample; others should return nil
	// to skip the node. Returning a non-nil error marks the run failed (used by the
	// replication_lag monitor to surface threshold breaches as "Error").
	RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error
}

// Maintenance is a Task that runs once per cycle against PostgreSQL only.
type Maintenance interface {
	Task
	Run(ctx context.Context, run *Run) error
}

// Repo is the narrow data dependency the scheduler engine needs. The concrete
// store.ClusterRepo satisfies it. Tasks hold their own (wider) repo references for
// the tables they read/write.
type Repo interface {
	List(ctx context.Context) ([]*store.ClusterSummary, error)
	Get(ctx context.Context, name string) (*store.Cluster, error)

	StartScheduledRun(ctx context.Context, probeKey string, startedAt time.Time) (int64, error)
	FinishScheduledRun(ctx context.Context, id int64, status string, finishedAt time.Time, clusters, nodes int, rows int64, errMsg, logOutput string) error
	ListScheduledRuns(ctx context.Context, limit int) ([]*store.ScheduledRun, error)
	ListLatestScheduledRunsPerTask(ctx context.Context) ([]*store.ScheduledRun, error)

	ListTaskDefinitions(ctx context.Context) ([]*store.ScheduledTaskDefinition, error)
	GetTaskDefinition(ctx context.Context, key string) (*store.ScheduledTaskDefinition, error)
	SeedTaskDefinition(ctx context.Context, def *store.ScheduledTaskDefinition) error
	UpdateTaskDefinition(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error

	// ClaimTriggeredTasks returns and clears tasks the HTTP SERVER requested to
	// run immediately (cross-process trigger). Drives manual "Run now".
	ClaimTriggeredTasks(ctx context.Context) ([]string, error)
}

// defaultNodeConcurrency bounds how many node collections run in parallel per
// cycle when no explicit limit is configured.
const defaultNodeConcurrency = 8

// nodeConnector is the narrow connection dependency the scheduler needs. The
// concrete *mysqlclient.NodeClientFactory satisfies it; tests inject a fake to
// simulate slow/unreachable nodes and to count in-flight connections.
type nodeConnector interface {
	Connect(ctx context.Context, addr mysqlclient.NodeAddr, username string, password []byte) (*mysqlclient.NodeClient, error)
}

// Scheduler ticks registered tasks on their (DB-resolved) intervals.
type Scheduler struct {
	repo    Repo
	factory nodeConnector
	creds   credentials.Provider
	log     *logger.Logger

	// nodeConcurrency caps parallel per-node collections within a cycle so a slow
	// node only ties up one slot rather than serializing every other node.
	nodeConcurrency int

	tasks []Task
	byKey map[string]Task

	mu      sync.Mutex
	running map[string]bool      // tasks currently executing (scheduled or manual)
	lastRun map[string]time.Time // last dispatch time per task key
}

// New builds a Scheduler. Register tasks before calling Run.
func New(repo Repo, factory *mysqlclient.NodeClientFactory, creds credentials.Provider, log *logger.Logger) *Scheduler {
	return &Scheduler{
		repo:            repo,
		factory:         factory,
		creds:           creds,
		log:             log,
		nodeConcurrency: defaultNodeConcurrency,
		byKey:           map[string]Task{},
		running:         map[string]bool{},
		lastRun:         map[string]time.Time{},
	}
}

// WithNodeConcurrency sets the max number of node collections that run in
// parallel per cycle. Values <= 0 keep the default. Returns the scheduler for
// chaining at wiring time.
func (s *Scheduler) WithNodeConcurrency(n int) *Scheduler {
	if n > 0 {
		s.nodeConcurrency = n
	}
	return s
}

// Register adds a task to the schedule. Duplicate keys are ignored (the first wins),
// which is the in-process guard against accidentally registering a task twice.
func (s *Scheduler) Register(t Task) {
	if _, dup := s.byKey[t.Key()]; dup {
		s.log.Warn().Str("task", t.Key()).Msg("scheduler: duplicate task key ignored")
		return
	}
	s.byKey[t.Key()] = t
	s.tasks = append(s.tasks, t)
}

// Run drives the schedule until ctx is cancelled. Definitions are seeded once,
// then re-read every iteration so API edits take effect live.
func (s *Scheduler) Run(ctx context.Context) {
	s.seed(ctx)
	s.hydrateLastRun(ctx)

	s.log.Info().Int("tasks", len(s.tasks)).Msg("scheduler started")

	for {
		// Read the definitions once per iteration and reuse them for both
		// dispatch and the sleep calculation — keeps the per-loop DB cost to a
		// single small SELECT.
		defs := s.definitions(ctx)
		s.tick(ctx, defs)
		s.pollTriggers(ctx)

		sleep := s.sleepUntilNext(defs)
		select {
		case <-ctx.Done():
			s.log.Info().Msg("scheduler stopping")
			return
		case <-time.After(sleep):
		}
	}
}

// seed inserts a definition row for every registered task (idempotent: existing
// rows — including the user's enabled/interval edits — are left untouched).
func (s *Scheduler) seed(ctx context.Context) {
	for _, t := range s.tasks {
		def := &store.ScheduledTaskDefinition{
			ProbeKey:        t.Key(),
			DisplayName:     t.DisplayName(),
			Description:     t.Description(),
			TaskType:        t.Type(),
			Enabled:         true,
			IntervalSeconds: int(t.DefaultInterval().Seconds()),
		}
		if err := s.repo.SeedTaskDefinition(ctx, def); err != nil {
			s.log.Warn().Err(err).Str("task", t.Key()).Msg("scheduler: seed definition failed")
		}
	}
}

// hydrateLastRun seeds in-memory lastRun from the most recent persisted run per
// task, so a restart does not immediately re-fire tasks that ran recently (e.g.
// the monthly report). Uses a per-probe-key query so high-frequency tasks cannot
// push daily task records beyond a flat LIMIT.
func (s *Scheduler) hydrateLastRun(ctx context.Context) {
	runs, err := s.repo.ListLatestScheduledRunsPerTask(ctx)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range runs {
		// Only seed from completed runs. A stuck "running" row (FinishedAt=nil)
		// means the previous run didn't finish — the task should re-fire on restart.
		if _, seen := s.lastRun[r.ProbeKey]; !seen && r.FinishedAt != nil {
			s.lastRun[r.ProbeKey] = r.StartedAt
		}
	}
}

// tick dispatches every task whose schedule is due, using the supplied definitions.
func (s *Scheduler) tick(ctx context.Context, defs map[string]*store.ScheduledTaskDefinition) {
	now := time.Now()

	var dueNode []NodeCollector
	var dueMaint []Maintenance

	for _, t := range s.tasks {
		enabled, interval := s.effective(t, defs[t.Key()])
		if !enabled || interval <= 0 { // disabled or manual-only
			continue
		}
		s.mu.Lock()
		due := !s.running[t.Key()] && !now.Before(s.lastRun[t.Key()].Add(interval))
		if due {
			s.running[t.Key()] = true
			s.lastRun[t.Key()] = now
		}
		s.mu.Unlock()
		if !due {
			continue
		}
		switch tt := t.(type) {
		case NodeCollector:
			dueNode = append(dueNode, tt)
		case Maintenance:
			dueMaint = append(dueMaint, tt)
		}
	}

	// Scheduled completion only clears the running flag — lastRun was set at
	// dispatch above, so the cadence stays measured from dispatch time (matching
	// the original scheduler), independent of how long a cycle takes.
	if len(dueNode) > 0 {
		for _, c := range dueNode {
			s.log.Debug().Str("task", c.Key()).Msg("scheduler: dispatching")
		}
		s.runNodeCollectors(ctx, dueNode)
		s.clearRunning(nodeKeys(dueNode)...)
	}
	for _, m := range dueMaint {
		s.log.Debug().Str("task", m.Key()).Msg("scheduler: dispatching")
		s.runMaintenance(ctx, m)
		s.clearRunning(m.Key())
	}
}

// effective resolves the enabled flag + interval for a task from its definition,
// falling back to the task default when no definition is present.
func (s *Scheduler) effective(t Task, def *store.ScheduledTaskDefinition) (bool, time.Duration) {
	if def == nil {
		return true, t.DefaultInterval()
	}
	return def.Enabled, time.Duration(def.IntervalSeconds) * time.Second
}

func (s *Scheduler) definitions(ctx context.Context) map[string]*store.ScheduledTaskDefinition {
	out := map[string]*store.ScheduledTaskDefinition{}
	defs, err := s.repo.ListTaskDefinitions(ctx)
	if err != nil {
		s.log.Debug().Err(err).Msg("scheduler: list definitions failed; using defaults")
		return out
	}
	for _, d := range defs {
		out[d.ProbeKey] = d
	}
	return out
}

// sleepUntilNext returns how long to sleep until the soonest task is due, clamped
// to [1s, 30s] so live edits (shorter intervals, enable toggles) are picked up
// promptly even when everything is idle.
func (s *Scheduler) sleepUntilNext(defs map[string]*store.ScheduledTaskDefinition) time.Duration {
	sleep := 30 * time.Second
	s.mu.Lock()
	for _, t := range s.tasks {
		enabled, interval := s.effective(t, defs[t.Key()])
		if !enabled || interval <= 0 {
			continue
		}
		if d := time.Until(s.lastRun[t.Key()].Add(interval)); d < sleep {
			sleep = d
		}
	}
	s.mu.Unlock()
	if sleep < time.Second {
		sleep = time.Second
	}
	return sleep
}

// ── execution ─────────────────────────────────────────────────────────────────

type runState struct {
	id  int64
	run *Run

	// mu guards nodes and err, which are merged from parallel node goroutines.
	mu    sync.Mutex
	nodes int
	err   error
}

// merge records one node's outcome for a collector under the runState lock.
func (st *runState) merge(err error) {
	st.mu.Lock()
	st.nodes++
	if err != nil && st.err == nil {
		st.err = err // first error wins; order is nondeterministic under parallelism
	}
	st.mu.Unlock()
}

// nodeJob is one unit of parallel work: run every collector of a credential kind
// against a single node, using a connection opened for that node. The password is
// a per-job clone owned by the job and zeroed once the job completes.
type nodeJob struct {
	cluster    *store.Cluster
	node       *store.Node
	user       string
	pwd        []byte
	collectors []NodeCollector
}

// runNodeCollectors executes all given collectors across every cluster node.
//
// Phase A (sequential, on the caller goroutine) resolves clusters and credentials
// and builds a flat list of per-node jobs — keeping the PostgreSQL/Vault calls
// serial avoids an unbounded credential fan-out. Phase B runs the jobs with
// bounded parallelism so a slow or unreachable node only ties up one of
// nodeConcurrency slots instead of stalling every other node.
func (s *Scheduler) runNodeCollectors(ctx context.Context, collectors []NodeCollector) {
	start := time.Now()
	states := make(map[string]*runState, len(collectors))
	for _, c := range collectors {
		id, err := s.repo.StartScheduledRun(ctx, c.Key(), start)
		if err != nil {
			s.log.Debug().Err(err).Str("task", c.Key()).Msg("scheduler: start run record failed")
		}
		states[c.Key()] = &runState{id: id, run: &Run{}}
	}

	clusters := 0
	summaries, err := s.repo.List(ctx)
	if err != nil {
		s.log.Warn().Err(err).Msg("scheduler: list clusters failed")
	} else {
		byCred := map[CredKind][]NodeCollector{}
		for _, c := range collectors {
			byCred[c.Cred()] = append(byCred[c.Cred()], c)
		}

		// ── Phase A: build the per-node job list (sequential) ──────────────────
		var jobs []nodeJob
		for _, sum := range summaries {
			if ctx.Err() != nil {
				break
			}
			cl, err := s.repo.Get(ctx, sum.Name)
			if err != nil {
				s.log.Warn().Err(err).Str("cluster", sum.Name).Msg("scheduler: get cluster failed")
				continue
			}
			clusters++

			for kind, kcollectors := range byCred {
				user, pwd, cerr := s.credsFor(ctx, kind, cl)
				if cerr != nil {
					s.log.Warn().Err(cerr).Str("cluster", cl.Name).Msg("scheduler: credential error")
					continue
				}
				for _, node := range cl.Nodes {
					// Clone the password per job so each goroutine owns its copy and
					// can zero it on completion without racing other in-flight dials.
					pcopy := append([]byte(nil), pwd...)
					jobs = append(jobs, nodeJob{
						cluster:    cl,
						node:       node,
						user:       user,
						pwd:        pcopy,
						collectors: kcollectors,
					})
				}
				// The shared slice is no longer dialed with — each job holds its clone.
				credentials.ZeroBytes(pwd)
			}
		}

		// ── Phase B: run jobs with bounded parallelism ─────────────────────────
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(s.nodeConcurrency)
		for _, j := range jobs {
			j := j
			g.Go(func() error {
				defer credentials.ZeroBytes(j.pwd)
				if gctx.Err() != nil {
					return nil
				}
				s.withNode(gctx, j.node, j.user, j.pwd, func(client *mysqlclient.NodeClient, connErr error) {
					for _, c := range j.collectors {
						st := states[c.Key()]
						if connErr != nil {
							st.run.Log(fmt.Sprintf("[%s/%s] connect failed: %s", j.cluster.Name, j.node.Hostname, connErr))
							_ = c.RunNode(gctx, st.run, j.cluster.Name, j.node, client, connErr)
							st.merge(nil)
						} else if e := c.RunNode(gctx, st.run, j.cluster.Name, j.node, client, nil); e != nil {
							s.log.Debug().Err(e).Str("task", c.Key()).Str("node", j.node.Hostname).Msg("scheduler: collector failed")
							st.run.Log(fmt.Sprintf("[%s/%s] error: %s", j.cluster.Name, j.node.Hostname, e))
							st.merge(e)
						} else {
							st.run.Log(fmt.Sprintf("[%s/%s] ok", j.cluster.Name, j.node.Hostname))
							st.merge(nil)
						}
					}
				})
				// Never return non-nil: a returned error cancels gctx and aborts
				// sibling nodes. Collector errors are recorded in run state only.
				return nil
			})
		}
		_ = g.Wait()
	}

	fin := time.Now()
	// Use context.Background() so FinishScheduledRun completes even when the
	// parent ctx is cancelled (SIGTERM), preventing stuck "running" rows.
	finCtx := context.Background()
	for _, c := range collectors {
		st := states[c.Key()]
		status, emsg := "ok", ""
		if st.err != nil {
			status, emsg = "failed", st.err.Error()
		}
		if ferr := s.repo.FinishScheduledRun(finCtx, st.id, status, fin, clusters, st.nodes, st.run.Rows(), emsg, st.run.LogOutput()); ferr != nil {
			s.log.Debug().Err(ferr).Str("task", c.Key()).Msg("scheduler: finish run record failed")
		}
		s.log.Info().Str("task", c.Key()).Int("nodes", st.nodes).Int64("rows", st.run.Rows()).Msg("scheduler: collector cycle complete")
	}
}

// runMaintenance executes a single PostgreSQL-only task.
func (s *Scheduler) runMaintenance(ctx context.Context, m Maintenance) {
	start := time.Now()
	id, _ := s.repo.StartScheduledRun(ctx, m.Key(), start)
	run := &Run{}
	err := m.Run(ctx, run)

	status, emsg := "ok", ""
	if err != nil {
		status, emsg = "failed", err.Error()
		s.log.Debug().Err(err).Str("task", m.Key()).Msg("scheduler: maintenance failed")
	}
	// context.Background() so the UPDATE completes even on SIGTERM.
	if ferr := s.repo.FinishScheduledRun(context.Background(), id, status, time.Now(), 0, 0, run.Rows(), emsg, run.LogOutput()); ferr != nil {
		s.log.Debug().Err(ferr).Str("task", m.Key()).Msg("scheduler: finish run record failed")
	}
	s.log.Info().Str("task", m.Key()).Int64("rows", run.Rows()).Msg("scheduler: maintenance complete")
}

// withNode opens a short-lived connection to a node and invokes fn. On connection
// failure fn is still called with a nil client and the error.
func (s *Scheduler) withNode(parent context.Context, node *store.Node, user string, pwd []byte, fn func(client *mysqlclient.NodeClient, connErr error)) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()

	client, err := s.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, user, pwd)
	if err != nil {
		fn(nil, err)
		return
	}
	defer client.Close()
	fn(client, nil)
}

func (s *Scheduler) credsFor(ctx context.Context, kind CredKind, cl *store.Cluster) (string, []byte, error) {
	switch kind {
	case CredManagement:
		return s.creds.GetManagementPassword(ctx, cl)
	case CredMonitor:
		return s.creds.GetMonitorPassword(ctx, cl)
	default: // CredMonitor + CredReplication (deprecated — collapsed into monitor tier)
		return s.creds.GetMonitorPassword(ctx, cl)
	}
}

// ── running guard ───────────────────────────────────────────────────────────────

// clearRunning marks scheduled tasks as no longer running WITHOUT touching
// lastRun, so the next fire stays at dispatch_time + interval.
func (s *Scheduler) clearRunning(keys ...string) {
	s.mu.Lock()
	for _, k := range keys {
		s.running[k] = false
	}
	s.mu.Unlock()
}

// release ends a manual (run-now) execution: it clears the running flag and
// resets lastRun so the periodic schedule continues from the manual run rather
// than firing again immediately.
func (s *Scheduler) release(key string) {
	s.mu.Lock()
	s.running[key] = false
	s.lastRun[key] = time.Now()
	s.mu.Unlock()
}

func nodeKeys(cs []NodeCollector) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Key()
	}
	return out
}
