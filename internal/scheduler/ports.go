package scheduler

// This file formally documents the SCHEDULER component boundary:
// what external systems the scheduler subprocess depends on.
//
// The Repo interface (defined below) is a consumer-defined, narrow
// contract — the scheduler declares what it needs; the infrastructure
// (store.pgClusterRepo) satisfies it implicitly via Go duck typing.
//
// RunNode signatures in the probe files still reference *store.Node for
// compatibility; those will be migrated to *domain.Node in a follow-up
// pass once the service layer (internal/service/) is introduced.
//
// The scheduler subprocess imports:
//   - pkg/core/credentials  (credential provider)
//   - pkg/core/logger       (structured logging)
//   - internal/mysql        (MySQL client factory)
//   - internal/store        (satisfies Repo + probe-level interfaces)
//
// The scheduler subprocess does NOT import:
//   - internal/api          (no HTTP exposure)
//   - internal/auth         (no authentication concern)
