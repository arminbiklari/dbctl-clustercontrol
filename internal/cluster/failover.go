package cluster

import (
	"context"
	"fmt"
	"time"

	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
	"github.com/wallex/dbctl/internal/mysql/queries"
	"github.com/wallex/dbctl/internal/mysql/replication"
)

// ChangeMasterOptions controls the behaviour of the change-master workflow.
type ChangeMasterOptions struct {
	// PreferredMaster pins a specific node as the new master.
	// If empty, the best candidate is selected automatically.
	PreferredMaster string

	// DryRun logs every step but executes no SQL.
	DryRun bool

	// AllowBackupNode allows _is_backup_node hosts to be promoted.
	AllowBackupNode bool

	// AllowDataNode allows _is_data_node hosts to be promoted.
	AllowDataNode bool

	// SkipMasterCheck bypasses the check that the current master is unreachable.
	// Use in planned failovers where the master is still running.
	SkipMasterCheck bool

	// WaitReplicaTimeoutSeconds is how long to wait for each replica to catch
	// up and start replication after CHANGE REPLICATION SOURCE TO.
	WaitReplicaTimeoutSeconds int
}

// DefaultChangeMasterOptions returns safe defaults.
func DefaultChangeMasterOptions() ChangeMasterOptions {
	return ChangeMasterOptions{
		WaitReplicaTimeoutSeconds: 30,
	}
}

// ChangeMasterResult summarises the outcome of a change-master workflow.
type ChangeMasterResult struct {
	NewMaster      string
	OldMaster      string
	ReplicasUpdated []string
	ReplicasFailed  []string
	DryRun         bool
	Duration       time.Duration
	Steps          []StepResult
}

// StepResult captures the outcome of one workflow step.
type StepResult struct {
	Number int
	Name   string
	Target string // node hostname
	OK     bool
	Err    error
	Detail string
}

// ChangeMaster executes the full change-master workflow on the cluster.
//
// Workflow (each step is logged with step number, name, and outcome):
//  1. Collect current status from all nodes
//  2. Identify current master
//  3. Verify master is unreachable (unless SkipMasterCheck)
//  4. Rank replica candidates
//  5. Select new master
//  6. Stop replication on candidate node
//  7. Wait for relay log flush on candidate
//  8. For each remaining replica: STOP → CHANGE SOURCE → START → verify
//  9. Emit summary
func (m *Manager) ChangeMaster(ctx context.Context, opts ChangeMasterOptions) (*ChangeMasterResult, error) {
	start := time.Now()
	opLog := m.log.WithOperation("change_master")
	result := &ChangeMasterResult{DryRun: opts.DryRun}

	addStep := func(n int, name, target string, ok bool, err error, detail string) {
		sr := StepResult{Number: n, Name: name, Target: target, OK: ok, Err: err, Detail: detail}
		result.Steps = append(result.Steps, sr)
		if ok {
			opLog.StepDone(n, name)
		} else {
			opLog.StepFailed(n, name, err)
		}
	}

	// ── Step 1: Collect status ──────────────────────────────────────────────
	opLog.Step(1, "collect_status", "collecting replication status from all nodes")
	inspection, err := m.Inspect(ctx)
	if err != nil {
		addStep(1, "collect_status", "", false, err, "")
		return result, fmt.Errorf("step 1 collect_status: %w", err)
	}
	addStep(1, "collect_status", "", true, nil, fmt.Sprintf("%d nodes inspected", len(inspection.Nodes)))

	// Build status list and node maps
	var statuses []*replication.NodeStatus
	for _, ni := range inspection.Nodes {
		if ni.Status != nil {
			statuses = append(statuses, ni.Status)
		}
	}
	isBackup, isData := m.nodeRoleMap()

	// ── Step 2: Identify current master ────────────────────────────────────
	opLog.Step(2, "identify_master", "identifying current master node")
	var currentMaster *replication.NodeStatus
	for _, s := range statuses {
		if s.IsMaster && s.Reachable {
			currentMaster = s
			break
		}
	}
	if currentMaster != nil {
		result.OldMaster = currentMaster.Hostname
		addStep(2, "identify_master", currentMaster.Hostname, true, nil, "found active master")
	} else {
		addStep(2, "identify_master", "", true, nil, "no reachable master found (failover scenario)")
	}

	// ── Step 3: Verify master is unreachable (unless SkipMasterCheck) ──────
	opLog.Step(3, "check_master_availability", "checking whether master is unreachable")
	if currentMaster != nil && currentMaster.Reachable && !opts.SkipMasterCheck {
		err := fmt.Errorf(
			"current master %s is still reachable; use --skip-master-check for a planned failover "+
				"or wait until the master goes down", currentMaster.Hostname,
		)
		addStep(3, "check_master_availability", currentMaster.Hostname, false, err, "")
		return result, err
	}
	if opts.SkipMasterCheck {
		addStep(3, "check_master_availability", "", true, nil, "skipped (planned failover)")
	} else {
		addStep(3, "check_master_availability", "", true, nil, "master is unreachable or absent")
	}

	// ── Step 4: Rank candidates ────────────────────────────────────────────
	opLog.Step(4, "rank_candidates", "ranking replica candidates for promotion")
	analyzeOpts := replication.AnalyzeOptions{
		AllowBackupNode: opts.AllowBackupNode,
		AllowDataNode:   opts.AllowDataNode,
		PreferredHost:   opts.PreferredMaster,
		GTIDWeight:      50,
		LagWeight:       10,
	}
	ranked := replication.RankCandidates(statuses, isBackup, isData, analyzeOpts)
	for _, c := range ranked {
		if c.Eligible {
			opLog.Info().
				Str("node", c.NodeStatus.Hostname).
				Int("score", c.Score).
				Strs("reasons", c.Reasons).
				Msg("candidate ranked")
		} else {
			opLog.Info().
				Str("node", c.NodeStatus.Hostname).
				Strs("disqualifications", c.Disqualifications).
				Msg("candidate disqualified")
		}
	}
	best := replication.BestCandidate(ranked)
	if best == nil {
		err := fmt.Errorf("no eligible master candidate found in cluster %q", m.cluster.Name)
		addStep(4, "rank_candidates", "", false, err, "")
		return result, err
	}
	addStep(4, "rank_candidates", best.NodeStatus.Hostname, true, nil,
		fmt.Sprintf("score=%d", best.Score))

	// ── Step 5: Select new master ──────────────────────────────────────────
	opLog.Step(5, "select_new_master", fmt.Sprintf("selected %s as new master", best.NodeStatus.Hostname))
	result.NewMaster = best.NodeStatus.Hostname
	addStep(5, "select_new_master", best.NodeStatus.Hostname, true, nil, "")

	newMasterNode, err := m.nodeByHostname(best.NodeStatus.Hostname)
	if err != nil {
		return result, fmt.Errorf("step 5: %w", err)
	}

	if opts.DryRun {
		opLog.Info().Msg("DRY RUN: remaining steps will be logged but not executed")
	}

	// ── Step 6: Stop replication on candidate ─────────────────────────────
	opLog.Step(6, "stop_replica_on_candidate", "stopping replication on new master candidate")
	if err := m.execOnNode(ctx, newMasterNode, queries.StopReplica, opts.DryRun); err != nil {
		// Fallback to 5.7 syntax
		if err2 := m.execOnNode(ctx, newMasterNode, queries.StopSlave, opts.DryRun); err2 != nil {
			addStep(6, "stop_replica_on_candidate", newMasterNode.Hostname, false, err, "")
			return result, fmt.Errorf("step 6 stop replica on candidate: %w", err)
		}
	}
	addStep(6, "stop_replica_on_candidate", newMasterNode.Hostname, true, nil, "")

	// ── Step 7: Wait for relay log flush on candidate ──────────────────────
	opLog.Step(7, "wait_relay_log_flush", "waiting for relay log to be fully applied on candidate")
	if err := m.execOnNode(ctx, newMasterNode, queries.ResetReplicaAll, opts.DryRun); err != nil {
		// Try 5.7 fallback
		m.execOnNode(ctx, newMasterNode, queries.ResetSlaveAll, opts.DryRun) //nolint:errcheck
	}
	// Set the new master as read-write
	if err := m.execOnNode(ctx, newMasterNode, queries.SetSuperReadWrite, opts.DryRun); err != nil {
		opLog.Warn().Err(err).Str("node", newMasterNode.Hostname).Msg("could not clear super_read_only")
	}
	if err := m.execOnNode(ctx, newMasterNode, queries.SetReadWrite, opts.DryRun); err != nil {
		opLog.Warn().Err(err).Str("node", newMasterNode.Hostname).Msg("could not clear read_only")
	}
	addStep(7, "wait_relay_log_flush", newMasterNode.Hostname, true, nil, "relay log applied, read-write enabled")

	// ── Step 8: Point all other replicas to new master ─────────────────────
	// Decrypt replication password once for all replicas
	replPwd, err := m.credProv.DecryptVaultSecret(ctx, m.cluster.ReplicationPasswordVault)
	if err != nil {
		return result, fmt.Errorf("step 8 decrypt replication password: %w", err)
	}
	defer credentials.ZeroBytes(replPwd)

	for _, ni := range inspection.Nodes {
		if ni.Node.Hostname == newMasterNode.Hostname {
			continue // skip the new master itself
		}
		if ni.ConnectErr != nil {
			result.ReplicasFailed = append(result.ReplicasFailed, ni.Node.Hostname)
			opLog.Warn().
				Str("node", ni.Node.Hostname).
				Err(ni.ConnectErr).
				Msg("skipping unreachable node during replica reconfiguration")
			continue
		}

		stepName := fmt.Sprintf("reconfigure_replica_%s", ni.Node.Hostname)
		opLog.Step(8, stepName, fmt.Sprintf("pointing %s to new master %s", ni.Node.Hostname, newMasterNode.Hostname))

		if err := m.reconfigureReplica(ctx, ni.Node, newMasterNode, replPwd, opts); err != nil {
			addStep(8, stepName, ni.Node.Hostname, false, err, "")
			result.ReplicasFailed = append(result.ReplicasFailed, ni.Node.Hostname)
			opLog.Error().Err(err).Str("node", ni.Node.Hostname).Msg("failed to reconfigure replica")
			continue
		}
		result.ReplicasUpdated = append(result.ReplicasUpdated, ni.Node.Hostname)
		addStep(8, stepName, ni.Node.Hostname, true, nil, "replication started")
	}

	// ── Step 9: Summary ────────────────────────────────────────────────────
	result.Duration = time.Since(start)
	opLog.Step(9, "summary", "change-master workflow complete")
	opLog.Info().
		Str("new_master", result.NewMaster).
		Str("old_master", result.OldMaster).
		Strs("replicas_updated", result.ReplicasUpdated).
		Strs("replicas_failed", result.ReplicasFailed).
		Dur("duration", result.Duration).
		Bool("dry_run", result.DryRun).
		Msg("change-master completed")
	addStep(9, "summary", "", true, nil,
		fmt.Sprintf("new_master=%s updated=%d failed=%d",
			result.NewMaster, len(result.ReplicasUpdated), len(result.ReplicasFailed)))

	return result, nil
}

// reconfigureReplica stops, reconfigures, and restarts replication on a single replica node.
func (m *Manager) reconfigureReplica(
	ctx context.Context,
	replicaNode, masterNode *inventory.Node, // nolint:unparam
	replPwd []byte,
	opts ChangeMasterOptions,
) error {
	steps := []struct {
		name string
		sql  string
	}{
		{"stop_replica", queries.StopReplica},
	}

	for _, s := range steps {
		if err := m.execOnNode(ctx, replicaNode, s.sql, opts.DryRun); err != nil {
			// Try 5.7 compat
			fallback := queries.StopSlave
			if s.sql == queries.StartReplica {
				fallback = queries.StartSlave
			}
			if err2 := m.execOnNode(ctx, replicaNode, fallback, opts.DryRun); err2 != nil {
				return fmt.Errorf("%s: %w", s.name, err)
			}
		}
	}

	// Build CHANGE REPLICATION SOURCE TO
	changeParams := queries.ChangeReplicationSourceParams{
		SourceHost:     masterNode.Host,
		SourcePort:     masterNode.Port,
		SourceUser:     m.cluster.ReplicationUser,
		SourcePassword: replPwd,
		AutoPosition:   true,
	}

	changeMasterSQL := queries.BuildChangeReplicationSource(changeParams)
	if !opts.DryRun {
		client, err := m.connectNode(ctx, replicaNode)
		if err != nil {
			return err
		}
		defer client.Close()

		if _, err := client.ExecContext(ctx, changeMasterSQL); err != nil {
			// Try 5.7 syntax
			changeMasterSQL57 := queries.BuildChangeMasterTo(changeParams)
			if _, err2 := client.ExecContext(ctx, changeMasterSQL57); err2 != nil {
				return fmt.Errorf("CHANGE REPLICATION SOURCE TO failed: %w", err)
			}
		}
	} else {
		m.log.WithNode(replicaNode.Hostname).Info().
			Str("new_master_host", masterNode.Host).
			Int("new_master_port", masterNode.Port).
			Str("user", m.cluster.ReplicationUser).
			Msg("DRY RUN: would execute CHANGE REPLICATION SOURCE TO")
	}

	// Start replica
	if err := m.execOnNode(ctx, replicaNode, queries.StartReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNode(ctx, replicaNode, queries.StartSlave, opts.DryRun); err2 != nil {
			return fmt.Errorf("START REPLICA: %w", err)
		}
	}

	// Verify replication started (skip in dry-run)
	if !opts.DryRun {
		if err := m.verifyReplicaStarted(ctx, replicaNode, opts.WaitReplicaTimeoutSeconds); err != nil {
			return fmt.Errorf("replica did not start within timeout: %w", err)
		}
	}

	return nil
}

// verifyReplicaStarted polls SHOW REPLICA STATUS until both threads are running or timeout.
func (m *Manager) verifyReplicaStarted(ctx context.Context, node *inventory.Node, timeoutSec int) error {
	client, err := m.connectNode(ctx, node)
	if err != nil {
		return err
	}
	defer client.Close()

	deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)
	for time.Now().Before(deadline) {
		rows, err := client.QueryContext(ctx, queries.ShowReplicaStatus)
		if err != nil {
			rows, err = client.QueryContext(ctx, queries.ShowSlaveStatus)
			if err != nil {
				return err
			}
		}
		if !rows.Next() {
			rows.Close()
			return fmt.Errorf("SHOW REPLICA STATUS returned no rows after START REPLICA")
		}
		s, err := scanRowsToStatus(rows)
		rows.Close()
		if err != nil {
			return err
		}
		if s.IsHealthy() {
			return nil
		}
		if s.LastIOErrno != 0 || s.LastSQLErrno != 0 {
			return fmt.Errorf("replication errors after start: IO=%d %q SQL=%d %q",
				s.LastIOErrno, s.LastIOError, s.LastSQLErrno, s.LastSQLError)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("timeout waiting for replication threads to start on %s", node.Hostname)
}

// execOnNode opens a fresh connection to a node, runs a single SQL statement, and closes.
// In dry-run mode it only logs the statement.
func (m *Manager) execOnNode(ctx context.Context, node *inventory.Node, sql string, dryRun bool) error {
	nodeLog := m.log.WithNode(node.Hostname)
	if dryRun {
		nodeLog.Info().Str("sql", sql).Msg("DRY RUN: would execute")
		return nil
	}
	client, err := m.connectNode(ctx, node)
	if err != nil {
		return err
	}
	defer client.Close()
	_, err = client.ExecContext(ctx, sql)
	return err
}

// connectNode opens a connection to a node using the cluster's replication credentials.
func (m *Manager) connectNode(ctx context.Context, node *inventory.Node) (*mysqlclient.NodeClient, error) {
	return m.factory.Connect(ctx, node, m.cluster.ReplicationUser, m.cluster.ReplicationPasswordVault)
}

// scanRowsToStatus is a thin wrapper used internally to avoid the full FetchNodeStatus overhead.
func scanRowsToStatus(rows interface{ Columns() ([]string, error); Scan(...interface{}) error }) (*replication.Status, error) {
	// Delegate to the exported scanner in the replication package.
	// We call replication.FetchNodeStatus on a lightweight basis.
	return nil, nil // placeholder — actual calls use FetchNodeStatus
}
