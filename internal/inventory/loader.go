package inventory

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Loader reads an Ansible inventory directory and produces a ClusterMap.
//
// It walks the following paths in order (mirroring Ansible's variable precedence):
//  1. all.yaml          — global variables (ansible_port, etc.)
//  2. mariadb/mariadb.yaml — service-level variables (exporter, backup, etc.)
//  3. mariadb/clusters/*.yaml — per-cluster host lists and cluster-scoped variables
//
// Variables set in a deeper file override those from a shallower file.
type Loader struct {
	// inventoryPath is the root directory (e.g., /path/to/inventory/prod).
	inventoryPath string

	// defaultReplicationUser is used when the inventory does not declare one.
	defaultReplicationUser string

	// defaultMySQLPort is the fallback TCP port.
	defaultMySQLPort int
}

// NewLoader creates a Loader for the given inventory root directory.
func NewLoader(inventoryPath, defaultReplicationUser string, defaultMySQLPort int) *Loader {
	if defaultReplicationUser == "" {
		defaultReplicationUser = "replicator"
	}
	if defaultMySQLPort == 0 {
		defaultMySQLPort = 3306
	}
	return &Loader{
		inventoryPath:          inventoryPath,
		defaultReplicationUser: defaultReplicationUser,
		defaultMySQLPort:       defaultMySQLPort,
	}
}

// Load reads the inventory directory and returns a map of cluster name → Cluster.
func (l *Loader) Load() (ClusterMap, error) {
	if _, err := os.Stat(l.inventoryPath); err != nil {
		return nil, fmt.Errorf("inventory path %q not found: %w", l.inventoryPath, err)
	}

	// 1. Load global vars from all.yaml
	globalVars, err := l.loadGlobalVars()
	if err != nil {
		return nil, fmt.Errorf("loading all.yaml: %w", err)
	}

	// 2. Load service-level vars from mariadb/mariadb.yaml
	serviceVars, err := l.loadServiceVars()
	if err != nil {
		return nil, fmt.Errorf("loading mariadb.yaml: %w", err)
	}

	// 3. Load per-cluster files from mariadb/clusters/*.yaml
	clusterFiles, err := l.findClusterFiles()
	if err != nil {
		return nil, fmt.Errorf("finding cluster files: %w", err)
	}

	clusters := make(ClusterMap)

	for _, cf := range clusterFiles {
		c, err := l.loadCluster(cf, globalVars, serviceVars)
		if err != nil {
			return nil, fmt.Errorf("loading cluster from %s: %w", cf, err)
		}
		if c != nil {
			clusters[c.Name] = c
		}
	}

	return clusters, nil
}

// loadGlobalVars reads all.yaml and returns the vars block of the "all" group.
func (l *Loader) loadGlobalVars() (rawVarMap, error) {
	path := filepath.Join(l.inventoryPath, "all.yaml")
	groups, err := parseFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return rawVarMap{}, nil
		}
		return nil, err
	}
	if g, ok := groups["all"]; ok {
		return g.Vars, nil
	}
	return rawVarMap{}, nil
}

// loadServiceVars reads mariadb/mariadb.yaml and returns the vars block of the "mariadb" group.
func (l *Loader) loadServiceVars() (rawVarMap, error) {
	path := filepath.Join(l.inventoryPath, "mariadb", "mariadb.yaml")
	groups, err := parseFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return rawVarMap{}, nil
		}
		return nil, err
	}
	if g, ok := groups["mariadb"]; ok {
		return g.Vars, nil
	}
	return rawVarMap{}, nil
}

// findClusterFiles returns sorted paths to all YAML files under mariadb/clusters/.
func (l *Loader) findClusterFiles() ([]string, error) {
	dir := filepath.Join(l.inventoryPath, "mariadb", "clusters")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// loadCluster parses a single cluster YAML file and builds a Cluster struct.
// Variable precedence: global < service < cluster < host.
func (l *Loader) loadCluster(path string, globalVars, serviceVars rawVarMap) (*Cluster, error) {
	groups, err := parseFile(path)
	if err != nil {
		return nil, err
	}

	// Find the cluster group — typically the file contains a top-level "mariadb" group
	// (which declares the child) plus the cluster group itself.
	clusterGroup, clusterName := l.findClusterGroup(groups)
	if clusterGroup == nil {
		return nil, nil
	}

	// Merge vars: global → service → cluster (later entries win)
	merged := mergeVars(globalVars, serviceVars, clusterGroup.Vars)

	// Determine SSH port (ansible_port from global vars, default 22)
	sshPort := getInt(globalVars, "ansible_port")
	if sshPort == 0 {
		sshPort = 22
	}

	// Build cluster struct
	cluster := &Cluster{
		Name:            clusterName,
		InstanceName:    getString(merged, "mysql_instance_name"),
		ReplicationUser: l.defaultReplicationUser,
		MySQLPort:       l.defaultMySQLPort,
		Databases:       getDatabases(merged),
	}

	// Replication user override
	if u := getString(merged, "mysql_replication_user"); u != "" {
		cluster.ReplicationUser = u
	}

	// Replication password (vault-encrypted)
	cluster.ReplicationPasswordVault = getVault(merged, "mysql_replication_user_password")

	// MySQL port override
	if p := getInt(merged, "mysql_port"); p > 0 {
		cluster.MySQLPort = p
	}

	// Build nodes
	nodes, err := l.buildNodes(clusterGroup.Hosts, clusterName, merged, sshPort, cluster.MySQLPort)
	if err != nil {
		return nil, err
	}
	cluster.Nodes = nodes

	return cluster, nil
}

// findClusterGroup locates the actual cluster group within the groups map.
// Cluster files contain two groups: "mariadb" (parent) + the cluster group itself.
func (l *Loader) findClusterGroup(groups map[string]*rawGroup) (*rawGroup, string) {
	for name, g := range groups {
		if name == "mariadb" {
			continue
		}
		// Skip empty groups with no hosts
		if g != nil && len(g.Hosts) > 0 {
			return g, name
		}
	}
	// Fallback: return any non-mariadb group
	for name, g := range groups {
		if name != "mariadb" && g != nil {
			return g, name
		}
	}
	return nil, ""
}

// buildNodes constructs Node structs from the raw hosts map.
func (l *Loader) buildNodes(
	hosts map[string]*rawHostVars,
	clusterName string,
	clusterVars rawVarMap,
	sshPort, mysqlPort int,
) ([]*Node, error) {
	var nodes []*Node

	// Sort hostnames for deterministic ordering
	names := make([]string, 0, len(hosts))
	for hn := range hosts {
		names = append(names, hn)
	}
	sort.Strings(names)

	for _, hostname := range names {
		hvPtr := hosts[hostname]
		hv := rawVarMap{}
		if hvPtr != nil {
			hv = rawVarMap(*hvPtr)
		}

		// Host vars override cluster vars for per-node settings
		merged := mergeVars(clusterVars, hv)

		host := getString(hv, "ansible_host")
		if host == "" {
			return nil, fmt.Errorf("node %q in cluster %q has no ansible_host", hostname, clusterName)
		}

		port := mysqlPort
		if p := getInt(merged, "mysql_port"); p > 0 {
			port = p
		}

		nodeSSSHPort := sshPort
		if p := getInt(hv, "ansible_port"); p > 0 {
			nodeSSSHPort = p
		}

		readerWeight := getInt(hv, "_proxysql_reader_weight")
		if readerWeight == 0 {
			readerWeight = 50
		}

		// Determine cluster name from host var, fall back to group name
		nodeCN := getString(hv, "mysql_cluster_name")
		if nodeCN == "" {
			nodeCN = clusterName
		}

		nodes = append(nodes, &Node{
			Hostname:             hostname,
			Host:                 host,
			Port:                 port,
			SSHPort:              nodeSSSHPort,
			ClusterName:          nodeCN,
			ProxySQLReaderWeight: readerWeight,
			IsBackupNode:         getBool(hv, "_is_backup_node"),
			IsDataNode:           getBool(hv, "_is_data_node"),
		})
	}

	return nodes, nil
}

// mergeVars merges multiple rawVarMaps left-to-right; later maps override earlier ones.
// Vault-secret values are preserved as-is.
func mergeVars(maps ...rawVarMap) rawVarMap {
	result := make(rawVarMap)
	for _, m := range maps {
		for k, v := range m {
			result[k] = v
		}
	}
	return result
}
