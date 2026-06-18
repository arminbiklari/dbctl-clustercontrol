package root

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/arminbiklari/dbctl-clustercontrol/internal/cluster"
	mysqlclient "github.com/arminbiklari/dbctl-clustercontrol/internal/mysql"
)

func clusterCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Cluster status commands",
	}
	cmd.AddCommand(clusterListCmd())
	cmd.AddCommand(clusterStatusCmd())
	cmd.AddCommand(clusterInspectCmd())
	return cmd
}

func clusterListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all MySQL clusters in the config database",
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			summaries, err := repo.List(context.Background())
			if err != nil {
				return fmt.Errorf("listing clusters: %w", err)
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "CLUSTER\tINSTANCE NAME\tNODES\tBACKEND")
			for _, s := range summaries {
				fmt.Fprintf(w, "%s\t%s\t%d\t%s\n",
					s.Name, s.InstanceName, s.NodeCount, s.CredBackend)
			}
			w.Flush()
			return nil
		},
	}
}

func clusterStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <cluster-name>",
		Short: "Show per-node connectivity and replication status",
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
				return fmt.Errorf("inspect failed: %w", err)
			}
			printClusterStatus(result)
			return nil
		},
	}
}

func clusterInspectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <cluster-name>",
		Short: "Print full topology and replication details",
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
				return fmt.Errorf("inspect failed: %w", err)
			}
			printClusterInspect(result)
			return nil
		},
	}
}

func buildManager(clusterName string) (*cluster.Manager, error) {
	c, err := repo.Get(context.Background(), clusterName)
	if err != nil {
		return nil, fmt.Errorf("cluster %q not found: %w", clusterName, err)
	}

	replUser, replPwd, err := credProvider.GetReplicationPassword(context.Background(), c)
	if err != nil {
		return nil, fmt.Errorf("credential error: %w", err)
	}

	opts := mysqlclient.DefaultClientOptions()
	opts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	opts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second
	opts.TLSEnabled = cfg.MySQL.TLSEnabled
	factory := mysqlclient.NewNodeClientFactory(opts)

	return cluster.NewManager(c, factory, replUser, replPwd, log), nil
}

func printClusterStatus(result *cluster.InspectResult) {
	fmt.Printf("\nCluster: %s  (instance: %s)\n\n", result.ClusterName, result.InstanceName)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NODE\tHOST\tROLE\tIO\tSQL\tLAG(s)\tVERSION")
	for _, ni := range result.Nodes {
		if ni.ConnectError != "" {
			fmt.Fprintf(w, "%s\t%s\tUNREACHABLE\t-\t-\t-\t-\n", ni.Node.Hostname, ni.Node.Host)
			continue
		}
		s := ni.Status
		role := "replica"
		if s.IsMaster {
			role = "MASTER"
		}
		ioRunning, sqlRunning, lagStr := "-", "-", "-"
		if s.ReplicaStatus != nil {
			ioRunning = s.ReplicaStatus.IORunning
			sqlRunning = s.ReplicaStatus.SQLRunning
			if s.ReplicaStatus.SecondsBehindSource >= 0 {
				lagStr = fmt.Sprintf("%d", s.ReplicaStatus.SecondsBehindSource)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ni.Node.Hostname, ni.Node.Host, role, ioRunning, sqlRunning, lagStr, s.ServerVersion)
	}
	w.Flush()
	fmt.Println()
}

func printClusterInspect(result *cluster.InspectResult) {
	printClusterStatus(result)
	for _, ni := range result.Nodes {
		if ni.ConnectError != "" || ni.Status == nil {
			continue
		}
		fmt.Printf("── %s (%s) ──\n", ni.Node.Hostname, ni.Node.Host)
		fmt.Printf("   Version: %s\n", ni.Status.ServerVersion)
		if ni.Status.ReplicaStatus != nil {
			rs := ni.Status.ReplicaStatus
			fmt.Printf("   Source:  %s:%d\n", rs.SourceHost, rs.SourcePort)
			fmt.Printf("   IO/SQL:  %s/%s  Lag: %ds\n", rs.IORunning, rs.SQLRunning, rs.SecondsBehindSource)
		}
		if ni.Status.MasterStatus != nil {
			ms := ni.Status.MasterStatus
			fmt.Printf("   Binlog:  %s@%d\n", ms.File, ms.Position)
		}
		fmt.Println()
	}
}
