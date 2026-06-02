// Package scheduler runs the background jobs that collect MySQL state into
// PostgreSQL so the UI reads cluster status, metrics, and trends from PostgreSQL
// instead of querying MySQL live on every request.
//
// Work is expressed as Probes. The scheduler owns connection management: on each
// cycle it opens at most one connection per (node, credential-kind) and shares it
// among all due probes of that kind, so overlapping collectors never duplicate
// connections. Each probe execution is recorded as a scheduled_job_run row that
// the Jobs UI surfaces.
package scheduler

import (
	"context"
	"sync/atomic"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// Scope determines how the scheduler drives a probe.
type Scope int

const (
	PerNode    Scope = iota // RunNode is called once per node, sharing the connection
	PerCluster              // RunCluster is called once per cluster
)

// CredKind selects which MySQL credentials a probe's connection uses. Probes that
// share a CredKind also share the per-node connection within a cycle.
type CredKind int

const (
	CredReplication CredKind = iota
	CredManagement
)

// Run accumulates the row count a probe writes during one execution.
type Run struct{ rows int64 }

// AddRows records n rows written. Safe for concurrent use.
func (r *Run) AddRows(n int64) { atomic.AddInt64(&r.rows, n) }

// Rows returns the rows written so far.
func (r *Run) Rows() int64 { return atomic.LoadInt64(&r.rows) }

// Probe is a unit of background collection. A probe declares its cadence, scope,
// and credential kind; the scheduler supplies a live connection.
type Probe interface {
	Key() string
	Interval() time.Duration
	Scope() Scope
	Cred() CredKind
	// RunNode is invoked once per node for PerNode probes. When the connection
	// could not be established client is nil and connErr explains why — probes that
	// record reachability (cluster_poll) should persist an unreachable sample;
	// others should return nil to skip the node.
	RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error
	// RunCluster is invoked once per cluster for PerCluster probes.
	RunCluster(ctx context.Context, run *Run, cluster *store.Cluster) error
}

// Options configures retention behaviour the scheduler applies itself when
// TimescaleDB retention policies are not available.
type Options struct {
	RetentionDays    int
	TimescaleEnabled bool          // when true, retention is handled by Timescale policies
	CleanupInterval  time.Duration // cadence for the built-in plain-PostgreSQL cleanup
}

// Scheduler ticks registered probes on their intervals.
type Scheduler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
	probes  []Probe
	opts    Options
}

// New builds a Scheduler. Register probes before calling Run.
func New(repo store.ClusterRepo, factory *mysqlclient.NodeClientFactory, creds credentials.Provider, log *logger.Logger, opts Options) *Scheduler {
	if opts.CleanupInterval <= 0 {
		opts.CleanupInterval = time.Hour
	}
	return &Scheduler{repo: repo, factory: factory, creds: creds, log: log, opts: opts}
}

// Register adds a probe to the schedule.
func (s *Scheduler) Register(p Probe) { s.probes = append(s.probes, p) }

// Run drives the schedule until ctx is cancelled. Every probe is seeded
// immediately so the UI has data without waiting a full interval.
func (s *Scheduler) Run(ctx context.Context) {
	s.log.Info().
		Int("probes", len(s.probes)).
		Bool("timescale", s.opts.TimescaleEnabled).
		Int("retention_days", s.opts.RetentionDays).
		Msg("scheduler started")

	now := time.Now()
	next := make(map[Probe]time.Time, len(s.probes))
	for _, p := range s.probes {
		next[p] = now // due immediately on first iteration
	}
	nextCleanup := now.Add(s.opts.CleanupInterval)

	for {
		now = time.Now()

		var due []Probe
		for _, p := range s.probes {
			if !next[p].After(now) {
				due = append(due, p)
				next[p] = now.Add(p.Interval())
			}
		}
		if len(due) > 0 {
			s.runDue(ctx, due)
		}

		if !nextCleanup.After(time.Now()) {
			s.cleanup(ctx)
			nextCleanup = time.Now().Add(s.opts.CleanupInterval)
		}

		// Sleep until the next probe (or cleanup) is due.
		sleep := s.opts.CleanupInterval
		for _, p := range s.probes {
			if d := time.Until(next[p]); d < sleep {
				sleep = d
			}
		}
		if d := time.Until(nextCleanup); d < sleep {
			sleep = d
		}
		if sleep < time.Second {
			sleep = time.Second
		}

		select {
		case <-ctx.Done():
			s.log.Info().Msg("scheduler stopping")
			return
		case <-time.After(sleep):
		}
	}
}

func (s *Scheduler) runDue(ctx context.Context, due []Probe) {
	var perNode []Probe
	for _, p := range due {
		switch p.Scope() {
		case PerNode:
			perNode = append(perNode, p)
		case PerCluster:
			s.runPerCluster(ctx, p)
		}
	}
	if len(perNode) > 0 {
		s.runPerNode(ctx, perNode)
	}
}

type runState struct {
	id    int64
	run   *Run
	nodes int
	err   error
}

// runPerNode executes all due PerNode probes, opening one connection per
// (node, credential-kind) and sharing it among probes of that kind.
func (s *Scheduler) runPerNode(ctx context.Context, probes []Probe) {
	start := time.Now()
	states := make(map[Probe]*runState, len(probes))
	for _, p := range probes {
		id, err := s.repo.StartScheduledRun(ctx, p.Key(), start)
		if err != nil {
			s.log.Debug().Err(err).Str("probe", p.Key()).Msg("scheduler: start run record failed")
		}
		states[p] = &runState{id: id, run: &Run{}}
	}

	clusters := 0
	summaries, err := s.repo.List(ctx)
	if err != nil {
		s.log.Warn().Err(err).Msg("scheduler: list clusters failed")
	} else {
		// Group probes by credential kind once.
		byCred := map[CredKind][]Probe{}
		for _, p := range probes {
			byCred[p.Cred()] = append(byCred[p.Cred()], p)
		}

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

			for kind, kprobes := range byCred {
				user, pwd, cerr := s.credsFor(ctx, kind, cl)
				if cerr != nil {
					s.log.Warn().Err(cerr).Str("cluster", cl.Name).Msg("scheduler: credential error")
					continue
				}
				for _, node := range cl.Nodes {
					if ctx.Err() != nil {
						break
					}
					s.withNode(ctx, node, user, pwd, func(client *mysqlclient.NodeClient, connErr error) {
						for _, p := range kprobes {
							st := states[p]
							if e := p.RunNode(ctx, st.run, cl.Name, node, client, connErr); e != nil {
								s.log.Debug().Err(e).Str("probe", p.Key()).Str("node", node.Hostname).Msg("scheduler: probe failed")
								st.err = e
							}
							st.nodes++
						}
					})
				}
				credentials.ZeroBytes(pwd)
			}
		}
	}

	fin := time.Now()
	for p, st := range states {
		status, emsg := "ok", ""
		if st.err != nil {
			status, emsg = "failed", st.err.Error()
		}
		if ferr := s.repo.FinishScheduledRun(ctx, st.id, status, fin, clusters, st.nodes, st.run.Rows(), emsg); ferr != nil {
			s.log.Debug().Err(ferr).Str("probe", p.Key()).Msg("scheduler: finish run record failed")
		}
		s.log.Debug().Str("probe", p.Key()).Int("nodes", st.nodes).Int64("rows", st.run.Rows()).Msg("scheduler: probe cycle complete")
	}
}

// runPerCluster executes a single PerCluster probe across all clusters.
func (s *Scheduler) runPerCluster(ctx context.Context, p Probe) {
	start := time.Now()
	id, _ := s.repo.StartScheduledRun(ctx, p.Key(), start)
	run := &Run{}
	clusters := 0
	var lastErr error

	summaries, err := s.repo.List(ctx)
	if err == nil {
		for _, sum := range summaries {
			if ctx.Err() != nil {
				break
			}
			cl, gerr := s.repo.Get(ctx, sum.Name)
			if gerr != nil {
				continue
			}
			clusters++
			if e := p.RunCluster(ctx, run, cl); e != nil {
				lastErr = e
			}
		}
	} else {
		lastErr = err
	}

	status, emsg := "ok", ""
	if lastErr != nil {
		status, emsg = "failed", lastErr.Error()
	}
	_ = s.repo.FinishScheduledRun(ctx, id, status, time.Now(), clusters, 0, run.Rows(), emsg)
}

// withNode opens a short-lived connection to a node and invokes fn. On connection
// failure fn is still called with a nil client and the error, so reachability-aware
// probes can record the node as down.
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
	if kind == CredManagement {
		return s.creds.GetManagementPassword(ctx, cl)
	}
	return s.creds.GetReplicationPassword(ctx, cl)
}

// cleanup applies the retention policy on plain PostgreSQL. When TimescaleDB is
// enabled its retention policies handle this and we skip.
func (s *Scheduler) cleanup(ctx context.Context) {
	if s.opts.TimescaleEnabled || s.opts.RetentionDays <= 0 {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -s.opts.RetentionDays)
	type deleter struct {
		name string
		fn   func(context.Context, time.Time) (int64, error)
	}
	for _, d := range []deleter{
		{"node_status_samples", s.repo.DeleteNodeStatusSamplesBefore},
		{"metrics_samples", s.repo.DeleteMetricsSamplesBefore},
		{"slow_query_snapshots", s.repo.DeleteSlowQuerySnapshotsBefore},
		{"table_stat_snapshots", s.repo.DeleteTableStatSnapshotsBefore},
		{"index_usage_snapshots", s.repo.DeleteIndexUsageSnapshotsBefore},
	} {
		if n, err := d.fn(ctx, cutoff); err != nil {
			s.log.Debug().Err(err).Str("table", d.name).Msg("scheduler: retention cleanup failed")
		} else if n > 0 {
			s.log.Info().Int64("deleted", n).Str("table", d.name).Msg("scheduler: pruned old rows")
		}
	}
}
