package inventory

import (
	"path/filepath"
	"runtime"
	"testing"
)

func testdataPath() string {
	_, filename, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(filename), "testdata")
}

func TestLoader_Load(t *testing.T) {
	loader := NewLoader(testdataPath(), "replicator", 3306)
	clusters, err := loader.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if len(clusters) == 0 {
		t.Fatal("expected at least one cluster, got zero")
	}

	c, ok := clusters["test_cluster"]
	if !ok {
		t.Fatalf("expected cluster 'test_cluster', got keys: %v", clusterNames(clusters))
	}

	// Cluster fields
	if c.Name != "test_cluster" {
		t.Errorf("Name = %q, want 'test_cluster'", c.Name)
	}
	if c.InstanceName != "test-instance" {
		t.Errorf("InstanceName = %q, want 'test-instance'", c.InstanceName)
	}
	if c.ReplicationUser != "replicator" {
		t.Errorf("ReplicationUser = %q, want 'replicator'", c.ReplicationUser)
	}

	// Databases
	if len(c.Databases) != 2 {
		t.Errorf("len(Databases) = %d, want 2", len(c.Databases))
	}

	// Nodes
	if len(c.Nodes) != 4 {
		t.Errorf("len(Nodes) = %d, want 4", len(c.Nodes))
	}

	// Check node properties
	nodeMap := make(map[string]*Node)
	for _, n := range c.Nodes {
		nodeMap[n.Hostname] = n
	}

	n1, ok := nodeMap["vm-test-db001"]
	if !ok {
		t.Fatal("node vm-test-db001 not found")
	}
	if n1.Host != "10.0.0.1" {
		t.Errorf("vm-test-db001.Host = %q, want '10.0.0.1'", n1.Host)
	}
	if n1.ProxySQLReaderWeight != 10 {
		t.Errorf("vm-test-db001.ProxySQLReaderWeight = %d, want 10", n1.ProxySQLReaderWeight)
	}
	if n1.IsBackupNode {
		t.Error("vm-test-db001 should not be a backup node")
	}
	if n1.SSHPort != 65422 {
		t.Errorf("vm-test-db001.SSHPort = %d, want 65422 (from all.yaml)", n1.SSHPort)
	}

	n3, ok := nodeMap["vm-test-db003"]
	if !ok {
		t.Fatal("node vm-test-db003 not found")
	}
	if !n3.IsBackupNode {
		t.Error("vm-test-db003 should be a backup node")
	}

	n4, ok := nodeMap["vm-test-db004"]
	if !ok {
		t.Fatal("node vm-test-db004 not found")
	}
	if !n4.IsDataNode {
		t.Error("vm-test-db004 should be a data node")
	}
}

func TestLoader_NoInventoryPath(t *testing.T) {
	loader := NewLoader("/nonexistent/path", "replicator", 3306)
	_, err := loader.Load()
	if err == nil {
		t.Fatal("expected error for nonexistent inventory path")
	}
}

func TestRewriteVaultTags(t *testing.T) {
	input := `password: !vault |
    $ANSIBLE_VAULT;1.1;AES256;DBA
    deadbeef`
	output := rewriteVaultTags([]byte(input))
	outStr := string(output)

	if contains(outStr, "!vault") {
		t.Errorf("output still contains !vault tag: %s", outStr)
	}
	if !contains(outStr, "$ANSIBLE_VAULT") {
		t.Errorf("output lost vault header: %s", outStr)
	}
}

func TestExtractVaultSecret(t *testing.T) {
	tests := []struct {
		name    string
		input   interface{}
		wantVault bool
	}{
		{
			name:      "valid vault string",
			input:     "$ANSIBLE_VAULT;1.1;AES256;DBA\ndeadbeef",
			wantVault: true,
		},
		{
			name:      "plain string",
			input:     "plaintext",
			wantVault: false,
		},
		{
			name:      "nil value",
			input:     nil,
			wantVault: false,
		},
		{
			name:      "non-string type",
			input:     42,
			wantVault: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, isVault := extractVaultSecret(tt.input)
			if isVault != tt.wantVault {
				t.Errorf("extractVaultSecret(%v) isVault=%v, want %v", tt.input, isVault, tt.wantVault)
			}
		})
	}
}

// helpers
func clusterNames(m ClusterMap) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	return names
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
