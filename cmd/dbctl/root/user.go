package root

import (
	"context"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/users"
)

func userCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "user",
		Short: "MySQL user management commands",
	}
	cmd.AddCommand(userListCmd())
	cmd.AddCommand(userGrantsCmd())
	cmd.AddCommand(userCreateCmd())
	cmd.AddCommand(userDropCmd())
	return cmd
}

// ── user list ─────────────────────────────────────────────────────────────────

func userListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <cluster-name>",
		Short: "List all MySQL user accounts on the cluster master node",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()
			client, err := clusterMgmtClient(args[0])
			if err != nil {
				return err
			}
			defer client.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			mgr := users.NewManager(client)
			accounts, err := mgr.ListAccounts(ctx)
			if err != nil {
				return err
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "USERNAME\tHOST\tLOCKED\tPASSWORD EXPIRED")
			for _, a := range accounts {
				fmt.Fprintf(w, "%s\t%s\t%v\t%v\n", a.Username, a.Host, a.AccountLocked, a.PasswordExpired)
			}
			w.Flush()
			return nil
		},
	}
}

// ── user grants ───────────────────────────────────────────────────────────────

func userGrantsCmd() *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:   "grants <cluster-name> <username>",
		Short: "Show GRANT statements for a MySQL user",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()
			client, err := clusterMgmtClient(args[0])
			if err != nil {
				return err
			}
			defer client.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			mgr := users.NewManager(client)
			grants, err := mgr.ShowGrants(ctx, args[1], host)
			if err != nil {
				return err
			}
			for _, g := range grants {
				fmt.Println(g.GrantSQL)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "%", "MySQL host value for the user account")
	return cmd
}

// ── user create ───────────────────────────────────────────────────────────────

func userCreateCmd() *cobra.Command {
	var host, privs, db, table string

	cmd := &cobra.Command{
		Use:   "create <cluster-name> <username>",
		Short: "Create a MySQL user account",
		Long: `Create a MySQL user and optionally grant privileges.

Examples:
  dbctl user create wallex_db app_user --host "172.16.95.0/24" --password
  dbctl user create wallex_db ro_user --host "%" --priv SELECT --db exchange-wallex --table "*"`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			// Read password from stdin to avoid shell history exposure.
			fmt.Print("Enter password for new user: ")
			var password string
			fmt.Scanln(&password)
			if password == "" {
				return fmt.Errorf("password cannot be empty")
			}

			client, err := clusterMgmtClient(args[0])
			if err != nil {
				return err
			}
			defer client.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			var privSpecs []users.PrivilegeSpec
			if privs != "" {
				privSpecs = []users.PrivilegeSpec{{
					DB:         db,
					Table:      table,
					Privileges: strings.Split(privs, ","),
				}}
			}

			mgr := users.NewManager(client)
			if err := mgr.CreateUser(ctx, users.CreateUserRequest{
				Username:   args[1],
				Host:       host,
				Password:   []byte(password),
				Privileges: privSpecs,
			}); err != nil {
				return err
			}
			fmt.Printf("User %s@%s created.\n", args[1], host)
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "%", "MySQL host value (e.g. '172.16.95.0/24')")
	cmd.Flags().StringVar(&privs, "priv", "", "comma-separated privileges to grant (e.g. SELECT,INSERT)")
	cmd.Flags().StringVar(&db, "db", "*", "database to grant on")
	cmd.Flags().StringVar(&table, "table", "*", "table to grant on")
	return cmd
}

// ── user drop ─────────────────────────────────────────────────────────────────

func userDropCmd() *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:   "drop <cluster-name> <username>",
		Short: "Drop a MySQL user account",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()

			fmt.Printf("Drop user %s@%s from cluster %s? [y/N] ", args[1], host, args[0])
			var confirm string
			fmt.Scanln(&confirm)
			if strings.ToLower(confirm) != "y" {
				fmt.Println("Aborted.")
				return nil
			}

			client, err := clusterMgmtClient(args[0])
			if err != nil {
				return err
			}
			defer client.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			mgr := users.NewManager(client)
			if err := mgr.DropUser(ctx, args[1], host); err != nil {
				return err
			}
			fmt.Printf("User %s@%s dropped.\n", args[1], host)
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "%", "MySQL host value for the user account")
	return cmd
}

// ── helpers ───────────────────────────────────────────────────────────────────

// clusterMgmtClient connects to the designated writer of a cluster using the management user.
func clusterMgmtClient(clusterName string) (*mysqlclient.NodeClient, error) {
	if cfg.MySQL.ManagementUser == "" {
		return nil, fmt.Errorf("mysql.management_user is not set in config — required for user management commands")
	}
	if len(mgmtPwd) == 0 {
		return nil, fmt.Errorf("management password not set — export DBCTL_MANAGEMENT_PASSWORD")
	}

	clusters, err := loadInventory()
	if err != nil {
		return nil, err
	}
	c, ok := clusters[clusterName]
	if !ok {
		return nil, fmt.Errorf("cluster %q not found", clusterName)
	}

	var target *inventory.Node
	for _, n := range c.Nodes {
		if target == nil || n.ProxySQLReaderWeight < target.ProxySQLReaderWeight {
			target = n
		}
	}
	if target == nil {
		return nil, fmt.Errorf("no nodes found in cluster %q", clusterName)
	}

	opts := mysqlclient.DefaultClientOptions()
	opts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	opts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second

	factory := mysqlclient.NewNodeClientFactory(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	return factory.Connect(ctx, target, cfg.MySQL.ManagementUser, mgmtPwd)
}
