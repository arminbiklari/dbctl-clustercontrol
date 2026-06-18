# dbctl Query Analytics — What Changed (Plain-Language Summary)

*Temp file for presentation. Not meant to be committed.*

---

## The picture in one line

We made dbctl's "Query Analytics" feature **accurate, fast, and able to show
trends over time** — and we fixed a bug that was reporting query counts
hundreds of millions too high.

---

## What we had (before)

- dbctl watches every MySQL server and records **how much each query, database,
  and user is doing** (counts, time, rows). This powers the **Performance
  Advisor** screen.
- It stored this in two plain database tables that were **never cleaned up
  properly** — they would have grown to ~150–200 GB and slowed down over a year.
- The screen could only show **one big total** per query/user. You could not see
  "was this query busy at 2pm or 2am?" — there was **no timeline**.
- The numbers were **wrong in several ways**:
  - The "users" tab showed counts ~40× bigger than the "database" tab.
  - The workload chart said "100% reads, 0% writes" even on write-heavy servers.
  - A lot of stored data was junk left over from restarts.

## What we did (this release)

1. **Storage is now built for time-series data.** The two big tables (and three
   others) use **TimescaleDB** — old data is auto-compressed (~10–20× smaller)
   and auto-deleted on schedule. No more bloat, no more slow cleanup.

2. **You can now see load over time.** Click any query, database, or user → a
   **trend chart** shows its activity across the day. Pick any time window.

3. **The numbers are correct now.**
   - Fixed the users-vs-database mismatch (right query types counted, system
     noise excluded).
   - Workload reads/writes now reflect real recent activity.
   - "Overflow" and "no schema" traffic is labelled, not silently dropped.

4. **It's faster and lighter.** The analyzer now checks servers in parallel and
   reuses recent results instead of re-scanning everything every 5 minutes.
   Dashboard refreshes are cached so they don't hammer the database.

5. **We caught and fixed a serious bug in production.** One bad rule was
   occasionally dumping a server's **entire lifetime query counter** (e.g.
   431 million) into a single 5-minute slot, making one user look ~140× busier
   than the whole server. Reverted it; verified live the inflation is gone
   (top value dropped from 431,000,000 to ~788,000 — real traffic).

## Proof it works (live, production)

- All 10 storage tables confirmed converted, compression + retention active.
- After the fix + a clean re-seed: per-slot counts are realistic (hundreds to a
  few hundred-thousand), matching the server's actual query rate. No more spikes.

## Where we go next

- **Database/Query tab undercount:** apps that use "prepared statements"
  (most modern apps) don't get attributed to a schema, so the database tab
  under-reports them. Next: attribute that traffic correctly.
- **Rollups (continuous aggregates):** pre-summarise data for instant
  multi-month views once retention grows beyond 30 days.
- **Restart-gap persistence:** remember counters across restarts so no 5-minute
  hole appears when dbctl restarts.
- **Transactions panel:** a dedicated view for COMMIT/SAVEPOINT/transaction
  activity (currently excluded from the load tabs on purpose).

## Status

Deployed to production (clusters scf + wallgold) as `v0.4.0-9`. Validated.
Pending: merge the feature branch to `main`.
