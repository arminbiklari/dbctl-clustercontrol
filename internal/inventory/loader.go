package inventory

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Loader reads an Ansible inventory directory and produces a ClusterMap.
// It extracts ONLY structural/topology information — no credentials.
//
// Variable precedence (mirrors Ansible):
//  1. all.yaml          — global vars (ansible_port, etc.)
//  2. mariadb/mariadb.yaml — service-level vars
//  3. mariadb/clusters/*.yaml — per-cluster host lists and vars
type Loader struct {
	inventoryPath          string
	defaultReplicationUser string
	defaultMySQLPort       int
}

// NewLoader creates a Loader for the given complete inventory environment path.
// inventoryPath must point directly to the environment directory (e.g., .../inventory/stage).
func NewLoader(inventoryPath, defaultReplicationUser string, defaultMySQLPort int) *Loader {
	if defaultReplicationUser == "" {
		defaultReplicationUser = "infra-replication-user"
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

// Load reads the inventory and returns a ClusterMap keyed by cluster group name.
func (l *Loader) Load() (ClusterMap, error) {
	if _, err := os.Stat(l.inventoryPath); err != nil {
		return nil, fmt.Errorf("inventory path %q not accessible: %w", l.inventoryPath, err)
	}

	globalVars, err := l.loadGlobalVars()
	if err != nil {
		return nil, fmt.Errorf("loading all.yaml: %w", err)
	}

	serviceVars, err := l.loadServiceVars()
	if err != nil {
		return nil, fmt.Errorf("loading mariadb.yaml: %w", err)
	}

	clusterFiles, err := l.findClusterFiles()
	if err != nil {
		return nil, fmt.Errorf("finding cluster files: %w", err)
	}

	clusters := make(ClusterMap)
	for _, cf := range clusterFiles {
		c, err := l.loadCluster(cf, globalVars, serviceVars)
		if err != nil {
			return nil, fmt.Errorf("loading %s: %w", filepath.Base(cf), err)
		}
		if c != nil {
			clusters[c.Name] = c
		}
	}
	return clusters, nil
}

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

func (l *Loader) loadCluster(path string, globalVars, serviceVars rawVarMap) (*Cluster, error) {
	groups, err := parseFile(path)
	if err != nil {
		return nil, err
	}

	clusterGroup, clusterName := l.findClusterGroup(groups)
	if clusterGroup == nil {
		return nil, nil
	}

	merged := mergeVars(globalVars, serviceVars, clusterGroup.Vars)

	sshPort := getInt(globalVars, "ansible_port")
	if sshPort == 0 {
		sshPort = 22
	}

	cluster := &Cluster{
		Name:            clusterName,
		InstanceName:    getString(merged, "mysql_instance_name"),
		ReplicationUser: l.defaultReplicationUser,
		MySQLPort:       l.defaultMySQLPort,
		Databases:       getDatabases(merged),
	}

	if u := getString(merged, "mysql_replication_user_username"); u != "" {
		cluster.ReplicationUser = u
	}

	if p := getInt(merged, "mysql_port"); p > 0 {
		cluster.MySQLPort = p
	}

	nodes, err := l.buildNodes(clusterGroup.Hosts, clusterName, merged, sshPort, cluster.MySQLPort)
	if err != nil {
		return nil, err
	}
	cluster.Nodes = nodes

	return cluster, nil
}

func (l *Loader) findClusterGroup(groups map[string]*rawGroup) (*rawGroup, string) {
	for name, g := range groups {
		if name == "mariadb" {
			continue
		}
		if g != nil && len(g.Hosts) > 0 {
			return g, name
		}
	}
	for name, g := range groups {
		if name != "mariadb" && g != nil {
			return g, name
		}
	}
	return nil, ""
}

func (l *Loader) buildNodes(
	hosts map[string]*rawHostVars,
	clusterName string,
	clusterVars rawVarMap,
	sshPort, mysqlPort int,
) ([]*Node, error) {
	var nodes []*Node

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

		host := getString(hv, "ansible_host")
		if host == "" {
			return nil, fmt.Errorf("node %q in cluster %q has no ansible_host", hostname, clusterName)
		}

		port := mysqlPort
		if p := getInt(hv, "mysql_port"); p > 0 {
			port = p
		}

		nodeSSHPort := sshPort
		if p := getInt(hv, "ansible_port"); p > 0 {
			nodeSSHPort = p
		}

		readerWeight := getInt(hv, "_proxysql_reader_weight")
		if readerWeight == 0 {
			readerWeight = 50
		}

		nodeCN := getString(hv, "mysql_cluster_name")
		if nodeCN == "" {
			nodeCN = clusterName
		}

		nodes = append(nodes, &Node{
			Hostname:             hostname,
			Host:                 host,
			Port:                 port,
			SSHPort:              nodeSSHPort,
			ClusterName:          nodeCN,
			ProxySQLReaderWeight: readerWeight,
			IsBackupNode:         getBool(hv, "_is_backup_node"),
			IsDataNode:           getBool(hv, "_is_data_node"),
		})
	}
	return nodes, nil
}

func mergeVars(maps ...rawVarMap) rawVarMap {
	result := make(rawVarMap)
	for _, m := range maps {
		for k, v := range m {
			result[k] = v
		}
	}
	return result
}
