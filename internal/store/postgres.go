package store

import (
	"context"
	"fmt"
	"os"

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
	UserEnvVar string
	PwdEnvVar  string
	SSLMode    string
}

// DSN builds the PostgreSQL connection string, reading credentials from env.
func (c *DBConfig) DSN() (string, error) {
	userVar := c.UserEnvVar
	if userVar == "" {
		userVar = "DBCTL_DB_USER"
	}
	pwdVar := c.PwdEnvVar
	if pwdVar == "" {
		pwdVar = "DBCTL_DB_PASSWORD"
	}

	user := os.Getenv(userVar)
	if user == "" {
		return "", fmt.Errorf("PostgreSQL user not set: env var %q is empty", userVar)
	}
	pwd := os.Getenv(pwdVar)
	if pwd == "" {
		return "", fmt.Errorf("PostgreSQL password not set: env var %q is empty", pwdVar)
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
		sslMode = "disable"
	}

	return fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		host, port, dbName, user, pwd, sslMode,
	), nil
}

// NewPool creates a pgxpool connection pool.
func NewPool(ctx context.Context, dsn string) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parsing PostgreSQL DSN: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("opening PostgreSQL pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging PostgreSQL: %w", err)
	}
	return &Pool{pool}, nil
}

// newQueries creates a storedb.Queries bound to the pool. Centralised so that
// both NewClusterRepo and NewJobStore wire the same generated query layer.
func newQueries(pool *Pool) *storedb.Queries {
	return storedb.New(pool)
}
