package inventory

import (
	"fmt"
	"os"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// rawInventoryFile is the intermediate struct used to unmarshal a single inventory YAML file.
// Fields use interface{} to handle both plain values and !vault tagged nodes.
type rawInventoryFile struct {
	groups map[string]*rawGroup
}

type rawGroup struct {
	Hosts    map[string]*rawHostVars `yaml:"hosts"`
	Vars     rawVarMap               `yaml:"vars"`
	Children map[string]interface{}  `yaml:"children"`
}

// rawVarMap is a map that can hold both plain values and VaultSecret values.
type rawVarMap map[string]interface{}

// rawHostVars holds per-host variable overrides.
type rawHostVars map[string]interface{}

// parseFile reads and partially unmarshals one Ansible inventory YAML file.
// It uses goccy/go-yaml with a custom !vault tag handler to capture encrypted blobs
// without attempting to decrypt them.
func parseFile(path string) (map[string]*rawGroup, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	// Pre-process: replace !vault | tag with a plain string marker so standard YAML
	// parsers can consume it. We encode the vault block as a specially prefixed string.
	processed := rewriteVaultTags(data)

	var raw map[string]interface{}
	if err := yaml.Unmarshal(processed, &raw); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	return extractGroups(raw), nil
}

// rewriteVaultTags transforms all !vault | ... blocks in the YAML source into
// plain multi-line strings prefixed with the vault header so they survive
// standard YAML parsing and can be identified later.
//
// Ansible vault blocks look like:
//
//	key: !vault |
//	    $ANSIBLE_VAULT;1.1;AES256;DBA
//	    hexhexhex...
//
// After rewriting they become:
//
//	key: |
//	    $ANSIBLE_VAULT;1.1;AES256;DBA
//	    hexhexhex...
func rewriteVaultTags(data []byte) []byte {
	// Line-by-line: replace `!vault |` wherever it appears on a line
	// (could be `key: !vault |` or `  key: !vault |` etc.)
	// Keeps the block scalar indicator `|` so standard YAML parsers
	// treat the indented lines below as a literal block string.
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.Contains(line, "!vault |") {
			lines[i] = strings.Replace(line, "!vault |", "|", 1)
		} else if strings.Contains(line, "!vault|") {
			lines[i] = strings.Replace(line, "!vault|", "|", 1)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// extractGroups converts the raw interface{} map from YAML parsing into typed rawGroup structs.
func extractGroups(raw map[string]interface{}) map[string]*rawGroup {
	result := make(map[string]*rawGroup)

	for groupName, groupData := range raw {
		if groupData == nil {
			result[groupName] = &rawGroup{}
			continue
		}
		gmap, ok := groupData.(map[string]interface{})
		if !ok {
			continue
		}
		g := &rawGroup{
			Hosts:    make(map[string]*rawHostVars),
			Vars:     make(rawVarMap),
			Children: make(map[string]interface{}),
		}

		if hosts, ok := gmap["hosts"].(map[string]interface{}); ok {
			for hostname, hostData := range hosts {
				hv := make(rawHostVars)
				if hostData != nil {
					if hmap, ok := hostData.(map[string]interface{}); ok {
						for k, v := range hmap {
							hv[k] = v
						}
					}
				}
				g.Hosts[hostname] = &hv
			}
		}

		if vars, ok := gmap["vars"].(map[string]interface{}); ok {
			for k, v := range vars {
				g.Vars[k] = v
			}
		}

		if children, ok := gmap["children"].(map[string]interface{}); ok {
			for k, v := range children {
				g.Children[k] = v
			}
		}

		result[groupName] = g
	}

	return result
}

// extractVaultSecret detects whether a raw value is an Ansible Vault block
// (starts with $ANSIBLE_VAULT;) and wraps it in a VaultSecret.
func extractVaultSecret(v interface{}) (VaultSecret, bool) {
	s, ok := v.(string)
	if !ok {
		return EmptyVaultSecret, false
	}
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "$ANSIBLE_VAULT;") {
		return VaultSecret{Raw: trimmed}, true
	}
	return EmptyVaultSecret, false
}

// getString safely extracts a string value from a raw var map.
func getString(m rawVarMap, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// getBool safely extracts a bool value from a raw var map.
func getBool(m rawVarMap, key string) bool {
	if m == nil {
		return false
	}
	v, ok := m[key]
	if !ok {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

// getInt safely extracts an int value from a raw var map.
// Handles all numeric types returned by YAML parsers (int, int64, uint64, float64, etc.)
// and falls back to fmt.Sscanf for string-encoded numbers.
func getInt(m rawVarMap, key string) int {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case int:
		return n
	case int8:
		return int(n)
	case int16:
		return int(n)
	case int32:
		return int(n)
	case int64:
		return int(n)
	case uint:
		return int(n)
	case uint8:
		return int(n)
	case uint16:
		return int(n)
	case uint32:
		return int(n)
	case uint64:
		return int(n)
	case float32:
		return int(n)
	case float64:
		return int(n)
	case string:
		var i int
		fmt.Sscanf(n, "%d", &i)
		return i
	}
	return 0
}

// getVault extracts a VaultSecret from a raw var map by key.
func getVault(m rawVarMap, key string) VaultSecret {
	if m == nil {
		return EmptyVaultSecret
	}
	v, ok := m[key]
	if !ok {
		return EmptyVaultSecret
	}
	vs, isVault := extractVaultSecret(v)
	if !isVault {
		return EmptyVaultSecret
	}
	return vs
}

// getHostVaultSecret extracts a VaultSecret from a rawHostVars map by key.
func getHostVaultSecret(m rawHostVars, key string) VaultSecret {
	if m == nil {
		return EmptyVaultSecret
	}
	return getVault(rawVarMap(m), key)
}

// getDatabases extracts the mysql_databases list from a var map.
func getDatabases(m rawVarMap) []string {
	v, ok := m["mysql_databases"]
	if !ok {
		return nil
	}
	list, ok := v.([]interface{})
	if !ok {
		return nil
	}
	var dbs []string
	for _, item := range list {
		if mp, ok := item.(map[string]interface{}); ok {
			if name, ok := mp["name"].(string); ok {
				dbs = append(dbs, name)
			}
		}
	}
	return dbs
}

// suppress unused import warning for ast during development
var _ = ast.DocumentNode{}
