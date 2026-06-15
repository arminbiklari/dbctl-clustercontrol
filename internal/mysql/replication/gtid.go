package replication

import (
	"context"
	"fmt"
	"strings"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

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
