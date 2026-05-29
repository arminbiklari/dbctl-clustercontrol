package cluster

import (
	"context"
	"fmt"

	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
	"github.com/wallex/dbctl/internal/mysql/replication"
	"github.com/wallex/dbctl/internal/logger"
)

// Manager orchestrates multi-node operations against a single MySQL cluster.
type Manager struct {
	cluster     *inventory.Cluster
	credProv    credentials.Provider
	factory     *mysqlclient.NodeClientFactory
	log         *logger.Logger
}

// NewManager creates a Manager for the given cluster.
func NewManager(
	cluster *inventory.Cluster,
	credProv credentials.Provider,
	factory *mysqlclient.NodeClientFactory,
	log *logger.Logger,
) *Manager {
	return &Manager{
		cluster:  cluster,
		credProv: credProv,
		factory:  factory,
		log:      log.WithCluster(cluster.Name),
	}
}

// InspectResult holds the collected status from all cluster nodes.
type InspectResult struct {
	ClusterName  string
	InstanceName string
	Nodes        []*NodeInspection
}

// NodeInspection combines inventory metadata with live replication status.
type NodeInspection struct {
	Node       *inventory.Node
	Status     *replication.NodeStatus
	ConnectErr error
}

// Inspect connects to all cluster nodes and collects their replication status.
// Unreachable nodes are included with ConnectErr set.
func (m *Manager) Inspect(ctx context.Context) (*InspectResult, error) {
	m.log.Info().Msg("inspecting cluster nodes")

	result := &InspectResult{
		ClusterName:  m.cluster.Name,
		InstanceName: m.cluster.InstanceName,
		Nodes:        make([]*NodeInspection, 0, len(m.cluster.Nodes)),
	}

	for _, node := range m.cluster.Nodes {
		ni := m.inspectNode(ctx, node)
		result.Nodes = append(result.Nodes, ni)
	}

	return result, nil
}

func (m *Manager) inspectNode(ctx context.Context, node *inventory.Node) *NodeInspection {
	nodeLog := m.log.WithNode(node.Hostname)

	ni := &NodeInspection{Node: node}

	client, err := m.factory.Connect(
		ctx,
		node,
		m.cluster.ReplicationUser,
		m.cluster.ReplicationPasswordVault,
	)
	if err != nil {
		nodeLog.Warn().Err(err).Msg("could not connect to node")
		ni.ConnectErr = err
		return ni
	}
	defer client.Close()

	ns, err := replication.FetchNodeStatus(ctx, client, node.Hostname, node.Host)
	if err != nil {
		nodeLog.Warn().Err(err).Msg("could not fetch node status")
		ni.ConnectErr = err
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

// nodeRoleMap builds convenience maps from node hostname to its inventory flags.
func (m *Manager) nodeRoleMap() (isBackup, isData map[string]bool) {
	isBackup = make(map[string]bool)
	isData = make(map[string]bool)
	for _, n := range m.cluster.Nodes {
		isBackup[n.Hostname] = n.IsBackupNode
		isData[n.Hostname] = n.IsDataNode
	}
	return
}

// nodeByHostname returns the inventory.Node with the given hostname.
func (m *Manager) nodeByHostname(name string) (*inventory.Node, error) {
	for _, n := range m.cluster.Nodes {
		if n.Hostname == name {
			return n, nil
		}
	}
	return nil, fmt.Errorf("node %q not found in cluster %q", name, m.cluster.Name)
}
