package replication

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// SemiSyncStatus holds the semi-synchronous replication state for one node.
type SemiSyncStatus struct {
	MasterEnabled bool `json:"master_enabled"`
	SlaveEnabled  bool `json:"slave_enabled"`
	MasterClients int  `json:"master_clients"` // replicas currently connected in semi-sync mode
	WaitNoSlave   bool `json:"wait_no_slave"`  // true = block writes when no semi-sync replica connected
	PluginLoaded  bool `json:"plugin_loaded"`
}

// GetSemiSyncStatus reads semi-sync variables and plugin state from the node.
// Handles both old MySQL slave naming and new MariaDB/MySQL 8.0.26+ replica naming.
func GetSemiSyncStatus(ctx context.Context, client *mysqlclient.NodeClient) (*SemiSyncStatus, error) {
	rows, err := client.QueryContext(ctx, `
		SHOW GLOBAL VARIABLES WHERE Variable_name IN (
			'rpl_semi_sync_master_enabled',
			'rpl_semi_sync_slave_enabled',
			'rpl_semi_sync_replica_enabled',
			'rpl_semi_sync_master_wait_no_slave',
			'rpl_semi_sync_master_clients'
		)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	vars := make(map[string]string, 5)
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		vars[name] = value
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	s := &SemiSyncStatus{
		MasterEnabled: vars["rpl_semi_sync_master_enabled"] == "ON",
		SlaveEnabled:  vars["rpl_semi_sync_slave_enabled"] == "ON" || vars["rpl_semi_sync_replica_enabled"] == "ON",
		WaitNoSlave:   vars["rpl_semi_sync_master_wait_no_slave"] == "ON",
	}
	if n, err := strconv.Atoi(vars["rpl_semi_sync_master_clients"]); err == nil {
		s.MasterClients = n
	}

	// Check whether any semi-sync plugin is active.
	var pluginCount int
	row := client.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.PLUGINS
		 WHERE PLUGIN_NAME IN ('rpl_semi_sync_master','rpl_semi_sync_slave','rpl_semi_sync_replica')
		   AND PLUGIN_STATUS = 'ACTIVE'`)
	if err := row.Scan(&pluginCount); err == nil {
		s.PluginLoaded = pluginCount > 0
	}

	return s, nil
}

// isSemiSyncPluginActive checks information_schema.PLUGINS for the named plugin.
func isSemiSyncPluginActive(ctx context.Context, client *mysqlclient.NodeClient, pluginName string) bool {
	var status string
	row := client.QueryRowContext(ctx,
		`SELECT PLUGIN_STATUS FROM information_schema.PLUGINS WHERE PLUGIN_NAME = ?`, pluginName)
	if err := row.Scan(&status); err != nil {
		return false
	}
	return status == "ACTIVE"
}

// semiSyncReplicaNames holds the naming convention for the replica semi-sync plugin.
// MariaDB and MySQL ≥8.0.26 use 'rpl_semi_sync_replica' / 'semisync_replica.so'.
// MySQL ≤8.0.25 uses 'rpl_semi_sync_slave' / 'semisync_slave.so'.
type semiSyncReplicaNames struct {
	pluginName string
	soName     string
	enabledVar string
}

// detectSemiSyncReplicaNames probes the node to determine which semi-sync replica
// plugin naming convention is in use. Returns the correct plugin/SO/variable names.
func detectSemiSyncReplicaNames(ctx context.Context, client *mysqlclient.NodeClient) semiSyncReplicaNames {
	replicaNaming := semiSyncReplicaNames{"rpl_semi_sync_replica", "semisync_replica.so", "rpl_semi_sync_replica_enabled"}
	slaveNaming := semiSyncReplicaNames{"rpl_semi_sync_slave", "semisync_slave.so", "rpl_semi_sync_slave_enabled"}

	// If already active, use that naming without attempting install.
	if isSemiSyncPluginActive(ctx, client, "rpl_semi_sync_replica") {
		return replicaNaming
	}
	if isSemiSyncPluginActive(ctx, client, "rpl_semi_sync_slave") {
		return slaveNaming
	}

	// Neither active — use server version to decide naming (read-only probe, no install).
	// MariaDB and MySQL ≥ 8.0.26 both use semisync_replica.so / rpl_semi_sync_replica.
	if useReplicaNaming(ctx, client) {
		return replicaNaming
	}
	return slaveNaming
}

// useReplicaNaming returns true when the server is MariaDB (any version) or MySQL ≥ 8.0.26.
// Both use the rpl_semi_sync_replica / semisync_replica.so naming convention.
func useReplicaNaming(ctx context.Context, client *mysqlclient.NodeClient) bool {
	var v string
	if err := client.QueryRowContext(ctx, `SELECT @@VERSION`).Scan(&v); err != nil {
		return false
	}
	lower := strings.ToLower(v)
	if strings.Contains(lower, "mariadb") {
		return true
	}
	// MySQL: replica naming introduced in 8.0.26.
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return false
	}
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	if major > 8 || (major == 8 && minor >= 1) {
		return true
	}
	if major == 8 && minor == 0 && len(parts) >= 3 {
		patch, _ := strconv.Atoi(strings.SplitN(parts[2], "-", 2)[0])
		return patch >= 26
	}
	return false
}

// EnableSemiSyncMaster installs the master semi-sync plugin (idempotent) and enables it.
// waitNoSlave=false means "fall back to async when no semi-sync replica is connected",
// which is the safe production default — writes are never blocked by a missing replica.
func EnableSemiSyncMaster(ctx context.Context, client *mysqlclient.NodeClient, waitNoSlave bool) error {
	// INSTALL PLUGIN is idempotent when already active; ignore "already exists" error.
	client.ExecContext(ctx, `INSTALL PLUGIN rpl_semi_sync_master SONAME 'semisync_master.so'`) //nolint:errcheck

	if !isSemiSyncPluginActive(ctx, client, "rpl_semi_sync_master") {
		return fmt.Errorf("semi-sync master plugin could not be loaded — ensure semisync_master.so is installed on this node")
	}

	if _, err := client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_enabled = ON`); err != nil {
		return fmt.Errorf("SET GLOBAL rpl_semi_sync_master_enabled=ON: %w", err)
	}

	noSlaveVal := "OFF"
	if waitNoSlave {
		noSlaveVal = "ON"
	}
	if _, err := client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_wait_no_slave = `+noSlaveVal); err != nil {
		return fmt.Errorf("SET GLOBAL rpl_semi_sync_master_wait_no_slave: %w", err)
	}

	// Best-effort tuning: wait for exactly 1 replica ACK, fall back to async after 1s.
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_wait_for_slave_count = 1`) //nolint:errcheck
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_timeout = 1000`)           //nolint:errcheck

	return nil
}

// temporarilyLiftReadOnly disables read_only and super_read_only on the node so that
// INSTALL PLUGIN can write to mysql.plugin, then returns a restore func. Replicas run
// with super_read_only=ON which silently blocks INSTALL PLUGIN even for SUPER users.
// SET GLOBAL and replication control statements (STOP/START REPLICA) are not blocked.
func temporarilyLiftReadOnly(ctx context.Context, client *mysqlclient.NodeClient) func() {
	var superRO, ro int
	client.QueryRowContext(ctx, `SELECT @@super_read_only`).Scan(&superRO) //nolint:errcheck
	client.QueryRowContext(ctx, `SELECT @@read_only`).Scan(&ro)            //nolint:errcheck

	if superRO == 1 {
		client.ExecContext(ctx, `SET GLOBAL super_read_only = OFF`) //nolint:errcheck
	}
	if ro == 1 || superRO == 1 {
		client.ExecContext(ctx, `SET GLOBAL read_only = OFF`) //nolint:errcheck
	}

	return func() {
		if ro == 1 || superRO == 1 {
			client.ExecContext(ctx, `SET GLOBAL read_only = ON`) //nolint:errcheck
		}
		if superRO == 1 {
			client.ExecContext(ctx, `SET GLOBAL super_read_only = ON`) //nolint:errcheck
		}
	}
}

// EnableSemiSyncSlave installs the replica semi-sync plugin (idempotent) and enables it.
// Handles both old MySQL slave naming and new MariaDB/MySQL 8.0.26+ replica naming.
// Restarts the IO thread after enabling so the replica reconnects in semi-sync mode.
// Returns an error if the plugin cannot be loaded — callers must treat this as fatal
// for planned switchover to guarantee data consistency.
func EnableSemiSyncSlave(ctx context.Context, client *mysqlclient.NodeClient) error {
	names := detectSemiSyncReplicaNames(ctx, client)

	// Install only if not already active. Replicas run with super_read_only=ON which
	// blocks INSTALL PLUGIN — lift it for the install, then restore.
	if !isSemiSyncPluginActive(ctx, client, names.pluginName) {
		restore := temporarilyLiftReadOnly(ctx, client)
		client.ExecContext(ctx, `INSTALL PLUGIN `+names.pluginName+` SONAME '`+names.soName+`'`) //nolint:errcheck
		restore()
	}

	if !isSemiSyncPluginActive(ctx, client, names.pluginName) {
		return fmt.Errorf("semi-sync replica plugin could not be loaded (tried %s / %s) — ensure the plugin SO is installed on this node", names.pluginName, names.soName)
	}

	if _, err := client.ExecContext(ctx, `SET GLOBAL `+names.enabledVar+` = ON`); err != nil {
		return fmt.Errorf("SET GLOBAL %s=ON: %w", names.enabledVar, err)
	}

	// Restart IO thread so the replica reconnects and completes the semi-sync handshake
	// with the master. Without this, Rpl_semi_sync_master_clients stays 0.
	if _, err := client.ExecContext(ctx, `STOP REPLICA IO_THREAD`); err != nil {
		client.ExecContext(ctx, `STOP SLAVE IO_THREAD`) //nolint:errcheck
	}
	if _, err := client.ExecContext(ctx, `START REPLICA IO_THREAD`); err != nil {
		client.ExecContext(ctx, `START SLAVE IO_THREAD`) //nolint:errcheck
	}

	return nil
}

// ValidateSemiSyncConnected polls Rpl_semi_sync_master_clients on the master until at
// least one semi-sync replica is connected, or the deadline is reached.
// Must be called after EnableSemiSyncMaster + EnableSemiSyncSlave to confirm the
// handshake completed before the switchover blocks writes.
func ValidateSemiSyncConnected(ctx context.Context, masterClient *mysqlclient.NodeClient, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		var name, value string
		row := masterClient.QueryRowContext(ctx, `SHOW STATUS LIKE 'Rpl_semi_sync_master_clients'`)
		if err := row.Scan(&name, &value); err == nil {
			if n, _ := strconv.Atoi(value); n > 0 {
				return nil
			}
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	return fmt.Errorf("no semi-sync replica connected to master after %s — replica did not acknowledge semi-sync handshake", timeout)
}

// DisableSemiSync turns off semi-sync on the node (all naming variants).
// Called after planned failover to leave nodes in async mode.
func DisableSemiSync(ctx context.Context, client *mysqlclient.NodeClient) {
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_enabled = OFF`)  //nolint:errcheck
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_slave_enabled = OFF`)   //nolint:errcheck
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_replica_enabled = OFF`) //nolint:errcheck
}
