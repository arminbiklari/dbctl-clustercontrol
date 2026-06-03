package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// ClientOptions configures MySQL connection behaviour.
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

// NodeAddr contains the connection coordinates for a single MySQL node.
type NodeAddr struct {
	Hostname string // used for logging and error messages
	Host     string // IP address or DNS name
	Port     int    // TCP port
}

// NodeClient holds a live *sql.DB connection pool for a single MySQL node.
type NodeClient struct {
	addr NodeAddr
	db   *sql.DB
	opts ClientOptions
}

// NodeClientFactory creates NodeClient connections.
// Passwords are passed as []byte at call time — never stored in the factory.
type NodeClientFactory struct {
	opts ClientOptions
}

// NewNodeClientFactory creates a factory with the given connection options.
func NewNodeClientFactory(opts ClientOptions) *NodeClientFactory {
	return &NodeClientFactory{opts: opts}
}

// Connect opens a MySQL connection to addr using the provided plaintext password.
// The password slice is used only to build the DSN and is not retained.
// Caller MUST zero the password slice after calling.
func (f *NodeClientFactory) Connect(
	ctx context.Context,
	addr NodeAddr,
	username string,
	password []byte,
) (*NodeClient, error) {
	dsn := buildDSN(addr.Host, addr.Port, username, password, f.opts)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, &connError{node: addr.Hostname, cause: err}
	}

	pingCtx, cancel := context.WithTimeout(ctx, f.opts.ConnectTimeout)
	defer cancel()

	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, &connError{node: addr.Hostname, cause: err}
	}

	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)

	return &NodeClient{addr: addr, db: db, opts: f.opts}, nil
}

// Close closes the underlying connection pool.
func (c *NodeClient) Close() error { return c.db.Close() }

// Ping checks connectivity.
func (c *NodeClient) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, c.opts.ConnectTimeout)
	defer cancel()
	if err := c.db.PingContext(ctx); err != nil {
		return &connError{node: c.addr.Hostname, cause: err}
	}
	return nil
}

// QueryContext executes a multi-row query. Caller must close returned rows.
func (c *NodeClient) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, &queryError{node: c.addr.Hostname, query: sanitizeQuery(query), cause: err}
	}
	return rows, nil
}

// QueryRowContext executes a single-row query.
func (c *NodeClient) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return c.db.QueryRowContext(ctx, query, args...)
}

// ExecContext executes a statement with an explicit per-statement deadline.
func (c *NodeClient) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	execCtx, cancel := context.WithTimeout(ctx, c.opts.QueryTimeout)
	defer cancel()
	result, err := c.db.ExecContext(execCtx, query, args...)
	if err != nil {
		return nil, &queryError{node: c.addr.Hostname, query: sanitizeQuery(query), cause: err}
	}
	return result, nil
}

// NodeName returns the inventory hostname.
func (c *NodeClient) NodeName() string { return c.addr.Hostname }

// NodeAddr returns "host:port".
func (c *NodeClient) NodeAddr() string {
	return fmt.Sprintf("%s:%d", c.addr.Host, c.addr.Port)
}

func buildDSN(host string, port int, user string, password []byte, opts ClientOptions) string {
	params := "parseTime=true&timeout=" + opts.ConnectTimeout.String()
	if opts.TLSEnabled {
		params += "&tls=true"
	}
	// URL-encode the username and password so special characters (@ : / ? etc.)
	// cannot break DSN parsing or be used to inject extra connection parameters
	// (CWE-116). The go-sql-driver expects percent-encoded credentials.
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/?%s",
		url.QueryEscape(user), url.QueryEscape(string(password)), host, port, params)
}

func sanitizeQuery(q string) string {
	if len(q) > 80 {
		q = q[:80] + "..."
	}
	return q
}

type connError struct {
	node  string
	cause error
}

func (e *connError) Error() string {
	return fmt.Sprintf("connection to %s failed: %v", e.node, stripSensitive(e.cause))
}
func (e *connError) Unwrap() error { return e.cause }

type queryError struct {
	node  string
	query string
	cause error
}

func (e *queryError) Error() string {
	return fmt.Sprintf("[%s] query %q failed: %v", e.node, e.query, stripSensitive(e.cause))
}
func (e *queryError) Unwrap() error { return e.cause }

func stripSensitive(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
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
