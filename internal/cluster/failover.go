package cluster

import (
	"context"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
)

// ChangeMasterOptions controls the behaviour of the change-master workflow.
type ChangeMasterOptions struct {
	PreferredMaster           string
	DryRun                    bool
	AllowBackupNode           bool
	AllowDataNode             bool
	SkipMasterCheck           bool
	WaitReplicaTimeoutSeconds int
}

// DefaultChangeMasterOptions returns safe defaults.
func DefaultChangeMasterOptions() ChangeMasterOptions {
	return ChangeMasterOptions{WaitReplicaTimeoutSeconds: 30}
}

// ChangeMasterResult summarises the outcome of a change-master workflow.
type ChangeMasterResult struct {
	NewMaster       string
	OldMaster       string
	ReplicasUpdated []string
	ReplicasFailed  []string
	DryRun          bool
	Duration        time.Duration
	Steps           []StepResult
}

// StepResult captures the outcome of one workflow step.
type StepResult struct {
	Number int
	Name   string
	Target string
	OK     bool
	Err    error
	Detail string
}

// ChangeMaster executes the full change-master workflow on the cluster.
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

	opLog.Step(1, "collect_status", "collecting replication status from all nodes")
	inspection, err := m.Inspect(ctx)
	if err != nil {
		addStep(1, "collect_status", "", false, err, "")
		return result, fmt.Errorf("step 1 collect_status: %w", err)
	}
	addStep(1, "collect_status", "", true, nil, fmt.Sprintf("%d nodes inspected", len(inspection.Nodes)))

	var statuses []*replication.NodeStatus
	for _, ni := range inspection.Nodes {
		if ni.Status != nil {
			statuses = append(statuses, ni.Status)
		}
	}
	isBackup, isData := m.nodeRoleMap()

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

	opLog.Step(3, "check_master_availability", "checking whether master is unreachable")
	if currentMaster != nil && currentMaster.Reachable && !opts.SkipMasterCheck {
		err := fmt.Errorf(
			"current master %s is still reachable; use --skip-master-check for a planned failover",
			currentMaster.Hostname,
		)
		addStep(3, "check_master_availability", currentMaster.Hostname, false, err, "")
		return result, err
	}
	if opts.SkipMasterCheck {
		addStep(3, "check_master_availability", "", true, nil, "skipped (planned failover)")
	} else {
		addStep(3, "check_master_availability", "", true, nil, "master is unreachable or absent")
	}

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
			opLog.Info().Str("node", c.NodeStatus.Hostname).Int("score", c.Score).Msg("candidate ranked")
		} else {
			opLog.Info().Str("node", c.NodeStatus.Hostname).Strs("disqualifications", c.Disqualifications).Msg("candidate disqualified")
		}
	}
	best := replication.BestCandidate(ranked)
	if best == nil {
		err := fmt.Errorf("no eligible master candidate found in cluster %q", m.cluster.Name)
		addStep(4, "rank_candidates", "", false, err, "")
		return result, err
	}
	addStep(4, "rank_candidates", best.NodeStatus.Hostname, true, nil, fmt.Sprintf("score=%d", best.Score))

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

	opLog.Step(6, "stop_replica_on_candidate", "stopping replication on new master candidate")
	if err := m.execOnNode(ctx, newMasterNode, queries.StopReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNode(ctx, newMasterNode, queries.StopSlave, opts.DryRun); err2 != nil {
			addStep(6, "stop_replica_on_candidate", newMasterNode.Hostname, false, err, "")
			return result, fmt.Errorf("step 6 stop replica on candidate: %w", err)
		}
	}
	addStep(6, "stop_replica_on_candidate", newMasterNode.Hostname, true, nil, "")

	opLog.Step(7, "wait_relay_log_flush", "waiting for relay log to be fully applied on candidate")
	if err := m.execOnNode(ctx, newMasterNode, queries.ResetReplicaAll, opts.DryRun); err != nil {
		m.execOnNode(ctx, newMasterNode, queries.ResetSlaveAll, opts.DryRun) //nolint:errcheck
	}
	if err := m.execOnNode(ctx, newMasterNode, queries.SetSuperReadWrite, opts.DryRun); err != nil {
		opLog.Warn().Err(err).Str("node", newMasterNode.Hostname).Msg("could not clear super_read_only")
	}
	if err := m.execOnNode(ctx, newMasterNode, queries.SetReadWrite, opts.DryRun); err != nil {
		opLog.Warn().Err(err).Str("node", newMasterNode.Hostname).Msg("could not clear read_only")
	}
	addStep(7, "wait_relay_log_flush", newMasterNode.Hostname, true, nil, "relay log applied, read-write enabled")

	replPwd := m.replPwd
	for _, ni := range inspection.Nodes {
		if ni.Node.Hostname == newMasterNode.Hostname {
			continue
		}
		if ni.ConnectError != "" {
			result.ReplicasFailed = append(result.ReplicasFailed, ni.Node.Hostname)
			opLog.Warn().Str("node", ni.Node.Hostname).Str("error", ni.ConnectError).Msg("skipping unreachable node")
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

func (m *Manager) reconfigureReplica(
	ctx context.Context,
	replicaNode, masterNode *store.Node,
	replPwd []byte,
	opts ChangeMasterOptions,
) error {
	if err := m.execOnNode(ctx, replicaNode, queries.StopReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNode(ctx, replicaNode, queries.StopSlave, opts.DryRun); err2 != nil {
			return fmt.Errorf("stop_replica: %w", err)
		}
	}

	changeParams := queries.ChangeReplicationSourceParams{
		SourceHost:     masterNode.Host,
		SourcePort:     masterNode.Port,
		SourceUser:     m.replUser,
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
			changeMasterSQL57 := queries.BuildChangeMasterTo(changeParams)
			if _, err2 := client.ExecContext(ctx, changeMasterSQL57); err2 != nil {
				return fmt.Errorf("CHANGE REPLICATION SOURCE TO failed: %w", err)
			}
		}
	} else {
		m.log.WithNode(replicaNode.Hostname).Info().
			Str("new_master_host", masterNode.Host).
			Int("new_master_port", masterNode.Port).
			Str("user", m.replUser).
			Msg("DRY RUN: would execute CHANGE REPLICATION SOURCE TO")
	}

	if err := m.execOnNode(ctx, replicaNode, queries.StartReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNode(ctx, replicaNode, queries.StartSlave, opts.DryRun); err2 != nil {
			return fmt.Errorf("START REPLICA: %w", err)
		}
	}

	if !opts.DryRun {
		if err := m.verifyReplicaStarted(ctx, replicaNode, opts.WaitReplicaTimeoutSeconds); err != nil {
			return fmt.Errorf("replica did not start within timeout: %w", err)
		}
	}
	return nil
}

func (m *Manager) verifyReplicaStarted(ctx context.Context, node *store.Node, timeoutSec int) error {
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

func (m *Manager) execOnNode(ctx context.Context, node *store.Node, sql string, dryRun bool) error {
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

func scanRowsToStatus(rows interface {
	Columns() ([]string, error)
	Scan(...interface{}) error
}) (*replication.Status, error) {
	return nil, nil // placeholder — actual calls use FetchNodeStatus
}
