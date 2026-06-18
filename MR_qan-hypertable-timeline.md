# feat(qan): TimescaleDB hypertables, query timeline, accuracy + scale hardening

**Source:** `feat/qan-hypertable-timeline` → **Target:** `main`

## Summary

Reworks the Query Analytics (QAN) / Performance Advisor backbone for a 1-year,
20+ cluster (~60 node) production run. Keeps the PostgreSQL + TimescaleDB stack
(verified correct for this workload) and fixes how it is used: promotes the
high-cardinality QAN tables to hypertables, adds a real query-load timeline,
corrects several metric-accuracy bugs, and parallelises/caches the read and
analyze paths. Closes a production count-inflation regression.

## What changed (by area)

### Storage — TimescaleDB
- Promote `query_digest_metrics`, `query_user_metrics`, and the three
  previously-silently-flat snapshot tables (`slow_query_snapshots`,
  `table_stat_snapshots`, `index_usage_snapshots`) to **hypertables** with
  compression + retention policies. Replaces 13M-row/day `DELETE` pruning with
  chunk-drop (no bloat/vacuum churn), adds 10–20× compression on cold chunks, and
  partition-prunes every window read.
- Migration `000020_qan_hypertable_pk` drops the bare-`id` primary keys so
  `create_hypertable` accepts the partition column.

### Query Analytics — timeline
- New `QueryTimeseries` bucketed store read + `GET /{hostname}/query-analytics/timeseries`
  handler (arbitrary from/to, auto bucket size).
- Frontend: click any query/db/user row to see a recharts load-over-time trend.
- `period_sec` now records the true elapsed window per bucket (honest under
  scheduler cadence drift) on the digest path.

### Query Analytics — accuracy
- Keep the `performance_schema` DIGEST=NULL **overflow** row under a synthetic
  `(overflow)` key instead of dropping it; relabel NULL schema as `(no schema)`.
- User/digest statement-class filter captures native-prepared traffic
  (`statement/com/Execute`) and excludes TCL/SET so all tabs rank the same
  population.
- Workload read/write split now derived from stored digest deltas, not lifetime
  cumulative `table_io_waits` (fixes the false "100% reads").

### Performance / scale
- Analyzer node loop runs via a bounded `errgroup` pool; 30-day reads cached (6h
  TTL) and the duplicate 24h slow-query read de-duplicated.
- Shared generic `TTL[V]` cache; 60s read cache on QAN handlers (shields the PG
  pool from dashboard refresh storms).
- High-fanout snapshot inserts switched to `pgx.CopyFrom`.
- Compose resource limits + first-init PostgreSQL tuning (`max_connections=200`,
  `timescaledb.max_background_workers=16`).

### Fix — production count-inflation regression
- Reverts the "emit full current value on a no-prev key when the node is already
  initialized" behaviour. `initialized` is per-node, not per-key, so a key
  reappearing with no baseline (proxysql multiplexing churns `by_user` rows;
  digests get evicted) dumped its **entire lifetime-cumulative** counter as one
  5-min bucket. Prod proof: a `query_user_metrics` bucket held
  `query_count=431,280,531`, identical to the live `statement/com/Execute`
  COUNT_STAR of `431,280,609` (112-day uptime). Now any no-prev key seeds the
  baseline and emits nothing; the negative-delta reset path (bounded) is kept.
  QAN one-shot DDL remains covered by Recommendations' cumulative snapshots.

## Commits

```
99edc44 fix(qan): revert Fix D cumulative-dump on no-prev key
fe2f0a7 chore(deploy): resource limits + PostgreSQL connection/worker tuning
22546b0 feat(qan): query-load timeline chart
d3ee730 feat(qan): timeseries endpoint + 60s read cache
b40f36d perf(analyzer): windowed workload + parallel runner + cached 30d reads
3284544 fix(qan): per-user/digest accuracy, keep digest overflow, real period_sec
f66cc52 perf(store): bulk-load table-stat/index-usage snapshots via COPY
66b7b4f feat(qan): add QueryTimeseries bucketed read
0789b33 feat(qan): promote QAN + snapshot tables to TimescaleDB hypertables
d0b1241 feat(cache): add shared TTL read cache
```

## Deploy notes (required)

1. Tag `v0.4.0-8` ran the hypertable promotion; `v0.4.0-9` carries the
   dump-regression fix. Both deployed to prod (clusters scf + wallgold).
2. **TRUNCATE `query_user_metrics, query_digest_metrics` once after the
   v0.4.0-9 binary is healthy** — clears the dump-polluted rows; the probe
   re-seeds baselines forward.

## Test plan

- `go build ./... && go vet ./... && go test ./...` — green.
- Prod-verified: hypertable promotion (10 tables), compression/retention
  attached, post-fix user-tab deltas in plausible range (max bucket 788K vs the
  prior 431M dump), magnitudes consistent with `Com_stmt_execute` ground truth.

## Known follow-up (not in this MR)

- `by_digest` (db/query tabs) undercounts native-prepared workloads (executes
  digest under NULL schema → `(no schema)`); structural by_digest-vs-by_user gap.
- Deferred: continuous-aggregate rollups, restart-gap state persistence,
  Transactions panel.
