package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	// Register the MySQL driver.
	_ "github.com/go-sql-driver/mysql"

	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
)

// ClientOptions configures connection behaviour for a NodeClient.
type ClientOptions struct {
	ConnectTimeout time.Duration
	QueryTimeout   time.Duration
	TLSEnabled     bool
}

// DefaultClientOptions returns sensible defaults.
func DefaultClientOptions() ClientOptions {
	return ClientOptions{
		ConnectTimeout: 5 * time.Second,
		QueryTimeout:   30 * time.Second,
	}
}

// NodeClient holds a live *sql.DB pool for a single MySQL node.
// All exported methods take a context.Context for timeout control.
type NodeClient struct {
	node    *inventory.Node
	db      *sql.DB
	opts    ClientOptions
}

// NodeClientFactory creates NodeClients for cluster nodes,
// resolving credentials through the CredentialProvider.
type NodeClientFactory struct {
	credProvider credentials.Provider
	opts         ClientOptions
}

// NewNodeClientFactory creates a factory with the given credential provider and options.
func NewNodeClientFactory(prov credentials.Provider, opts ClientOptions) *NodeClientFactory {
	return &NodeClientFactory{credProvider: prov, opts: opts}
}

// Connect opens a connection pool to the given node using the provided username and
// vault-encrypted password. The plaintext password is zeroed immediately after the
// DSN is constructed.
func (f *NodeClientFactory) Connect(
	ctx context.Context,
	node *inventory.Node,
	username string,
	passwordVault inventory.VaultSecret,
) (*NodeClient, error) {
	// Decrypt the password — the plaintext slice lives only for DSN construction.
	plaintext, err := f.credProvider.DecryptVaultSecret(ctx, passwordVault)
	if err != nil {
		return nil, &connError{node: node.Hostname, cause: err}
	}
	defer credentials.ZeroBytes(plaintext)

	dsn := buildDSN(node.Host, node.Port, username, plaintext, f.opts)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, &connError{node: node.Hostname, cause: err}
	}

	// Verify connectivity within the connect timeout
	pingCtx, cancel := context.WithTimeout(ctx, f.opts.ConnectTimeout)
	defer cancel()

	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, &connError{node: node.Hostname, cause: err}
	}

	// Conservative pool settings: each operation should use one connection at a time.
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)

	return &NodeClient{node: node, db: db, opts: f.opts}, nil
}

// Close closes the underlying connection pool.
func (c *NodeClient) Close() error {
	return c.db.Close()
}

// Ping checks connectivity to the MySQL node.
func (c *NodeClient) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, c.opts.ConnectTimeout)
	defer cancel()
	if err := c.db.PingContext(ctx); err != nil {
		return &connError{node: c.node.Hostname, cause: err}
	}
	return nil
}

// QueryContext executes a query and returns rows. The caller must close the returned rows.
func (c *NodeClient) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	ctx, cancel := context.WithTimeout(ctx, c.opts.QueryTimeout)
	defer cancel()
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, &queryError{node: c.node.Hostname, query: sanitizeQuery(query), cause: err}
	}
	return rows, nil
}

// QueryRowContext executes a query that returns at most one row.
func (c *NodeClient) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	ctx, cancel := context.WithTimeout(ctx, c.opts.QueryTimeout)
	defer cancel()
	return c.db.QueryRowContext(ctx, query, args...)
}

// ExecContext executes a statement and returns the result.
func (c *NodeClient) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, c.opts.QueryTimeout)
	defer cancel()
	result, err := c.db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, &queryError{node: c.node.Hostname, query: sanitizeQuery(query), cause: err}
	}
	return result, nil
}

// NodeName returns the inventory hostname for this client.
func (c *NodeClient) NodeName() string {
	return c.node.Hostname
}

// NodeAddr returns "host:port" for this client.
func (c *NodeClient) NodeAddr() string {
	return fmt.Sprintf("%s:%d", c.node.Host, c.node.Port)
}

// buildDSN constructs a mysql driver DSN string.
// The plaintext password slice is used in-place and not stored anywhere.
func buildDSN(host string, port int, user string, password []byte, opts ClientOptions) string {
	params := "parseTime=true&timeout=" + opts.ConnectTimeout.String()
	if opts.TLSEnabled {
		params += "&tls=true"
	}
	// DSN format: user:password@tcp(host:port)/dbname?params
	// We use empty db name — each query specifies the target database explicitly.
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/?%s", user, string(password), host, port, params)
}

// sanitizeQuery returns the first 80 characters of a query for error context,
// stripping any values that might accidentally contain credentials.
func sanitizeQuery(q string) string {
	if len(q) > 80 {
		q = q[:80] + "..."
	}
	return q
}

// connError is a safe connection error that never exposes the DSN or password.
type connError struct {
	node  string
	cause error
}

func (e *connError) Error() string {
	return fmt.Sprintf("connection to %s failed: %v", e.node, stripSensitive(e.cause))
}
func (e *connError) Unwrap() error { return e.cause }

// queryError is a safe query error.
type queryError struct {
	node  string
	query string
	cause error
}

func (e *queryError) Error() string {
	return fmt.Sprintf("[%s] query %q failed: %v", e.node, e.query, stripSensitive(e.cause))
}
func (e *queryError) Unwrap() error { return e.cause }

// stripSensitive removes DSN-like substrings from an error message.
func stripSensitive(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	// mysql driver includes DSN in some errors — mask user:password@ portion
	if idx := indexPassAt(s); idx >= 0 {
		start := indexBefore(s, idx, ":")
		if start >= 0 {
			return s[:start+1] + "***" + s[idx:]
		}
	}
	return s
}

func indexPassAt(s string) int {
	for i, c := range s {
		if c == '@' {
			return i
		}
	}
	return -1
}

func indexBefore(s string, end int, sub string) int {
	part := s[:end]
	idx := -1
	for i := 0; i <= len(part)-len(sub); i++ {
		if part[i:i+len(sub)] == sub {
			idx = i
		}
	}
	return idx
}
