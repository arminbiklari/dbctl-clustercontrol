package replication

import (
	"context"
	"fmt"
	"strconv"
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
func GetSemiSyncStatus(ctx context.Context, client *mysqlclient.NodeClient) (*SemiSyncStatus, error) {
	rows, err := client.QueryContext(ctx, `
		SHOW GLOBAL VARIABLES WHERE Variable_name IN (
			'rpl_semi_sync_master_enabled',
			'rpl_semi_sync_slave_enabled',
			'rpl_semi_sync_master_wait_no_slave',
			'rpl_semi_sync_master_clients'
		)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	vars := make(map[string]string, 4)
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
		SlaveEnabled:  vars["rpl_semi_sync_slave_enabled"] == "ON",
		WaitNoSlave:   vars["rpl_semi_sync_master_wait_no_slave"] == "ON",
	}
	if n, err := strconv.Atoi(vars["rpl_semi_sync_master_clients"]); err == nil {
		s.MasterClients = n
	}

	// Check whether the plugin is active in information_schema.PLUGINS.
	var pluginCount int
	row := client.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.PLUGINS
		 WHERE PLUGIN_NAME IN ('rpl_semi_sync_master','rpl_semi_sync_slave')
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

// EnableSemiSyncMaster installs the master semi-sync plugin (idempotent) and enables it.
// waitNoSlave=false means "fall back to async when no semi-sync replica is connected",
// which is the safe production default — writes are never blocked by a missing replica.
func EnableSemiSyncMaster(ctx context.Context, client *mysqlclient.NodeClient, waitNoSlave bool) error {
	// INSTALL PLUGIN is idempotent when already active; ignore "already exists" error.
	client.ExecContext(ctx, `INSTALL PLUGIN rpl_semi_sync_master SONAME 'semisync_master.so'`) //nolint:errcheck

	if !isSemiSyncPluginActive(ctx, client, "rpl_semi_sync_master") {
		return fmt.Errorf("semi-sync master plugin could not be loaded — install semisync_master.so on this node")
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
	return nil
}

// EnableSemiSyncSlave installs the slave semi-sync plugin (idempotent) and enables it.
// Returns an error if the plugin cannot be loaded — callers must treat this as fatal
// for planned switchover to guarantee data consistency.
func EnableSemiSyncSlave(ctx context.Context, client *mysqlclient.NodeClient) error {
	// INSTALL PLUGIN is idempotent; "already exists" error is expected and ignored.
	client.ExecContext(ctx, `INSTALL PLUGIN rpl_semi_sync_slave SONAME 'semisync_slave.so'`) //nolint:errcheck

	if !isSemiSyncPluginActive(ctx, client, "rpl_semi_sync_slave") {
		return fmt.Errorf("semi-sync slave plugin could not be loaded — install semisync_slave.so on this node")
	}

	if _, err := client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_slave_enabled = ON`); err != nil {
		return fmt.Errorf("SET GLOBAL rpl_semi_sync_slave_enabled=ON: %w", err)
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

// DisableSemiSync turns off both master and slave semi-sync plugins on the node.
// Called after planned failover to leave the old master in async mode.
func DisableSemiSync(ctx context.Context, client *mysqlclient.NodeClient) {
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_enabled = OFF`) //nolint:errcheck
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_slave_enabled = OFF`)  //nolint:errcheck
}
