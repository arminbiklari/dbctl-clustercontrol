package root

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/wallex/dbctl/internal/cluster"
	"github.com/wallex/dbctl/internal/inventory"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
)

func clusterCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Cluster discovery and status commands",
	}
	cmd.AddCommand(clusterListCmd())
	cmd.AddCommand(clusterStatusCmd())
	cmd.AddCommand(clusterInspectCmd())
	return cmd
}

// ── cluster list ──────────────────────────────────────────────────────────────

func clusterListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all MySQL clusters discovered from the Ansible inventory",
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			clusters, err := loadInventory()
			if err != nil {
				return err
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "CLUSTER\tINSTANCE NAME\tNODES\tREPL USER")
			for name, c := range clusters {
				fmt.Fprintf(w, "%s\t%s\t%d\t%s\n",
					name, c.InstanceName, len(c.Nodes), c.ReplicationUser)
			}
			w.Flush()
			return nil
		},
	}
}

// ── cluster status ────────────────────────────────────────────────────────────

func clusterStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <cluster-name>",
		Short: "Show per-node connectivity and replication status for a cluster",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			clusterName := args[0]
			mgr, err := buildManager(clusterName)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			result, err := mgr.Inspect(ctx)
			if err != nil {
				return fmt.Errorf("inspect failed: %w", err)
			}

			printClusterStatus(result)
			return nil
		},
	}
}

// ── cluster inspect ───────────────────────────────────────────────────────────

func clusterInspectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <cluster-name>",
		Short: "Print full topology and replication details for a cluster",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			clusterName := args[0]
			mgr, err := buildManager(clusterName)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			result, err := mgr.Inspect(ctx)
			if err != nil {
				return fmt.Errorf("inspect failed: %w", err)
			}

			printClusterInspect(result)
			return nil
		},
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func loadInventory() (inventory.ClusterMap, error) {
	loader := inventory.NewLoader(
		fmt.Sprintf("%s/%s", cfg.InventoryPath, cfg.Environment),
		cfg.MySQL.ReplicationUser,
		cfg.MySQL.Port,
	)
	clusters, err := loader.Load()
	if err != nil {
		return nil, fmt.Errorf("loading inventory: %w", err)
	}
	log.Info().Int("count", len(clusters)).Msg("clusters loaded from inventory")
	return clusters, nil
}

func buildManager(clusterName string) (*cluster.Manager, error) {
	clusters, err := loadInventory()
	if err != nil {
		return nil, err
	}

	c, ok := clusters[clusterName]
	if !ok {
		return nil, fmt.Errorf("cluster %q not found in inventory; run `dbctl cluster list` to see available clusters", clusterName)
	}

	opts := mysqlclient.DefaultClientOptions()
	opts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	opts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second
	opts.TLSEnabled = cfg.MySQL.TLSEnabled

	factory := mysqlclient.NewNodeClientFactory(credProv, opts)
	return cluster.NewManager(c, credProv, factory, log), nil
}

func printClusterStatus(result *cluster.InspectResult) {
	fmt.Printf("\nCluster: %s  (instance: %s)\n\n", result.ClusterName, result.InstanceName)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NODE\tHOST\tROLE\tIO\tSQL\tLAG(s)\tVERSION")
	for _, ni := range result.Nodes {
		if ni.ConnectErr != nil {
			fmt.Fprintf(w, "%s\t%s\tUNREACHABLE\t-\t-\t-\t-\n",
				ni.Node.Hostname, ni.Node.Host)
			continue
		}
		s := ni.Status
		role := "replica"
		if s.IsMaster {
			role = "MASTER"
		}
		ioRunning, sqlRunning := "-", "-"
		lag := "-"
		if s.ReplicaStatus != nil {
			ioRunning = s.ReplicaStatus.IORunning
			sqlRunning = s.ReplicaStatus.SQLRunning
			if s.ReplicaStatus.SecondsBehindSource >= 0 {
				lag = fmt.Sprintf("%d", s.ReplicaStatus.SecondsBehindSource)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ni.Node.Hostname, ni.Node.Host, role,
			ioRunning, sqlRunning, lag, s.ServerVersion)
	}
	w.Flush()
	fmt.Println()
}

func printClusterInspect(result *cluster.InspectResult) {
	printClusterStatus(result)

	for _, ni := range result.Nodes {
		if ni.ConnectErr != nil || ni.Status == nil {
			continue
		}
		fmt.Printf("── %s (%s) ──\n", ni.Node.Hostname, ni.Node.Host)
		fmt.Printf("   Role:         %v\n", map[bool]string{true: "MASTER", false: "replica"}[ni.Status.IsMaster])
		fmt.Printf("   Version:      %s\n", ni.Status.ServerVersion)
		fmt.Printf("   GTID mode:    %s\n", ni.Status.GTIDMode)
		fmt.Printf("   Read-only:    %v\n", ni.Status.ReadOnly)
		fmt.Printf("   Super RO:     %v\n", ni.Status.SuperReadOnly)
		if ni.Status.ReplicaStatus != nil {
			rs := ni.Status.ReplicaStatus
			fmt.Printf("   Source:       %s:%d\n", rs.SourceHost, rs.SourcePort)
			fmt.Printf("   IO running:   %s\n", rs.IORunning)
			fmt.Printf("   SQL running:  %s\n", rs.SQLRunning)
			fmt.Printf("   Lag (sec):    %d\n", rs.SecondsBehindSource)
			fmt.Printf("   GTID catchup: %v\n", rs.GTIDCaughtUp)
			fmt.Printf("   Auto pos:     %v\n", rs.AutoPosition)
			if rs.LastIOErrno != 0 {
				fmt.Printf("   IO error:     [%d] %s\n", rs.LastIOErrno, rs.LastIOError)
			}
			if rs.LastSQLErrno != 0 {
				fmt.Printf("   SQL error:    [%d] %s\n", rs.LastSQLErrno, rs.LastSQLError)
			}
		}
		if ni.Status.MasterStatus != nil {
			ms := ni.Status.MasterStatus
			fmt.Printf("   Binlog file:  %s\n", ms.File)
			fmt.Printf("   Binlog pos:   %d\n", ms.Position)
			fmt.Printf("   Master GTID:  %s\n", ms.GTIDSet)
		}
		fmt.Println()
	}
}
