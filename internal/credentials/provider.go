// Package credentials provides a pluggable secret backend interface.
// Phase 1: credentials are loaded from environment variables (no vault).
// Phase 2: HashiCorp Vault integration will be implemented here.
package credentials

// ZeroBytes overwrites a byte slice with zeros to clear a secret from memory.
func ZeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
