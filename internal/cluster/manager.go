package cluster

import (
	"context"
	"fmt"
	"sync"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
)

// Manager orchestrates multi-node operations against a single MySQL cluster.
// Passwords are provided at construction time as []byte and held only for the
// lifetime of the Manager. They are NOT zeroed here — the caller manages zeroing.
type Manager struct {
	cluster  *inventory.Cluster
	factory  *mysqlclient.NodeClientFactory
	replUser string
	replPwd  []byte // replication user password — caller must zero after Manager use
	log      *logger.Logger
}

// NewManager creates a Manager for the given cluster.
// replUser and replPwd are the replication user credentials used for status checks
// and CHANGE REPLICATION SOURCE TO operations.
func NewManager(
	cluster *inventory.Cluster,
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

// InspectResult holds the collected status from all cluster nodes.
type InspectResult struct {
	ClusterName  string           `json:"ClusterName"`
	InstanceName string           `json:"InstanceName"`
	Nodes        []*NodeInspection `json:"Nodes"`
}

// NodeInspection combines inventory metadata with live replication status.
type NodeInspection struct {
	Node         *inventory.Node          `json:"node"`
	Status       *replication.NodeStatus  `json:"status"`
	// ConnectError holds the error message when a node cannot be reached or queried.
	// Empty string means inspection was successful.
	ConnectError string `json:"connect_error,omitempty"`
}

func (ni *NodeInspection) setErr(err error) {
	if err != nil {
		ni.ConnectError = err.Error()
	}
}

// Inspect connects to all cluster nodes concurrently and collects their status.
// All nodes are queried in parallel — the total time is bounded by the slowest
// single node, not the sum of all. Unreachable nodes have ConnectError set.
func (m *Manager) Inspect(ctx context.Context) (*InspectResult, error) {
	m.log.Info().Msg("inspecting cluster nodes")

	nodes := m.cluster.Nodes
	inspections := make([]*NodeInspection, len(nodes))

	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Add(1)
		go func(idx int, n *inventory.Node) {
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

func (m *Manager) inspectNode(ctx context.Context, node *inventory.Node) *NodeInspection {
	nodeLog := m.log.WithNode(node.Hostname)
	ni := &NodeInspection{Node: node}

	client, err := m.factory.Connect(ctx, node, m.replUser, m.replPwd)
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
func (m *Manager) nodeByHostname(name string) (*inventory.Node, error) {
	for _, n := range m.cluster.Nodes {
		if n.Hostname == name {
			return n, nil
		}
	}
	return nil, fmt.Errorf("node %q not found in cluster %q", name, m.cluster.Name)
}

// connectNode opens a fresh connection to a node using replication credentials.
func (m *Manager) connectNode(ctx context.Context, node *inventory.Node) (*mysqlclient.NodeClient, error) {
	return m.factory.Connect(ctx, node, m.replUser, m.replPwd)
}
