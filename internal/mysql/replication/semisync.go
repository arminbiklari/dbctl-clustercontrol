package replication

import (
	"context"
	"strconv"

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

// EnableSemiSyncMaster installs the master semi-sync plugin (idempotent) and enables it.
// waitNoSlave=false means "fall back to async when no semi-sync replica is connected",
// which is the safe production default — writes are never blocked by a missing replica.
func EnableSemiSyncMaster(ctx context.Context, client *mysqlclient.NodeClient, waitNoSlave bool) error {
	// INSTALL PLUGIN is idempotent when the plugin is already active; ignore the error.
	client.ExecContext(ctx, `INSTALL PLUGIN rpl_semi_sync_master SONAME 'semisync_master.so'`) //nolint:errcheck

	if _, err := client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_enabled = ON`); err != nil {
		return err
	}
	noSlaveVal := "OFF"
	if waitNoSlave {
		noSlaveVal = "ON"
	}
	_, err := client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_wait_no_slave = `+noSlaveVal)
	return err
}

// EnableSemiSyncSlave installs the slave semi-sync plugin (idempotent) and enables it.
func EnableSemiSyncSlave(ctx context.Context, client *mysqlclient.NodeClient) error {
	client.ExecContext(ctx, `INSTALL PLUGIN rpl_semi_sync_slave SONAME 'semisync_slave.so'`) //nolint:errcheck
	_, err := client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_slave_enabled = ON`)
	return err
}

// DisableSemiSync turns off both master and slave semi-sync plugins on the node.
// Called after planned failover to leave the new master in async mode.
func DisableSemiSync(ctx context.Context, client *mysqlclient.NodeClient) {
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_master_enabled = OFF`) //nolint:errcheck
	client.ExecContext(ctx, `SET GLOBAL rpl_semi_sync_slave_enabled = OFF`)  //nolint:errcheck
}
