package root

import (
	"context"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	mysqlclient "github.com/arminbiklari/dbctl-clustercontrol/internal/mysql"
	"github.com/arminbiklari/dbctl-clustercontrol/internal/mysql/users"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/credentials"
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

			accounts, err := users.NewManager(client).ListAccounts(ctx)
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

			grants, err := users.NewManager(client).ShowGrants(ctx, args[1], host)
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

func userCreateCmd() *cobra.Command {
	var host, privs, db, table string
	cmd := &cobra.Command{
		Use:   "create <cluster-name> <username>",
		Short: "Create a MySQL user account",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			defer cleanup()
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

			if err := users.NewManager(client).CreateUser(ctx, users.CreateUserRequest{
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
	cmd.Flags().StringVar(&host, "host", "%", "MySQL host value")
	cmd.Flags().StringVar(&privs, "priv", "", "comma-separated privileges to grant")
	cmd.Flags().StringVar(&db, "db", "*", "database to grant on")
	cmd.Flags().StringVar(&table, "table", "*", "table to grant on")
	return cmd
}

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

			if err := users.NewManager(client).DropUser(ctx, args[1], host); err != nil {
				return err
			}
			fmt.Printf("User %s@%s dropped.\n", args[1], host)
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "%", "MySQL host value")
	return cmd
}

func clusterMgmtClient(clusterName string) (*mysqlclient.NodeClient, error) {
	c, err := repo.Get(context.Background(), clusterName)
	if err != nil {
		return nil, fmt.Errorf("cluster %q: %w", clusterName, err)
	}

	mgmtUser, mgmtPwd, err := credProvider.GetManagementPassword(context.Background(), c)
	if err != nil {
		return nil, fmt.Errorf("management credential error: %w", err)
	}
	defer credentials.ZeroBytes(mgmtPwd)

	var target *struct {
		Hostname, Host string
		Port           int
	}
	for _, n := range c.Nodes {
		if target == nil || n.ProxySQLReaderWeight < target.Port {
			target = &struct {
				Hostname, Host string
				Port           int
			}{n.Hostname, n.Host, n.ProxySQLReaderWeight}
		}
	}
	if len(c.Nodes) == 0 {
		return nil, fmt.Errorf("no nodes found in cluster %q", clusterName)
	}
	node := c.Nodes[0]
	for _, n := range c.Nodes {
		if n.ProxySQLReaderWeight < node.ProxySQLReaderWeight {
			node = n
		}
	}

	opts := mysqlclient.DefaultClientOptions()
	opts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	opts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second

	factory := mysqlclient.NewNodeClientFactory(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	return factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, mgmtUser, mgmtPwd)
}
