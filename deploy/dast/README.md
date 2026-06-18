# DAST scanning

Two complementary DAST jobs in `.gitlab-ci.yml`.

## `dast` — prod, safe, active (Tier 1)

Browser-based scan of production (`https://dbctl.wallex.dev`) on version tags.
Authenticates as the dedicated **viewer** `dast_scan` account (see
[`../../docs/DAST_SETUP.md`](../../docs/DAST_SETUP.md)). `DAST_FULL_SCAN: "true"`
runs active checks (SQLi, XSS, command injection, path traversal, …).

Because `dast_scan` is a `viewer`, RBAC (`internal/api/middleware/rbac.go`) returns
403 on every mutating endpoint **before** MySQL is touched — so active fuzzing
cannot change prod state. The trade-off: viewer can't reach the dba/admin half of
the app, and (by choice) has no prod cluster assigned, so this scan stays shallow.
Deep coverage comes from `dast:full`.

## `dast:full` — disposable stack, full coverage (Tier 2)

Manual, `allow_failure`, never blocks a pipeline. Spins up the throwaway stack
(`docker-compose.yml` + `docker-compose.loadtest.yml`: omnibus + throwaway MariaDB
primary/replica), seeds it, and runs a full active scan **as admin** against every
endpoint — including destructive ones (failover, `KILL`, `DROP USER`, `SET GLOBAL`).
Safe only because the MySQL is disposable ("never point this at real data").

Flow:
1. `docker compose ... up -d` — omnibus on `:8080`, MariaDB as `mysql-primary` /
   `mysql-replica` (root / `LT_MYSQL_ROOT_PASSWORD`).
2. `dast/seed.sh` — reads the bootstrap admin one-time password from the container
   logs, clears `must_change_password` via the self-service change-password flow,
   then registers a cluster + store credentials pointing at the throwaway MariaDB.
   It prints the chosen admin password on its last stdout line.
3. The GitLab DAST browserker image (`$SECURE_ANALYZERS_PREFIX/dast`) runs on the
   compose network targeting `http://dbctld:8080`, full scan, no excludes except
   `/auth/logout` and `/change-password`.
4. `docker compose ... down -v` always.

Artifacts: `gl-dast-report.json`, `gl-dast-scan.log`.

`DBCTL_IMAGE` defaults to `$CI_REGISTRY_IMAGE:latest` (the last image published on
main/tag). Override it to scan a specific build.

### Local dry-run

```sh
cd deploy
export DBCTL_IMAGE=dbctld-omnibus:latest          # a locally built omnibus image
docker compose -f docker-compose.yml -f docker-compose.loadtest.yml up -d
ADMIN_PASS="$(sh dast/seed.sh)"                    # seeds + prints admin password
echo "admin password: $ADMIN_PASS"
# browse http://localhost:8080 and log in as admin to confirm the cluster renders,
# or point a local browserker at http://localhost:8080.
docker compose -f docker-compose.yml -f docker-compose.loadtest.yml down -v
```
