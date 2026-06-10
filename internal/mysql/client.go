package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// ClientOptions configures MySQL connection behaviour.
type ClientOptions struct {
	ConnectTimeout time.Duration
	QueryTimeout   time.Duration
	TLSEnabled     bool

	// Per-node pool bounds. Zero values fall back to the defaults applied in
	// Connect (10 / 5 / 5m / 90s).
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// DefaultClientOptions returns sensible defaults.
func DefaultClientOptions() ClientOptions {
	return ClientOptions{
		ConnectTimeout:  5 * time.Second,
		QueryTimeout:    30 * time.Second,
		MaxOpenConns:    10,
		MaxIdleConns:    5,
		ConnMaxLifetime: 5 * time.Minute,
		ConnMaxIdleTime: 90 * time.Second,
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

	// cached marks a client owned by a CachingNodeClientFactory. Its Close() is a
	// no-op so callers can keep their `defer client.Close()` while the underlying
	// pool is reused across requests and closed only by the factory.
	cached bool
}

// NodeClientFactory creates NodeClient connections.
// Passwords are passed as []byte at call time — never stored in the factory.
//
// When created via NewCachingNodeClientFactory it keeps a pool of live clients
// keyed by host:port|username and reuses them across requests, so concurrent API
// load does not open a fresh connection pool (TCP + auth handshake + ping) per
// request. The plain NewNodeClientFactory opens and returns a fresh client every
// call (used by short-lived CLI commands).
type NodeClientFactory struct {
	opts ClientOptions

	// caching state — nil/zero when caching is disabled.
	mu     sync.Mutex
	cache  map[string]*cacheEntry
	cached bool
	stop   chan struct{}
}

// NewNodeClientFactory creates a non-caching factory: every Connect opens a fresh
// pool and the caller is responsible for Close-ing it.
func NewNodeClientFactory(opts ClientOptions) *NodeClientFactory {
	return &NodeClientFactory{opts: opts}
}

// Connect returns a MySQL client for addr authenticated as username.
//
// Non-caching factory: opens a fresh pool (caller must Close).
// Caching factory: returns a shared, health-checked client whose Close() is a
// no-op; the pool is reused until idle-evicted or the factory is closed.
//
// The password slice is used only to build the DSN and is not retained beyond the
// lifetime of the underlying pool's DSN. Caller MUST zero the password slice after
// calling.
func (f *NodeClientFactory) Connect(
	ctx context.Context,
	addr NodeAddr,
	username string,
	password []byte,
) (*NodeClient, error) {
	if f.cached {
		return f.connectCached(ctx, addr, username, password)
	}
	return f.dial(ctx, addr, username, password)
}

// dial opens a brand-new *sql.DB pool and verifies connectivity.
func (f *NodeClientFactory) dial(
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

	maxOpen := f.opts.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 10
	}
	maxIdle := f.opts.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = 5
	}
	if maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	connLife := f.opts.ConnMaxLifetime
	if connLife <= 0 {
		connLife = 5 * time.Minute
	}
	idleTime := f.opts.ConnMaxIdleTime
	if idleTime <= 0 {
		idleTime = 90 * time.Second
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(connLife)
	db.SetConnMaxIdleTime(idleTime)

	return &NodeClient{addr: addr, db: db, opts: f.opts}, nil
}

// Close closes the underlying connection pool. For a cached client this is a
// no-op — the owning CachingNodeClientFactory owns the pool lifetime.
func (c *NodeClient) Close() error {
	if c.cached {
		return nil
	}
	return c.db.Close()
}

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
