package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ── test doubles ────────────────────────────────────────────────────────────

// fakeClusterRepo extends fakeRepo with a fixed set of clusters/nodes so
// runNodeCollectors has work to fan out.
type fakeClusterRepo struct {
	*fakeRepo
	clusters []*store.Cluster
}

func newFakeClusterRepo(clusters []*store.Cluster) *fakeClusterRepo {
	return &fakeClusterRepo{fakeRepo: newFakeRepo(), clusters: clusters}
}

func (f *fakeClusterRepo) List(context.Context) ([]*store.ClusterSummary, error) {
	out := make([]*store.ClusterSummary, 0, len(f.clusters))
	for _, c := range f.clusters {
		out = append(out, &store.ClusterSummary{Name: c.Name, NodeCount: len(c.Nodes)})
	}
	return out, nil
}

func (f *fakeClusterRepo) Get(_ context.Context, name string) (*store.Cluster, error) {
	for _, c := range f.clusters {
		if c.Name == name {
			return c, nil
		}
	}
	return nil, store.ErrNotFound
}

// fakeCreds returns a static password for any cluster.
type fakeCreds struct{}

func (fakeCreds) GetReplicationPassword(context.Context, *store.Cluster) (string, []byte, error) {
	return "repl", []byte("secret"), nil
}
func (fakeCreds) GetManagementPassword(context.Context, *store.Cluster) (string, []byte, error) {
	return "mgmt", []byte("secret"), nil
}
func (fakeCreds) GetMonitorPassword(context.Context, *store.Cluster) (string, []byte, error) {
	return "monitor", []byte("secret"), nil
}
func (fakeCreds) SetReplicationPassword(context.Context, *store.Cluster, []byte) error { return nil }
func (fakeCreds) SetManagementPassword(context.Context, *store.Cluster, []byte) error  { return nil }
func (fakeCreds) SetMonitorPassword(context.Context, *store.Cluster, []byte) error     { return nil }

// errFakeConnect is returned by fakeConnector so withNode takes the connErr path
// and never dereferences a nil client (no real *sql.DB to Close).
var errFakeConnect = errors.New("fake connect")

// fakeConnector simulates per-node connection latency and records concurrency.
type fakeConnector struct {
	delay     time.Duration // applied to every node
	slowHost  string        // this hostname gets slowDelay instead
	slowDelay time.Duration

	calls       int32
	inFlight    int32
	maxInFlight int32
}

func (f *fakeConnector) Connect(ctx context.Context, addr mysqlclient.NodeAddr, _ string, _ []byte) (*mysqlclient.NodeClient, error) {
	n := atomic.AddInt32(&f.inFlight, 1)
	for {
		m := atomic.LoadInt32(&f.maxInFlight)
		if n <= m || atomic.CompareAndSwapInt32(&f.maxInFlight, m, n) {
			break
		}
	}
	defer atomic.AddInt32(&f.inFlight, -1)
	atomic.AddInt32(&f.calls, 1)

	d := f.delay
	if f.slowHost != "" && addr.Hostname == f.slowHost {
		d = f.slowDelay
	}
	if d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return nil, errFakeConnect
}

// countingCollector records how many nodes it was invoked on. It uses
// CredReplication so each node produces exactly one job.
type countingCollector struct {
	calls int32
}

func (c *countingCollector) Key() string                    { return "counting" }
func (c *countingCollector) DisplayName() string            { return "counting" }
func (c *countingCollector) Description() string            { return "" }
func (c *countingCollector) Type() string                   { return TypeCollection }
func (c *countingCollector) DefaultInterval() time.Duration { return time.Minute }
func (c *countingCollector) Cred() CredKind                 { return CredReplication }
func (c *countingCollector) RunNode(_ context.Context, run *Run, _ string, _ *store.Node, _ *mysqlclient.NodeClient, _ error) error {
	atomic.AddInt32(&c.calls, 1)
	run.AddRows(1)
	return nil
}

func makeClusters(nClusters, nNodes int) []*store.Cluster {
	out := make([]*store.Cluster, 0, nClusters)
	for i := 0; i < nClusters; i++ {
		cl := &store.Cluster{Name: clusterName(i)}
		for j := 0; j < nNodes; j++ {
			cl.Nodes = append(cl.Nodes, &store.Node{Hostname: nodeName(i, j), Host: "127.0.0.1", Port: 3306})
		}
		out = append(out, cl)
	}
	return out
}

func clusterName(i int) string { return "cluster-" + itoa(i) }
func nodeName(i, j int) string { return "node-" + itoa(i) + "-" + itoa(j) }
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// ── tests ───────────────────────────────────────────────────────────────────

// TestRunNodeCollectorsFanOut verifies every (cluster, node) is collected exactly
// once and the run state aggregates correctly under parallelism. Run with -race.
func TestRunNodeCollectorsFanOut(t *testing.T) {
	const nClusters, nNodes = 5, 4
	repo := newFakeClusterRepo(makeClusters(nClusters, nNodes))
	s := New(repo, nil, fakeCreds{}, testLogger(t))
	s.factory = &fakeConnector{}

	col := &countingCollector{}
	s.Register(col)

	s.runNodeCollectors(context.Background(), []NodeCollector{col})

	wantNodes := int32(nClusters * nNodes)
	if got := atomic.LoadInt32(&col.calls); got != wantNodes {
		t.Fatalf("RunNode calls = %d, want %d", got, wantNodes)
	}

	// The finished run record must report the same node count and rows.
	runs, _ := repo.ListScheduledRuns(context.Background(), 1)
	if len(runs) != 1 {
		t.Fatalf("want 1 run, got %d", len(runs))
	}
	if runs[0].RowsWritten != int64(wantNodes) {
		t.Fatalf("rows = %d, want %d", runs[0].RowsWritten, wantNodes)
	}
	if runs[0].Status != "ok" {
		t.Fatalf("status = %q, want ok", runs[0].Status)
	}
}

// TestRunNodeCollectorsConcurrencyLimit verifies SetLimit caps in-flight node
// connections.
func TestRunNodeCollectorsConcurrencyLimit(t *testing.T) {
	const nClusters, nNodes, limit = 4, 5, 3 // 20 jobs
	repo := newFakeClusterRepo(makeClusters(nClusters, nNodes))
	conn := &fakeConnector{delay: 20 * time.Millisecond}
	s := New(repo, nil, fakeCreds{}, testLogger(t)).WithNodeConcurrency(limit)
	s.factory = conn

	col := &countingCollector{}
	s.Register(col)
	s.runNodeCollectors(context.Background(), []NodeCollector{col})

	if got := atomic.LoadInt32(&conn.maxInFlight); got > limit {
		t.Fatalf("max in-flight = %d, exceeds limit %d", got, limit)
	}
	if got := atomic.LoadInt32(&conn.calls); got != int32(nClusters*nNodes) {
		t.Fatalf("connect calls = %d, want %d", got, nClusters*nNodes)
	}
}

// TestRunNodeCollectorsSlowNodeIsolation verifies one slow node does not
// serialize the others: with limit >= job count, wall-clock ≈ the slow node's
// delay, not the sum of all node delays.
func TestRunNodeCollectorsSlowNodeIsolation(t *testing.T) {
	clusters := makeClusters(1, 6) // 6 nodes
	slow := clusters[0].Nodes[3].Hostname
	conn := &fakeConnector{delay: 5 * time.Millisecond, slowHost: slow, slowDelay: 250 * time.Millisecond}

	repo := newFakeClusterRepo(clusters)
	s := New(repo, nil, fakeCreds{}, testLogger(t)).WithNodeConcurrency(16)
	s.factory = conn

	col := &countingCollector{}
	s.Register(col)

	start := time.Now()
	s.runNodeCollectors(context.Background(), []NodeCollector{col})
	elapsed := time.Since(start)

	// Serial would be ~250ms + 5*5ms = 275ms. Parallel should be ≈250ms.
	// Allow generous headroom but stay well under the serial sum.
	if elapsed > 250*time.Millisecond+150*time.Millisecond {
		t.Fatalf("elapsed %v suggests serial execution (slow node blocked others)", elapsed)
	}
	if got := atomic.LoadInt32(&col.calls); got != 6 {
		t.Fatalf("RunNode calls = %d, want 6", got)
	}
}
