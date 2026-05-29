package inventory

// ClusterMap is the top-level structure returned by the loader.
// Key is the cluster group name (e.g., "wallex_db", "blockchain_db").
type ClusterMap map[string]*Cluster

// Cluster represents a single MySQL replication cluster as discovered from the Ansible inventory.
type Cluster struct {
	// Name is the Ansible group name (e.g., "wallex_db").
	Name string

	// InstanceName is the logical database name (mysql_instance_name var).
	InstanceName string

	// Nodes is the ordered list of cluster members.
	Nodes []*Node

	// ReplicationUser is the MySQL username for replication (default: "replicator").
	ReplicationUser string

	// ReplicationPasswordVault holds the vault-encrypted replication password.
	// It is decrypted on demand by the CredentialProvider.
	ReplicationPasswordVault VaultSecret

	// MySQLPort overrides the default MySQL port for this cluster (0 = use global default).
	MySQLPort int

	// Databases is the list of database names declared in this cluster.
	Databases []string
}

// Node represents a single MySQL host within a cluster.
type Node struct {
	// Hostname is the Ansible inventory hostname (e.g., "vm-at1-mariadb9111").
	Hostname string

	// Host is the resolved IP address (ansible_host).
	Host string

	// Port is the MySQL TCP port (from cluster or global config).
	Port int

	// SSHPort is the SSH port for this host (ansible_port from all.yaml, usually 65422).
	SSHPort int

	// ClusterName is the value of mysql_cluster_name host var.
	ClusterName string

	// ProxySQLReaderWeight is the _proxysql_reader_weight host var.
	// Lower = preferred writer; first sorted node with weight 10 is the designated writer.
	ProxySQLReaderWeight int

	// IsBackupNode reflects _is_backup_node: exclude from master candidacy by default.
	IsBackupNode bool

	// IsDataNode reflects _is_data_node: excluded from ProxySQL readers.
	IsDataNode bool
}

// VaultSecret represents an Ansible Vault-encrypted value captured from a YAML !vault tag.
// The raw ciphertext is stored and decrypted lazily by the CredentialProvider.
type VaultSecret struct {
	// Raw is the full vault block including the header line, exactly as it appears in YAML.
	// Example: "$ANSIBLE_VAULT;1.1;AES256;DBA\n3764..."
	Raw string

	// IsEmpty returns true if no vault data was found (field was absent or nil in YAML).
	empty bool
}

// IsEmpty returns true when the secret was not present in the inventory.
func (v VaultSecret) IsEmpty() bool { return v.empty }

var EmptyVaultSecret = VaultSecret{empty: true}

// NodeRole describes the inferred role of a node in the replication topology.
type NodeRole string

const (
	RoleMaster  NodeRole = "master"
	RoleReplica NodeRole = "replica"
	RoleUnknown NodeRole = "unknown"
)
