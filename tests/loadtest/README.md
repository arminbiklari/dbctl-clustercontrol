# dbctl Load Testing

Validates that the API/UI stays responsive with many concurrent company users
**without** putting heavy pressure on the managed MySQL clusters.

## What this proves

The backend already decouples the dashboard from MySQL: `status`, `metrics`,
`query-analytics`, `jobs`, and `audit` are served from the PostgreSQL store
(populated by background scheduler probes). The live-MySQL endpoints (node detail,
processlist, replication, schema, slow-queries, advisor, query exec) are the ones
that can pressure the cluster.

Three hardening changes back this up:

1. **Connection-pool cache** (`internal/mysql/clientcache.go`) — live endpoints
   reuse one pooled connection set per node instead of opening a fresh pool (TCP +
   auth handshake + ping) on every request. Total MySQL connections are bounded by
   `mysql.max_open_conns`, not by request concurrency.
2. **Per-principal rate limiting** (`internal/api/middleware/security.go`) — the
   limiter keys on the authenticated username, not the source IP, so a whole office
   behind one NAT egress IP doesn't share a single bucket and get false `429`s.
3. **Tunable pool sizes** — `mysql.max_open_conns` / `database.max_conns` are now
   config, no longer hardcoded.

## Prerequisites

- Docker + Docker Compose
- [k6](https://k6.io/docs/get-started/installation/) (`brew install k6`)
- Environment (or `.env`): `DBCTL_SERVER_API_KEY`, `DBCTL_DB_PASSWORD`,
  `DBCTL_ENCRYPTION_KEY` (32-byte base64 — `openssl rand -base64 32`).

## Run it

```bash
# 1. Bring up Postgres + dbctld + nginx + throwaway MySQL primary/replica
make loadtest-up

# 2. Seed MySQL (users, schema, rows, query traffic) + register the cluster
make loadtest-seed

# 3. Run a scenario (dashboard | live_mysql | mixed)
make loadtest-run SCENARIO=dashboard
make loadtest-run SCENARIO=live_mysql LT_PEAK_VUS=100
make loadtest-run SCENARIO=mixed

# 4. Tear everything down (removes volumes)
make loadtest-down
```

Pass `-e LT_PEAK_VUS=200` style overrides via the `k6 run` command, or
`LT_PEAK_VUS=200 make loadtest-run ...`.

## Scenarios

| Scenario      | Hits                                              | Proves |
|---------------|---------------------------------------------------|--------|
| `dashboard`   | PG-backed only (status/metrics/jobs/tasks/audit)  | 100 idle users add ~zero MySQL load |
| `live_mysql`  | live endpoints (node/processlist/replication/…)   | MySQL connections stay capped under heavy concurrency |
| `mixed`       | ~70% dashboard / ~25% live / ~5% advisor          | realistic company load |

Thresholds are baked into each file: `http_req_failed`, p95 latency per endpoint
class (`pg` < 500ms, `live` < 2s), and `checks` (which include a "not 429"
assertion) > 98–99%.

## The key measurement: MySQL connection cap

While `live_mysql` runs at high VU counts, watch the managed MySQL connection
count:

```bash
make loadtest-mysql-conns   # SHOW GLOBAL STATUS LIKE 'Threads_connected'
```

- **Without the cache** (revert `NewCachingNodeClientFactory` → `NewNodeClientFactory`):
  connections climb toward hundreds as VUs increase.
- **With the cache**: connections stay bounded by `mysql.max_open_conns` per node
  (default 10), and p95 latency is far lower because there's no per-request
  handshake/ping.

Inspect PostgreSQL pool usage similarly:

```bash
docker exec -it dbctl-postgres psql -U dbctld -c \
  "SELECT count(*) FROM pg_stat_activity WHERE datname='dbctld';"
```

## Per-user rate limiting (shared NAT)

Default scenarios authenticate with the static `X-API-Key` (a single machine
principal). To prove the NAT fix, run in `login` mode as distinct users from the
one load-generator IP and confirm **zero 429s** at ≤ `rate_limit_rps` per user:

```bash
# create a few dbctl users via the Accounts UI / admin API first, then:
LT_AUTH_MODE=login LT_USERNAME=alice LT_PASSWORD=... make loadtest-run SCENARIO=dashboard
```

All distinct usernames get independent buckets even from the same IP. A single
user exceeding `rate_limit_rps` still gets limited.

## Profiling under load (pprof)

Enable pprof in the dbctld config (`server.pprof_enabled: true`, default listener
`127.0.0.1:6060`), then during a `mixed` run:

```bash
go tool pprof http://127.0.0.1:6060/debug/pprof/profile?seconds=30   # CPU
go tool pprof http://127.0.0.1:6060/debug/pprof/heap                 # heap
curl http://127.0.0.1:6060/debug/pprof/goroutine?debug=1            # goroutines
```

After the fixes, expect no hot spot in connection handshake / credential decrypt.

## In-process microbenchmarks

The per-request middleware costs are tiny relative to network/DB — confirm with:

```bash
make bench
```

Typical results: JWT verify ~1.9µs, rate-limiter check ~0.3µs, AES-GCM decrypt
~0.3µs. None of these is the bottleneck; connections are.
