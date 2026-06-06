package domain

import "errors"

// Sentinel errors used at package boundaries. Infrastructure packages (store,
// mysql) wrap their native errors with these so callers stay agnostic of pgx,
// database/sql, or any other driver.
var (
	ErrNotFound     = errors.New("not found")
	ErrUnauthorized = errors.New("unauthorized")
	ErrConflict     = errors.New("conflict")
	ErrInvalidInput = errors.New("invalid input")
	ErrForbidden    = errors.New("forbidden")
)
