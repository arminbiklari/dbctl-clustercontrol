package root

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/arminbiklari/dbctl-clustercontrol/internal/cluster"
	"github.com/arminbiklari/dbctl-clustercontrol/internal/mysql/replication"
)

func replicationCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "replication",
		Short: "MySQL replication management commands",
	}
	cmd.AddCommand(replStatusCmd())
	cmd.AddCommand(replAnalyzeCmd())
	cmd.AddCommand(replChangeMasterCmd())
	return cmd
}

// ── replication status ────────────────────────────────────────────────────────

func replStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <cluster-name>",
		Short: "Show replication health for all nodes in a cluster",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			mgr, err := buildManager(args[0])
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			result, err := mgr.Inspect(ctx)
			if err != nil {
				return err
			}

			printReplicationStatus(result)
			return nil
		},
	}
}

// ── replication analyze ───────────────────────────────────────────────────────

func replAnalyzeCmd() *cobra.Command {
	var allowBackup, allowData bool
	var preferred string

	cmd := &cobra.Command{
		Use:   "analyze <cluster-name>",
		Short: "Analyze and rank replica nodes as master candidates",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			mgr, err := buildManager(args[0])
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			inspection, err := mgr.Inspect(ctx)
			if err != nil {
				return err
			}

			// Collect statuses and node flags from inspection
			c, _ := repo.Get(context.Background(), args[0])
			isBackup := map[string]bool{}
			isData := map[string]bool{}
			if c != nil {
				for _, n := range c.Nodes {
					isBackup[n.Hostname] = n.IsBackupNode
					isData[n.Hostname] = n.IsDataNode
				}
			}

			var statuses []*replication.NodeStatus
			for _, ni := range inspection.Nodes {
				if ni.Status != nil {
					statuses = append(statuses, ni.Status)
				}
			}

			opts := replication.AnalyzeOptions{
				AllowBackupNode: allowBackup,
				AllowDataNode:   allowData,
				PreferredHost:   preferred,
				GTIDWeight:      50,
				LagWeight:       10,
			}
			ranked := replication.RankCandidates(statuses, isBackup, isData, opts)
			printCandidates(ranked)
			return nil
		},
	}

	cmd.Flags().BoolVar(&allowBackup, "allow-backup-node", false, "include backup nodes in candidacy ranking")
	cmd.Flags().BoolVar(&allowData, "allow-data-node", false, "include data nodes in candidacy ranking")
	cmd.Flags().StringVar(&preferred, "prefer", "", "hostname to prefer as master candidate")
	return cmd
}

// ── replication change-master ─────────────────────────────────────────────────

func replChangeMasterCmd() *cobra.Command {
	var (
		newMaster        string
		dryRun           bool
		allowBackup      bool
		allowData        bool
		skipMasterCheck  bool
		execute          bool
		waitTimeout      int
	)

	cmd := &cobra.Command{
		Use:   "change-master <cluster-name>",
		Short: "Perform a master failover or planned switchover",
		Long: `Execute a change-master workflow for the given cluster.

By default this command runs in dry-run mode and only prints what it would do.
Pass --execute to actually perform the operation.

Emergency failover (master is down):
  dbctl replication change-master wallex_db --execute

Planned switchover (master is still running):
  dbctl replication change-master wallex_db --skip-master-check --new-master vm-at1-mariadb9112 --execute

Preview without changes:
  dbctl replication change-master wallex_db --dry-run`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			if !execute && !dryRun {
				// Default safety: if neither flag is given, run dry-run
				dryRun = true
				fmt.Println("NOTE: running in dry-run mode (pass --execute to apply changes)")
			}

			mgr, err := buildManager(args[0])
			if err != nil {
				return err
			}

			opts := cluster.ChangeMasterOptions{
				PreferredMaster:           newMaster,
				DryRun:                    dryRun || !execute,
				AllowBackupNode:           allowBackup,
				AllowDataNode:             allowData,
				SkipMasterCheck:           skipMasterCheck,
				WaitReplicaTimeoutSeconds: waitTimeout,
			}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()

			result, err := mgr.ChangeMaster(ctx, opts)
			if err != nil {
				fmt.Fprintf(os.Stderr, "\nchange-master failed: %v\n", err)
				printSteps(result)
				return err
			}

			printSteps(result)
			printChangeMasterSummary(result)
			return nil
		},
	}

	cmd.Flags().StringVar(&newMaster, "new-master", "", "hostname of the node to promote (auto-select if not specified)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "log all steps without executing SQL")
	cmd.Flags().BoolVar(&execute, "execute", false, "actually execute the change-master (default is dry-run)")
	cmd.Flags().BoolVar(&allowBackup, "allow-backup-node", false, "allow backup nodes as master candidates")
	cmd.Flags().BoolVar(&allowData, "allow-data-node", false, "allow data nodes as master candidates")
	cmd.Flags().BoolVar(&skipMasterCheck, "skip-master-check", false, "skip the check that the current master is unreachable (use for planned switchover)")
	cmd.Flags().IntVar(&waitTimeout, "wait-timeout", 30, "seconds to wait for each replica to start replication after reconfiguration")

	return cmd
}

// ── output formatters ─────────────────────────────────────────────────────────

func printReplicationStatus(result *cluster.InspectResult) {
	fmt.Printf("\nReplication Status — Cluster: %s\n\n", result.ClusterName)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NODE\tROLE\tIO\tSQL\tLAG(s)\tGTID CATCHUP\tSOURCE HOST\tERRORS")
	for _, ni := range result.Nodes {
		if ni.ConnectError != "" {
			fmt.Fprintf(w, "%s\tUNREACHABLE\t-\t-\t-\t-\t-\t-\n", ni.Node.Hostname)
			continue
		}
		s := ni.Status
		role := "replica"
		if s.IsMaster {
			role = "MASTER"
		}
		io, sqlR, lag, gtid, source, errs := "-", "-", "-", "-", "-", ""
		if rs := s.ReplicaStatus; rs != nil {
			io = rs.IORunning
			sqlR = rs.SQLRunning
			if rs.SecondsBehindSource >= 0 {
				lag = fmt.Sprintf("%d", rs.SecondsBehindSource)
			}
			gtid = fmt.Sprintf("%v", rs.GTIDCaughtUp)
			source = fmt.Sprintf("%s:%d", rs.SourceHost, rs.SourcePort)
			if rs.LastIOErrno != 0 || rs.LastSQLErrno != 0 {
				errs = fmt.Sprintf("IO:%d SQL:%d", rs.LastIOErrno, rs.LastSQLErrno)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ni.Node.Hostname, role, io, sqlR, lag, gtid, source, errs)
	}
	w.Flush()
	fmt.Println()
}

func printCandidates(ranked []*replication.CandidateScore) {
	fmt.Printf("\nMaster Candidate Analysis\n\n")
	for i, c := range ranked {
		status := "✓ eligible"
		if !c.Eligible {
			status = "✗ disqualified"
		}
		fmt.Printf("[%d] %s  score=%d  %s\n", i+1, c.NodeStatus.Hostname, c.Score, status)
		for _, r := range c.Reasons {
			fmt.Printf("      %s\n", r)
		}
		for _, d := range c.Disqualifications {
			fmt.Printf("      DISQ: %s\n", d)
		}
	}
	fmt.Println()
}

func printSteps(result *cluster.ChangeMasterResult) {
	if result == nil {
		return
	}
	fmt.Printf("\n── Workflow Steps ──\n")
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "STEP\tNAME\tTARGET\tSTATUS\tDETAIL")
	for _, s := range result.Steps {
		status := "OK"
		detail := s.Detail
		if !s.OK {
			status = "FAILED"
			if s.Err != nil {
				detail = s.Err.Error()
			}
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", s.Number, s.Name, s.Target, status, detail)
	}
	w.Flush()
	fmt.Println()
}

func printChangeMasterSummary(result *cluster.ChangeMasterResult) {
	if result == nil {
		return
	}
	dryTag := ""
	if result.DryRun {
		dryTag = " [DRY RUN]"
	}
	fmt.Printf("── Summary%s ──\n", dryTag)
	fmt.Printf("  Old master:       %s\n", result.OldMaster)
	fmt.Printf("  New master:       %s\n", result.NewMaster)
	fmt.Printf("  Replicas updated: %v\n", result.ReplicasUpdated)
	if len(result.ReplicasFailed) > 0 {
		fmt.Printf("  Replicas FAILED:  %v\n", result.ReplicasFailed)
	}
	fmt.Printf("  Duration:         %s\n\n", result.Duration.Round(time.Millisecond))
}
