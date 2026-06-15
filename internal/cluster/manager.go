package cluster

import (
	"context"
	"fmt"
	"sync"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Manager orchestrates multi-node operations against a single MySQL cluster.
// Passwords are provided at construction time as []byte and held only for the
// lifetime of the Manager. They are NOT zeroed here — the caller manages zeroing.
type Manager struct {
	cluster  *store.Cluster
	factory  *mysqlclient.NodeClientFactory
	replUser string
	replPwd  []byte // replication user password — caller must zero after Manager use
	mgmtUser string // management user for write-path ops (STOP/START REPLICA, SET GLOBAL)
	mgmtPwd  []byte // falls back to replUser/replPwd when empty
	ckpts    CheckpointReader // optional: last-master GTID history for emergency gap analysis
	log      *logger.Logger
}

// CheckpointReader exposes the last recorded master GTID checkpoint for a cluster.
// Implemented by store.ClusterRepo; kept minimal here to avoid pulling the full
// repository interface into the cluster package.
type CheckpointReader interface {
	LatestBinlogCheckpoint(ctx context.Context, clusterName string) (*store.BinlogCheckpoint, error)
}

// NewManager creates a Manager for the given cluster.
func NewManager(
	cluster *store.Cluster,
	factory *mysqlclient.NodeClientFactory,
	replUser string,
	replPwd []byte,
	log *logger.Logger,
) *Manager {
	return &Manager{
		cluster:  cluster,
		factory:  factory,
		replUser: replUser,
		replPwd:  replPwd,
		log:      log.WithCluster(cluster.Name),
	}
}

// WithManagement sets management credentials used for write-path operations
// (STOP REPLICA, RESET REPLICA ALL, SET GLOBAL, CHANGE REPLICATION SOURCE TO).
// The management user must hold REPLICATION_SLAVE_ADMIN (MySQL 8.0+) or SUPER (5.7).
func (m *Manager) WithManagement(user string, pwd []byte) *Manager {
	m.mgmtUser = user
	m.mgmtPwd = pwd
	return m
}

// WithCheckpointStore wires the binlog-checkpoint reader used by emergency
// failover to detect transactions that committed on the (now-dead) master but
// never reached the promotion candidate. Optional — gap analysis is skipped when unset.
func (m *Manager) WithCheckpointStore(r CheckpointReader) *Manager {
	m.ckpts = r
	return m
}

// InspectResult holds the collected status from all cluster nodes.
type InspectResult struct {
	ClusterName  string            `json:"ClusterName"`
	InstanceName string            `json:"InstanceName"`
	Nodes        []*NodeInspection `json:"Nodes"`
}

// NodeInspection combines store metadata with live replication status.
type NodeInspection struct {
	Node         *store.Node             `json:"node"`
	Status       *replication.NodeStatus `json:"status"`
	ConnectError string                  `json:"connect_error,omitempty"`
}

func (ni *NodeInspection) setErr(err error) {
	if err != nil {
		ni.ConnectError = err.Error()
	}
}

// Inspect connects to all cluster nodes concurrently and collects their status.
func (m *Manager) Inspect(ctx context.Context) (*InspectResult, error) {
	m.log.Info().Msg("inspecting cluster nodes")

	nodes := m.cluster.Nodes
	inspections := make([]*NodeInspection, len(nodes))

	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Add(1)
		go func(idx int, n *store.Node) {
			defer wg.Done()
			inspections[idx] = m.inspectNode(ctx, n)
		}(i, node)
	}
	wg.Wait()

	return &InspectResult{
		ClusterName:  m.cluster.Name,
		InstanceName: m.cluster.InstanceName,
		Nodes:        inspections,
	}, nil
}

func (m *Manager) inspectNode(ctx context.Context, node *store.Node) *NodeInspection {
	nodeLog := m.log.WithNode(node.Hostname)
	ni := &NodeInspection{Node: node}

	client, err := m.factory.Connect(ctx, nodeAddr(node), m.replUser, m.replPwd)
	if err != nil {
		nodeLog.Warn().Str("error", err.Error()).Msg("could not connect to node")
		ni.setErr(err)
		return ni
	}
	defer client.Close()

	ns, err := replication.FetchNodeStatus(ctx, client, node.Hostname, node.Host)
	if err != nil {
		nodeLog.Warn().Str("error", err.Error()).Msg("could not fetch node status")
		ni.setErr(err)
		return ni
	}

	ni.Status = ns
	if ns.Reachable {
		nodeLog.Debug().
			Bool("is_master", ns.IsMaster).
			Str("version", ns.ServerVersion).
			Msg("node inspected")
	}
	return ni
}

// nodeRoleMap builds convenience maps from hostname to inventory flags.
func (m *Manager) nodeRoleMap() (isBackup, isData map[string]bool) {
	isBackup = make(map[string]bool)
	isData = make(map[string]bool)
	for _, n := range m.cluster.Nodes {
		isBackup[n.Hostname] = n.IsBackupNode
		isData[n.Hostname] = n.IsDataNode
	}
	return
}

// nodeByHostname returns the Node with the given hostname.
func (m *Manager) nodeByHostname(name string) (*store.Node, error) {
	for _, n := range m.cluster.Nodes {
		if n.Hostname == name {
			return n, nil
		}
	}
	return nil, fmt.Errorf("node %q not found in cluster %q", name, m.cluster.Name)
}

// connectNode opens a fresh connection to a node using replication credentials.
func (m *Manager) connectNode(ctx context.Context, node *store.Node) (*mysqlclient.NodeClient, error) {
	return m.factory.Connect(ctx, nodeAddr(node), m.replUser, m.replPwd)
}

// connectNodeMgmt opens a connection using management credentials.
// Falls back to replication credentials when WithManagement has not been called,
// in which case the caller must ensure the replication user holds
// REPLICATION_SLAVE_ADMIN (MySQL 8.0+) or SUPER (5.7).
func (m *Manager) connectNodeMgmt(ctx context.Context, node *store.Node) (*mysqlclient.NodeClient, error) {
	if m.mgmtUser != "" {
		return m.factory.Connect(ctx, nodeAddr(node), m.mgmtUser, m.mgmtPwd)
	}
	return m.factory.Connect(ctx, nodeAddr(node), m.replUser, m.replPwd)
}

// mgmtWarning returns a non-empty detail string when management credentials
// are absent, prompting operators to check the replication user's privileges.
func (m *Manager) mgmtWarning() string {
	if m.mgmtUser == "" {
		return "management_user not set — falling back to replication_user; ensure REPLICATION_SLAVE_ADMIN privilege"
	}
	return ""
}

// nodeAddr converts a store.Node to a mysql.NodeAddr.
func nodeAddr(n *store.Node) mysqlclient.NodeAddr {
	return mysqlclient.NodeAddr{
		Hostname: n.Hostname,
		Host:     n.Host,
		Port:     n.Port,
	}
}
