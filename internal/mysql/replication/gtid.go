package replication

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// isMariaDB reports whether the connected server is MariaDB (vs MySQL/Percona).
// MariaDB embeds "MariaDB" in its version string.
func isMariaDB(ctx context.Context, client *mysqlclient.NodeClient) bool {
	var v string
	if err := client.QueryRowContext(ctx, `SELECT VERSION()`).Scan(&v); err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(v), "mariadb")
}

// sanitizeGTIDSet strips newlines, carriage returns, tabs, and spaces from a GTID
// set string. SHOW MASTER STATUS and @@global.gtid_executed render multi-UUID sets
// across multiple lines (e.g. "uuid1:1-5,\nuuid2:1-9"); the embedded whitespace makes
// WAIT_FOR_EXECUTED_GTID_SET return NULL (invalid set), which the caller would
// otherwise misread as a timeout. Collapsing to "uuid1:1-5,uuid2:1-9" is valid input.
func sanitizeGTIDSet(s string) string {
	return strings.NewReplacer("\n", "", "\r", "", "\t", "", " ", "").Replace(strings.TrimSpace(s))
}

// WaitForReplicaCatchUp blocks until the candidate replica has applied every
// transaction the master had committed at call time, or until the timeout elapses.
//
// The GTID wait primitive differs by flavor:
//   - MariaDB: master position is @@gtid_binlog_pos; replica waits with
//     MASTER_GTID_WAIT(pos, secs) which returns 0 (already caught up), >0 (waited
//     and caught up), or -1 (timed out).
//   - MySQL/Percona: master position is @@global.gtid_executed; replica waits with
//     WAIT_FOR_EXECUTED_GTID_SET(set, secs) which returns 0 (success), 1 (timeout),
//     or NULL (invalid set / gtid_mode off).
//
// WAIT_FOR_EXECUTED_GTID_SET does not exist on MariaDB, which is why a flavor split
// is required — calling it on MariaDB errors out and looks like an instant timeout.
func WaitForReplicaCatchUp(ctx context.Context, masterClient, candidateClient *mysqlclient.NodeClient, timeout time.Duration) error {
	secs := int(timeout.Seconds())
	if secs <= 0 {
		secs = 30
	}

	if isMariaDB(ctx, masterClient) {
		var gtid string
		if err := masterClient.QueryRowContext(ctx, `SELECT @@gtid_binlog_pos`).Scan(&gtid); err != nil {
			return fmt.Errorf("read master @@gtid_binlog_pos: %w", err)
		}
		gtid = sanitizeGTIDSet(gtid)
		if gtid == "" {
			return nil // master has no binlog GTID position — nothing to wait for
		}
		var res sql.NullInt64
		if err := candidateClient.QueryRowContext(ctx, `SELECT MASTER_GTID_WAIT(?, ?)`, gtid, secs).Scan(&res); err != nil {
			return fmt.Errorf("MASTER_GTID_WAIT(%s): %w", gtid, err)
		}
		if !res.Valid || res.Int64 < 0 {
			return fmt.Errorf("replica did not catch up to %s within %ds (MASTER_GTID_WAIT timed out)", gtid, secs)
		}
		return nil
	}

	// MySQL / Percona path.
	var gtid string
	if err := masterClient.QueryRowContext(ctx, `SELECT @@global.gtid_executed`).Scan(&gtid); err != nil {
		return fmt.Errorf("read master @@global.gtid_executed: %w", err)
	}
	gtid = sanitizeGTIDSet(gtid)
	if gtid == "" {
		return nil
	}

	// Fast path: if the candidate already contains the master's set, skip the wait.
	var gap sql.NullString
	if err := candidateClient.QueryRowContext(ctx,
		`SELECT GTID_SUBTRACT(?, @@global.gtid_executed)`, gtid).Scan(&gap); err == nil && gap.Valid && gap.String == "" {
		return nil
	}

	var res sql.NullInt64
	if err := candidateClient.QueryRowContext(ctx, `SELECT WAIT_FOR_EXECUTED_GTID_SET(?, ?)`, gtid, secs).Scan(&res); err != nil {
		return fmt.Errorf("WAIT_FOR_EXECUTED_GTID_SET(%s): %w", gtid, err)
	}
	if !res.Valid {
		// NULL — invalid GTID set or gtid_mode not ON. Surface it instead of looping.
		return fmt.Errorf("WAIT_FOR_EXECUTED_GTID_SET returned NULL for %s — verify gtid_mode=ON and the GTID set is valid", gtid)
	}
	if res.Int64 != 0 {
		// Timed out — report the exact transactions still missing for diagnostics.
		missing := ""
		var g sql.NullString
		if err := candidateClient.QueryRowContext(ctx,
			`SELECT GTID_SUBTRACT(?, @@global.gtid_executed)`, gtid).Scan(&g); err == nil && g.Valid {
			missing = sanitizeGTIDSet(g.String)
		}
		if missing != "" {
			return fmt.Errorf("replica did not catch up within %ds — missing GTIDs: %s", secs, missing)
		}
		return fmt.Errorf("replica did not catch up to %s within %ds", gtid, secs)
	}
	return nil
}

// ComputeGTIDGap executes GTID_SUBTRACT(masterGTID, replicaGTID) on conn and
// returns the GTID set that is present on the master but missing from the replica.
// An empty string means no gap — the replica is fully caught up.
func ComputeGTIDGap(ctx context.Context, client *mysqlclient.NodeClient, masterGTID, replicaGTID string) (string, error) {
	if masterGTID == "" {
		return "", nil
	}
	var gap string
	err := client.QueryRowContext(ctx, `SELECT GTID_SUBTRACT(?, ?)`, masterGTID, replicaGTID).Scan(&gap)
	if err != nil {
		return "", fmt.Errorf("GTID_SUBTRACT: %w", err)
	}
	return gap, nil
}

// LocalGap returns any transactions that the replica has received (relay log) but
// not yet applied (executed). This uses data already in memory from a prior Inspect
// call — no additional SQL round-trip needed.
// An empty string means no local gap.
func LocalGap(retrieved, executed string) string {
	if retrieved == "" || retrieved == executed {
		return ""
	}
	return fmt.Sprintf("retrieved=%s executed=%s", retrieved, executed)
}

// InjectEmptyGTIDs applies SET GTID_NEXT; BEGIN; COMMIT for each transaction
// listed in gapGTIDs (a comma-separated list of GTID ranges, e.g. "uuid:5,uuid:7-9").
// This marks the missing transactions as executed without replaying their data —
// the caller must understand that this path implies data loss and confirm externally.
func InjectEmptyGTIDs(ctx context.Context, client *mysqlclient.NodeClient, gapGTIDs string) error {
	ranges := strings.Split(gapGTIDs, ",")
	for _, r := range ranges {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		// Each range is either "uuid:N" or "uuid:N-M".
		uuidAndSeq := strings.SplitN(r, ":", 2)
		if len(uuidAndSeq) != 2 {
			return fmt.Errorf("malformed GTID range %q", r)
		}
		serverUUID := uuidAndSeq[0]
		seqPart := uuidAndSeq[1]

		var start, end int64
		if _, err := fmt.Sscanf(seqPart, "%d-%d", &start, &end); err != nil {
			// Single transaction "uuid:N"
			if _, err2 := fmt.Sscanf(seqPart, "%d", &start); err2 != nil {
				return fmt.Errorf("malformed GTID sequence %q: %w", seqPart, err2)
			}
			end = start
		}

		for txn := start; txn <= end; txn++ {
			gtidNext := fmt.Sprintf("%s:%d", serverUUID, txn)
			sqls := []string{
				fmt.Sprintf("SET GTID_NEXT='%s'", gtidNext),
				"BEGIN",
				"COMMIT",
			}
			for _, sql := range sqls {
				if _, err := client.ExecContext(ctx, sql); err != nil {
					client.ExecContext(ctx, "SET GTID_NEXT='AUTOMATIC'") //nolint:errcheck
					return fmt.Errorf("inject empty GTID %s: %w", gtidNext, err)
				}
			}
		}
	}
	_, err := client.ExecContext(ctx, "SET GTID_NEXT='AUTOMATIC'")
	return err
}
