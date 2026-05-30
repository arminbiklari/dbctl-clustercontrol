package store

import (
	"context"
	_ "embed"
	"fmt"
)

//go:embed schema.sql
var schemaDDL string

// Migrate executes the embedded schema DDL against the connected database.
// All statements are idempotent — safe to run on every startup.
func Migrate(ctx context.Context, pool *Pool) error {
	if _, err := pool.Exec(ctx, schemaDDL); err != nil {
		return fmt.Errorf("running schema migration: %w", err)
	}
	return nil
}
