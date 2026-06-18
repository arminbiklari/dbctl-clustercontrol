package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	storedb "gitlab.ecoex.ir/a.biklari/dbctl/internal/store/db"
)

// Pool wraps a pgxpool connection pool.
type Pool struct {
	*pgxpool.Pool
}

// DBConfig holds PostgreSQL connection parameters.
type DBConfig struct {
	Host       string
	Port       int
	DBName     string
	User       string // direct value; takes precedence over UserEnvVar
	Password   string // direct value; takes precedence over PwdEnvVar
	UserEnvVar string
	PwdEnvVar  string
	SSLMode    string
	MaxConns   int32 // 0 → default (25)
	MinConns   int32 // 0 → default (2)
}

// DSN builds the PostgreSQL connection string. Direct User/Password fields take
// precedence; falls back to env-var indirection (UserEnvVar/PwdEnvVar) when empty.
func (c *DBConfig) DSN() (string, error) {
	user := c.User
	if user == "" {
		userVar := c.UserEnvVar
		if userVar == "" {
			userVar = "DBCTL_DB_USER"
		}
		user = os.Getenv(userVar)
		if user == "" {
			return "", fmt.Errorf("PostgreSQL user not set: set database.user in config or export %s", userVar)
		}
	}
	pwd := c.Password
	if pwd == "" {
		pwdVar := c.PwdEnvVar
		if pwdVar == "" {
			pwdVar = "DBCTL_DB_PASSWORD"
		}
		pwd = os.Getenv(pwdVar)
		if pwd == "" {
			return "", fmt.Errorf("PostgreSQL password not set: set database.password in config or export %s", pwdVar)
		}
	}

	host := c.Host
	if host == "" {
		host = "localhost"
	}
	port := c.Port
	if port == 0 {
		port = 5432
	}
	dbName := c.DBName
	if dbName == "" {
		dbName = "dbctld"
	}
	sslMode := c.SSLMode
	if sslMode == "" {
		// "prefer" negotiates TLS when the server supports it and falls back to
		// plaintext otherwise — strictly better than "disable" without breaking
		// a non-TLS bundled Postgres. Set ssl_mode: require (or verify-full) in
		// production to mandate encryption (CWE-319).
		sslMode = "prefer"
	}

	// The password is URL/DSN-escaped via single-quoting so special characters
	// cannot break the key=value DSN or inject extra parameters (CWE-116).
	return fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		host, port, dbName, escapeDSNValue(user), escapeDSNValue(pwd), sslMode,
	), nil
}

// escapeDSNValue quotes a libpq key/value DSN value when it contains characters
// that would otherwise terminate the value or the DSN.
func escapeDSNValue(v string) string {
	if v == "" {
		return "''"
	}
	if !strings.ContainsAny(v, " '\\") {
		return v
	}
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	return "'" + r.Replace(v) + "'"
}

// NewPool creates a pgxpool connection pool. maxConns/minConns bound the pool;
// pass 0 for sensible defaults (25/2).
func NewPool(ctx context.Context, dsn string, maxConns, minConns int32) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parsing PostgreSQL DSN: %w", err)
	}
	if maxConns <= 0 {
		maxConns = 25
	}
	if minConns < 0 {
		minConns = 0
	}
	if minConns == 0 {
		minConns = 2
	}
	if minConns > maxConns {
		minConns = maxConns
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = minConns

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("opening PostgreSQL pool: %w", err)
	}

	// Retry ping with backoff — PostgreSQL may still be starting (omnibus container).
	var pingErr error
	for attempt := 1; attempt <= 10; attempt++ {
		if pingErr = pool.Ping(ctx); pingErr == nil {
			break
		}
		if ctx.Err() != nil {
			break
		}
		time.Sleep(time.Duration(attempt) * 500 * time.Millisecond)
	}
	if pingErr != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging PostgreSQL: %w", pingErr)
	}
	return &Pool{pool}, nil
}

// newQueries creates a storedb.Queries bound to the pool. Centralised so that
// both NewClusterRepo and NewJobStore wire the same generated query layer.
func newQueries(pool *Pool) *storedb.Queries {
	return storedb.New(pool)
}
