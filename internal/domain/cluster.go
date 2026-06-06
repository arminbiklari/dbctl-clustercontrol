package domain

import (
	"time"

	"github.com/google/uuid"
)

// CredBackend identifies how MySQL credentials are stored for a cluster.
type CredBackend string

const (
	CredBackendStore   CredBackend = "store"           // AES-256-GCM encrypted in PostgreSQL
	CredBackendVaultDB CredBackend = "vault_db_engine" // Vault Database Secret Engine roles
)

// Cluster is the central configuration entity — topology and credential metadata.
// Passwords are never stored here; see CredBackend.
type Cluster struct {
	ID              uuid.UUID
	Name            string
	InstanceName    string
	MySQLPort       int
	ReplicationUser string
	ManagementUser  string
	CredBackend     CredBackend
	VaultDBReplRole string
	VaultDBMgmtRole string
	Nodes           []*Node
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Node is a single MySQL host within a cluster.
type Node struct {
	ID                   uuid.UUID
	ClusterID            uuid.UUID
	Hostname             string
	Host                 string
	Port                 int
	SSHPort              int
	ProxySQLReaderWeight int
	IsBackupNode         bool
	IsDataNode           bool
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// ClusterSummary is the lightweight form used in list responses.
type ClusterSummary struct {
	ID              uuid.UUID
	Name            string
	InstanceName    string
	NodeCount       int
	ReplicationUser string
	CredBackend     CredBackend
	CreatedAt       time.Time
}

// AppSettings holds application-level configuration (single row).
type AppSettings struct {
	PMMEnabled         bool
	PMMAddress         string
	PMMUsername        string
	PMMPasswordEnc     []byte
	PMMTLSSkipVerify   bool
	PMMAnalyzerEnabled bool
	PMMLookbackDays    int
	AnalyzerDisabled   []string
}

// IsAnalyzerDisabled reports whether the named advisor analyzer has been switched off.
func (s *AppSettings) IsAnalyzerDisabled(key string) bool {
	for _, k := range s.AnalyzerDisabled {
		if k == key {
			return true
		}
	}
	return false
}

// LookbackDays returns the configured analyzer window clamped to a sane range,
// defaulting to 7 days when unset.
func (s *AppSettings) LookbackDays() int {
	switch {
	case s.PMMLookbackDays <= 0:
		return 7
	case s.PMMLookbackDays > 90:
		return 90
	default:
		return s.PMMLookbackDays
	}
}
