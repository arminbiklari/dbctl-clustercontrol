package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx/v5" driver with database/sql
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate runs all pending database migrations using golang-migrate.
//
// A dedicated *sql.DB is opened for migrations instead of sharing the pgxpool,
// because layering database/sql on top of pgxpool via stdlib.OpenDBFromPool
// causes golang-migrate to deadlock on connection acquisition.
//
// Dirty/already-applied recovery: if a previous run was killed mid-migration,
// schema_migrations may be dirty or out of sync with the actual DB state.
// We detect those cases, mark the affected version clean, and continue until
// all migration files have been accounted for.
func Migrate(_ context.Context, pool *Pool) error {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("migrations source: %w", err)
	}

	dsn := pool.Pool.Config().ConnConfig.ConnString()

	db, err := sql.Open("pgx/v5", dsn)
	if err != nil {
		return fmt.Errorf("opening migration connection: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()

	driver, err := pgxmigrate.WithInstance(db, &pgxmigrate.Config{})
	if err != nil {
		return fmt.Errorf("migrate driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", src, "postgres", driver)
	if err != nil {
		return fmt.Errorf("migrate init: %w", err)
	}

	latest := latestMigrationVersion()

	// Run migrations, recovering from dirty/already-applied states caused by
	// processes being killed mid-run. We loop because each Force+Up cycle only
	// unblocks one version at a time.
	for {
		upErr := m.Up()
		if upErr == nil || errors.Is(upErr, migrate.ErrNoChange) {
			return nil
		}

		// Both "Dirty database" and "already exists" mean the SQL was applied
		// but schema_migrations was not updated cleanly. Force the dirty version
		// to clean and retry — no SQL is re-executed.
		if isDirtyOrAlreadyExists(upErr) {
			ver, _, verErr := m.Version()
			if verErr != nil {
				return fmt.Errorf("reading migration version: %w", verErr)
			}
			if forceErr := m.Force(int(ver)); forceErr != nil {
				return fmt.Errorf("forcing version %d clean: %w", ver, forceErr)
			}
			// If we've already cleaned up through the latest known migration,
			// all remaining Up() calls would be no-ops.
			if ver >= latest {
				return nil
			}
			continue
		}

		return fmt.Errorf("running migrations: %w", upErr)
	}
}

// SchemaReady reports whether the database is migrated to the latest embedded
// version and not in a dirty state. Used by non-migrating components (scheduler,
// analyzer) to confirm the migrating component (httpserver) has finished before
// they query application tables.
func SchemaReady(ctx context.Context, pool *Pool) (bool, error) {
	var version int64
	var dirty bool
	err := pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations LIMIT 1`).Scan(&version, &dirty)
	if err != nil {
		// Table absent (migrations not started yet) is "not ready", not a hard error.
		return false, nil
	}
	if dirty {
		return false, nil
	}
	if version < 0 {
		return false, nil
	}
	return uint(version) >= latestMigrationVersion(), nil // #nosec G115 -- migration versions are positive small integers.
}

// WaitForSchema blocks until SchemaReady returns true or ctx is cancelled. It is
// the gate for components that do not run migrations themselves: exactly one
// component (httpserver) calls Migrate; the rest wait here so they never query a
// half-migrated schema and never race the migration's advisory lock.
func WaitForSchema(ctx context.Context, pool *Pool) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		ready, err := SchemaReady(ctx, pool)
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// isDirtyOrAlreadyExists reports whether the migrate error is a recoverable
// state where SQL was applied but the tracking table wasn't updated.
func isDirtyOrAlreadyExists(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Dirty database version") ||
		strings.Contains(msg, "already exists")
}

// latestMigrationVersion reads the embedded migration files and returns the
// highest version number found. Used as a sentinel to stop dirty recovery once
// all known migrations have been accounted for.
func latestMigrationVersion() uint {
	entries, _ := fs.ReadDir(migrationsFS, "migrations")
	var max uint
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		parts := strings.SplitN(name, "_", 2)
		if len(parts) == 0 {
			continue
		}
		n, err := strconv.ParseUint(parts[0], 10, 64)
		if err == nil && uint(n) > max {
			max = uint(n)
		}
	}
	return max
}
