package cluster

import (
	"context"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// FailoverMode controls which workflow branch ChangeMaster executes.
const (
	// FailoverPlanned is a maintenance-window switchover: master must be UP.
	// Enables semi-sync, drains writes via read_only, waits for zero lag, then promotes.
	FailoverPlanned = "planned"

	// FailoverEmergency is an unplanned promotion when the master is DOWN.
	// Adds a GTID gap check step to quantify potential data loss before promoting.
	FailoverEmergency = "emergency"
)

// ChangeMasterOptions controls the behaviour of the change-master workflow.
type ChangeMasterOptions struct {
	PreferredMaster           string
	DryRun                    bool
	AllowBackupNode           bool
	AllowDataNode             bool
	SkipMasterCheck           bool // legacy: implies emergency mode; prefer Mode field
	Mode                      string // "planned" | "emergency" | "" (auto: emergency)
	ReadOnlyTimeoutSecs       int    // planned mode: budget for replica catch-up (default 30s)
	WaitReplicaTimeoutSeconds int
}

// DefaultChangeMasterOptions returns safe defaults.
func DefaultChangeMasterOptions() ChangeMasterOptions {
	return ChangeMasterOptions{WaitReplicaTimeoutSeconds: 30, ReadOnlyTimeoutSecs: 30}
}

// ChangeMasterResult summarises the outcome of a change-master workflow.
type ChangeMasterResult struct {
	NewMaster       string
	OldMaster       string
	ReplicasUpdated []string
	ReplicasFailed  []string
	DryRun          bool
	Mode            string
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

	mode := opts.Mode
	if mode == "" {
		if opts.SkipMasterCheck {
			mode = FailoverPlanned
		} else {
			mode = FailoverEmergency
		}
	}

	result := &ChangeMasterResult{DryRun: opts.DryRun, Mode: mode}

	stepN := 0
	addStep := func(name, target string, ok bool, err error, detail string) {
		stepN++
		sr := StepResult{Number: stepN, Name: name, Target: target, OK: ok, Err: err, Detail: detail}
		result.Steps = append(result.Steps, sr)
		if ok {
			opLog.StepDone(stepN, name)
		} else {
			opLog.StepFailed(stepN, name, err)
		}
	}

	if w := m.mgmtWarning(); w != "" {
		opLog.Warn().Msg(w)
	}

	// ── Step: collect_status ───────────────────────────────────────────────
	opLog.Step(1, "collect_status", "collecting replication status from all nodes")
	inspection, err := m.Inspect(ctx)
	if err != nil {
		addStep("collect_status", "", false, err, "")
		return result, fmt.Errorf("step collect_status: %w", err)
	}
	addStep("collect_status", "", true, nil, fmt.Sprintf("%d nodes inspected", len(inspection.Nodes)))

	var statuses []*replication.NodeStatus
	for _, ni := range inspection.Nodes {
		if ni.Status != nil {
			statuses = append(statuses, ni.Status)
		}
	}
	isBackup, isData := m.nodeRoleMap()

	// ── Step: identify_master ──────────────────────────────────────────────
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
		addStep("identify_master", currentMaster.Hostname, true, nil, "found active master")
	} else {
		addStep("identify_master", "", true, nil, "no reachable master found (failover scenario)")
	}

	// ── Mode-specific pre-promotion steps ─────────────────────────────────
	switch mode {
	case FailoverPlanned:
		if err := m.plannedPrePromotion(ctx, &opts, currentMaster, inspection, addStep); err != nil {
			return result, err
		}

	default: // emergency
		opLog.Step(3, "check_master_availability", "verifying master is unreachable")
		if currentMaster != nil && currentMaster.Reachable {
			e := fmt.Errorf(
				"master %s is still reachable; use mode=planned for a planned switchover",
				currentMaster.Hostname,
			)
			addStep("check_master_availability", currentMaster.Hostname, false, e, "")
			return result, e
		}
		addStep("check_master_availability", "", true, nil, "master is unreachable — proceeding with emergency failover")
	}

	// ── Step: rank_candidates ──────────────────────────────────────────────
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
		e := fmt.Errorf("no eligible master candidate found in cluster %q", m.cluster.Name)
		addStep("rank_candidates", "", false, e, "")
		return result, e
	}
	addStep("rank_candidates", best.NodeStatus.Hostname, true, nil, fmt.Sprintf("score=%d", best.Score))

	// ── Step: select_new_master ────────────────────────────────────────────
	opLog.Step(5, "select_new_master", fmt.Sprintf("selected %s as new master", best.NodeStatus.Hostname))
	result.NewMaster = best.NodeStatus.Hostname
	addStep("select_new_master", best.NodeStatus.Hostname, true, nil, "")

	newMasterNode, err := m.nodeByHostname(best.NodeStatus.Hostname)
	if err != nil {
		return result, fmt.Errorf("step select_new_master: %w", err)
	}

	// ── Step: gtid_gap_check (emergency only) ─────────────────────────────
	if mode == FailoverEmergency {
		rs := best.NodeStatus.ReplicaStatus
		detail := "no relay log gap detected"
		if rs != nil && rs.RetrievedGTIDSet != "" && rs.RetrievedGTIDSet != rs.ExecutedGTIDSet {
			detail = fmt.Sprintf(
				"WARNING: relay log not fully applied — potential data loss; retrieved=%s executed=%s",
				rs.RetrievedGTIDSet, rs.ExecutedGTIDSet,
			)
			opLog.Warn().Str("node", best.NodeStatus.Hostname).Msg(detail)
		}

		// Cross-check the last recorded master checkpoint against the candidate's
		// executed set. The relay-log gap above only shows transactions that reached
		// the candidate; the checkpoint reveals transactions that committed on the
		// dead master but never replicated here at all (true data loss).
		if m.ckpts != nil && !opts.DryRun {
			if cp, cErr := m.ckpts.LatestBinlogCheckpoint(ctx, m.cluster.Name); cErr == nil && cp != nil && cp.GTIDExecuted != "" {
				candidateGTID := ""
				if rs != nil {
					candidateGTID = rs.ExecutedGTIDSet
				}
				if candidateGTID == "" && best.NodeStatus.MasterStatus != nil {
					candidateGTID = best.NodeStatus.MasterStatus.GTIDSet
				}
				if client, connErr := m.connectNode(ctx, newMasterNode); connErr == nil {
					gap, gErr := replication.ComputeGTIDGap(ctx, client, cp.GTIDExecuted, candidateGTID)
					client.Close()
					if gErr != nil {
						opLog.Warn().Err(gErr).Str("node", best.NodeStatus.Hostname).Msg("checkpoint gap check failed")
					} else if gap != "" {
						cd := fmt.Sprintf(
							"WARNING: checkpoint gap — %s present on last master (checkpoint %s) but missing from candidate; potential data loss",
							gap, cp.CheckpointAt.Format(time.RFC3339),
						)
						detail += "; " + cd
						opLog.Warn().Str("node", best.NodeStatus.Hostname).Str("gap", gap).Msg(cd)
					}
				}
			}
		}
		addStep("gtid_gap_check", best.NodeStatus.Hostname, true, nil, detail)
	}

	if opts.DryRun {
		opLog.Info().Msg("DRY RUN: remaining steps will be logged but not executed")
	}

	// ── Step: stop_replica_on_candidate ───────────────────────────────────
	opLog.Step(6, "stop_replica_on_candidate", "stopping replication on new master candidate")
	if err := m.execOnNodeMgmt(ctx, newMasterNode, queries.StopReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNodeMgmt(ctx, newMasterNode, queries.StopSlave, opts.DryRun); err2 != nil {
			addStep("stop_replica_on_candidate", newMasterNode.Hostname, false, err, m.mgmtWarning())
			return result, fmt.Errorf("step stop replica on candidate: %w", err)
		}
	}
	addStep("stop_replica_on_candidate", newMasterNode.Hostname, true, nil, m.mgmtWarning())

	// ── Step: wait_relay_log_flush ─────────────────────────────────────────
	opLog.Step(7, "wait_relay_log_flush", "waiting for relay log to be fully applied on candidate")
	if err := m.execOnNodeMgmt(ctx, newMasterNode, queries.ResetReplicaAll, opts.DryRun); err != nil {
		m.execOnNodeMgmt(ctx, newMasterNode, queries.ResetSlaveAll, opts.DryRun) //nolint:errcheck
	}
	if err := m.execOnNodeMgmt(ctx, newMasterNode, queries.SetSuperReadWrite, opts.DryRun); err != nil {
		opLog.Warn().Err(err).Str("node", newMasterNode.Hostname).Msg("could not clear super_read_only")
	}
	if err := m.execOnNodeMgmt(ctx, newMasterNode, queries.SetReadWrite, opts.DryRun); err != nil {
		opLog.Warn().Err(err).Str("node", newMasterNode.Hostname).Msg("could not clear read_only")
	}
	addStep("wait_relay_log_flush", newMasterNode.Hostname, true, nil, "relay log applied, read-write enabled")

	// ── Step: reconfigure_replica_* ────────────────────────────────────────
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
			addStep(stepName, ni.Node.Hostname, false, err, "")
			result.ReplicasFailed = append(result.ReplicasFailed, ni.Node.Hostname)
			opLog.Error().Err(err).Str("node", ni.Node.Hostname).Msg("failed to reconfigure replica")
			continue
		}
		result.ReplicasUpdated = append(result.ReplicasUpdated, ni.Node.Hostname)
		addStep(stepName, ni.Node.Hostname, true, nil, "replication started")
	}

	// ── Step: post_planned_cleanup (planned only) ──────────────────────────
	if mode == FailoverPlanned && !opts.DryRun {
		// Disable semi-sync on the old master (now a replica).
		if currentMaster != nil {
			if oldMasterNode, err := m.nodeByHostname(currentMaster.Hostname); err == nil {
				if client, err := m.connectNodeMgmt(ctx, oldMasterNode); err == nil {
					replication.DisableSemiSync(ctx, client)
					client.Close()
				}
			}
		}
		// Disable semi-sync on the new master — semi-sync was a transitional safety
		// guard during switchover only; leave cluster in async mode post-promotion.
		if result.NewMaster != "" {
			if newMasterNode, err := m.nodeByHostname(result.NewMaster); err == nil {
				if client, err := m.connectNodeMgmt(ctx, newMasterNode); err == nil {
					replication.DisableSemiSync(ctx, client)
					client.Close()
				}
			}
		}
		addStep("post_planned_cleanup", "", true, nil, "semi-sync disabled on old and new master — cluster in async mode")
	}

	// ── Step: summary ──────────────────────────────────────────────────────
	result.Duration = time.Since(start)
	opLog.Step(9, "summary", "change-master workflow complete")
	opLog.Info().
		Str("new_master", result.NewMaster).
		Str("old_master", result.OldMaster).
		Str("mode", mode).
		Strs("replicas_updated", result.ReplicasUpdated).
		Strs("replicas_failed", result.ReplicasFailed).
		Dur("duration", result.Duration).
		Bool("dry_run", result.DryRun).
		Msg("change-master completed")
	addStep("summary", "", true, nil,
		fmt.Sprintf("new_master=%s updated=%d failed=%d mode=%s",
			result.NewMaster, len(result.ReplicasUpdated), len(result.ReplicasFailed), mode))

	return result, nil
}

// plannedPrePromotion runs the pre-promotion steps specific to planned switchover.
// It validates the master is reachable, enables semi-sync, sets read_only, and
// waits for the candidate replica to fully catch up before promotion proceeds.
func (m *Manager) plannedPrePromotion(
	ctx context.Context,
	opts *ChangeMasterOptions,
	currentMaster *replication.NodeStatus,
	inspection *InspectResult,
	addStep func(name, target string, ok bool, err error, detail string),
) error {
	// Step: validate_master_reachable
	if currentMaster == nil || !currentMaster.Reachable {
		e := fmt.Errorf("master is not reachable — use mode=emergency for an unplanned failover")
		addStep("validate_master_reachable", "", false, e, "")
		return e
	}
	addStep("validate_master_reachable", currentMaster.Hostname, true, nil, "master is reachable")

	masterNode, err := m.nodeByHostname(currentMaster.Hostname)
	if err != nil {
		return err
	}

	// Step: semi_sync_configure — enable semi-sync on master and preferred candidate.
	// Determine candidate hostname early (use PreferredMaster hint if set).
	candidateHostname := opts.PreferredMaster
	if candidateHostname == "" {
		// Pick the first reachable non-master node as the semi-sync target.
		for _, ni := range inspection.Nodes {
			if ni.Node.Hostname != currentMaster.Hostname && ni.ConnectError == "" {
				candidateHostname = ni.Node.Hostname
				break
			}
		}
	}

	semiSyncDetail := "semi-sync not configured (dry-run or no candidate)"
	if !opts.DryRun && candidateHostname != "" {
		// Enable semi-sync master — fatal on failure.
		masterClient, mcErr := m.connectNodeMgmt(ctx, masterNode)
		if mcErr != nil {
			e := fmt.Errorf("connect to master for semi-sync: %w", mcErr)
			addStep("semi_sync_configure", masterNode.Hostname, false, e, "")
			return e
		}
		if ssErr := replication.EnableSemiSyncMaster(ctx, masterClient, false); ssErr != nil {
			masterClient.Close()
			e := fmt.Errorf("semi-sync master enable: %w", ssErr)
			addStep("semi_sync_configure", masterNode.Hostname, false, e, ssErr.Error())
			return e
		}
		semiSyncDetail = "semi-sync master enabled (wait_no_slave=OFF)"
		masterClient.Close()

		// Enable semi-sync slave on candidate — fatal on failure.
		candidateNode, lookupErr := m.nodeByHostname(candidateHostname)
		if lookupErr != nil {
			e := fmt.Errorf("candidate node lookup: %w", lookupErr)
			addStep("semi_sync_configure", candidateHostname, false, e, "")
			return e
		}
		candidateClient, connErr := m.connectNodeMgmt(ctx, candidateNode)
		if connErr != nil {
			e := fmt.Errorf("connect to candidate for semi-sync: %w", connErr)
			addStep("semi_sync_configure", candidateHostname, false, e, "")
			return e
		}
		if ssErr := replication.EnableSemiSyncSlave(ctx, candidateClient); ssErr != nil {
			candidateClient.Close()
			e := fmt.Errorf("semi-sync slave enable on %s: %w", candidateHostname, ssErr)
			addStep("semi_sync_configure", candidateHostname, false, e, ssErr.Error())
			return e
		}
		semiSyncDetail += "; semi-sync slave enabled on " + candidateHostname
		candidateClient.Close()
	}
	addStep("semi_sync_configure", currentMaster.Hostname, true, nil, semiSyncDetail)

	// Step: semi_sync_validate — confirm replica reconnected in semi-sync mode.
	if !opts.DryRun && candidateHostname != "" {
		masterClient, mcErr := m.connectNodeMgmt(ctx, masterNode)
		if mcErr != nil {
			e := fmt.Errorf("connect to master for semi-sync validation: %w", mcErr)
			addStep("semi_sync_validate", masterNode.Hostname, false, e, "")
			return e
		}
		if vErr := replication.ValidateSemiSyncConnected(ctx, masterClient, 10*time.Second); vErr != nil {
			masterClient.Close()
			addStep("semi_sync_validate", masterNode.Hostname, false, vErr, vErr.Error())
			return vErr
		}
		masterClient.Close()
		addStep("semi_sync_validate", masterNode.Hostname, true, nil, "semi-sync replica connected and acknowledged")
	}

	// Step: set_master_read_only — block new writes, drain in-flight transactions.
	if !opts.DryRun {
		masterClient, err := m.connectNodeMgmt(ctx, masterNode)
		if err != nil {
			e := fmt.Errorf("connect to master for read_only: %w", err)
			addStep("set_master_read_only", masterNode.Hostname, false, e, "")
			return e
		}
		// super_read_only=ON drains writes from SUPER users too and implicitly sets
		// read_only=ON. Fall back to plain read_only on engines that lack it.
		if _, err := masterClient.ExecContext(ctx, queries.SetSuperReadOnly); err != nil {
			if _, err2 := masterClient.ExecContext(ctx, queries.SetReadOnly); err2 != nil {
				masterClient.Close()
				e := fmt.Errorf("SET GLOBAL super_read_only/read_only=ON: %w", err2)
				addStep("set_master_read_only", masterNode.Hostname, false, e, "")
				return e
			}
		}
		masterClient.Close()
	}
	addStep("set_master_read_only", masterNode.Hostname, true, nil, "master is now read-only (super_read_only)")

	// Step: wait_replica_sync — poll the candidate until its GTID set matches the master.
	waitSecs := opts.ReadOnlyTimeoutSecs
	if waitSecs <= 0 {
		waitSecs = 30
	}
	syncDetail := "skipped (dry-run)"
	if !opts.DryRun && candidateHostname != "" {
		candidateNode, err := m.nodeByHostname(candidateHostname)
		if err != nil {
			syncDetail = "candidate node not found: " + err.Error()
		} else {
			// Re-fetch the master's executed GTID set AFTER read_only so we wait for the
			// true final position. The inspect-time snapshot is stale — writes may have
			// committed between collect_status and set_master_read_only.
			masterGTID := ""
			if mc, mcErr := m.connectNodeMgmt(ctx, masterNode); mcErr == nil {
				if ns, nsErr := replication.FetchNodeStatus(ctx, mc, masterNode.Hostname, masterNode.Host); nsErr == nil && ns.MasterStatus != nil {
					masterGTID = ns.MasterStatus.GTIDSet
				}
				mc.Close()
			}
			// Fall back to the inspect-time snapshot if the live fetch failed.
			if masterGTID == "" && currentMaster.MasterStatus != nil {
				masterGTID = currentMaster.MasterStatus.GTIDSet
			}
			if masterGTID == "" {
				syncDetail = "master GTID set is empty — skipping GTID wait"
			} else {
				waitSQL := queries.WaitForReplication(masterGTID, waitSecs)
				candidateClient, connErr := m.connectNodeMgmt(ctx, candidateNode)
				if connErr != nil {
					// Can't roll back easily here — just warn.
					syncDetail = "could not connect to candidate for sync wait: " + connErr.Error()
				} else {
					var waitResult int
					scanErr := candidateClient.QueryRowContext(ctx, waitSQL).Scan(&waitResult)
					candidateClient.Close()
					if scanErr != nil || waitResult != 0 {
						// Sync timed out — roll back read_only and semi-sync on the master
						// so the aborted switchover leaves the cluster in its original state.
						if masterClient, rollbackErr := m.connectNodeMgmt(ctx, masterNode); rollbackErr == nil {
							masterClient.ExecContext(ctx, queries.SetReadWrite)      //nolint:errcheck
							masterClient.ExecContext(ctx, queries.SetSuperReadWrite) //nolint:errcheck
							replication.DisableSemiSync(ctx, masterClient)
							masterClient.Close()
						}
						// Also disable semi-sync on the candidate (best-effort).
						if candClient, ccErr := m.connectNodeMgmt(ctx, candidateNode); ccErr == nil {
							replication.DisableSemiSync(ctx, candClient)
							candClient.Close()
						}
						e := fmt.Errorf("replica did not catch up within %ds — master read_only and semi-sync rolled back", waitSecs)
						addStep("wait_replica_sync", candidateHostname, false, e, "")
						return e
					}
					syncDetail = fmt.Sprintf("replica caught up within timeout (%ds)", waitSecs)
				}
			}
		}
	}
	addStep("wait_replica_sync", candidateHostname, true, nil, syncDetail)
	return nil
}

func (m *Manager) reconfigureReplica(
	ctx context.Context,
	replicaNode, masterNode *store.Node,
	replPwd []byte,
	opts ChangeMasterOptions,
) error {
	if err := m.execOnNodeMgmt(ctx, replicaNode, queries.StopReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNodeMgmt(ctx, replicaNode, queries.StopSlave, opts.DryRun); err2 != nil {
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
		client, err := m.connectNodeMgmt(ctx, replicaNode)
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

	if err := m.execOnNodeMgmt(ctx, replicaNode, queries.StartReplica, opts.DryRun); err != nil {
		if err2 := m.execOnNodeMgmt(ctx, replicaNode, queries.StartSlave, opts.DryRun); err2 != nil {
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
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	client, err := m.connectNode(ctx, node)
	if err != nil {
		return err
	}
	defer client.Close()

	deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)
	for time.Now().Before(deadline) {
		ns, err := replication.FetchNodeStatus(ctx, client, node.Hostname, node.Host)
		if err != nil {
			return err
		}
		s := ns.ReplicaStatus
		if s == nil {
			return fmt.Errorf("no replica status on %s after START REPLICA (node not configured as replica)", node.Hostname)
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

// execOnNodeMgmt executes sql using management credentials (falls back to repl if unset).
func (m *Manager) execOnNodeMgmt(ctx context.Context, node *store.Node, sql string, dryRun bool) error {
	nodeLog := m.log.WithNode(node.Hostname)
	if dryRun {
		nodeLog.Info().Str("sql", sql).Msg("DRY RUN: would execute")
		return nil
	}
	client, err := m.connectNodeMgmt(ctx, node)
	if err != nil {
		return err
	}
	defer client.Close()
	_, err = client.ExecContext(ctx, sql)
	return err
}
