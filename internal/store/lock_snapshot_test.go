package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestLockSnapshotJSONRoundTrip(t *testing.T) {
	t.Parallel()
	delta := int64(3)
	active := 5
	blocked := 2
	maxAge := 42

	orig := &LockSnapshot{
		ClusterName:    "prod",
		NodeHostname:   "db-primary",
		CapturedAt:     time.Now().UTC().Truncate(time.Second),
		DeadlocksDelta: &delta,
		ActiveTrx:      &active,
		BlockedTrx:     &blocked,
		MaxWaitAgeSec:  &maxAge,
		LockWaits: []LockWait{
			{
				BlockerPID:   101,
				WaiterPID:    202,
				Schema:       "mydb",
				Table:        "orders",
				LockType:     "RECORD",
				LockMode:     "X",
				BlockerQuery: "UPDATE orders SET status='pending' WHERE id=1",
				WaiterQuery:  "UPDATE orders SET status='done' WHERE id=1",
				WaitAgeSec:   15,
			},
			{
				BlockerPID:   101,
				WaiterPID:    303,
				Schema:       "mydb",
				Table:        "items",
				LockType:     "RECORD",
				LockMode:     "X,GAP",
				BlockerQuery: "SELECT * FROM items FOR UPDATE",
				WaiterQuery:  "UPDATE items SET qty=0",
				WaitAgeSec:   30,
			},
		},
	}

	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got LockSnapshot
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if got.ClusterName != orig.ClusterName {
		t.Errorf("ClusterName: got %q, want %q", got.ClusterName, orig.ClusterName)
	}
	if got.NodeHostname != orig.NodeHostname {
		t.Errorf("NodeHostname: got %q, want %q", got.NodeHostname, orig.NodeHostname)
	}
	if got.DeadlocksDelta == nil || *got.DeadlocksDelta != delta {
		t.Errorf("DeadlocksDelta: got %v, want %d", got.DeadlocksDelta, delta)
	}
	if got.ActiveTrx == nil || *got.ActiveTrx != active {
		t.Errorf("ActiveTrx: got %v, want %d", got.ActiveTrx, active)
	}
	if got.BlockedTrx == nil || *got.BlockedTrx != blocked {
		t.Errorf("BlockedTrx: got %v, want %d", got.BlockedTrx, blocked)
	}
	if got.MaxWaitAgeSec == nil || *got.MaxWaitAgeSec != maxAge {
		t.Errorf("MaxWaitAgeSec: got %v, want %d", got.MaxWaitAgeSec, maxAge)
	}
	if len(got.LockWaits) != 2 {
		t.Fatalf("LockWaits len: got %d, want 2", len(got.LockWaits))
	}

	w := got.LockWaits[0]
	if w.BlockerPID != 101 || w.WaiterPID != 202 {
		t.Errorf("LockWait[0] PIDs: got blocker=%d waiter=%d", w.BlockerPID, w.WaiterPID)
	}
	if w.Schema != "mydb" || w.Table != "orders" {
		t.Errorf("LockWait[0] table: got %q.%q", w.Schema, w.Table)
	}
	if w.LockType != "RECORD" || w.LockMode != "X" {
		t.Errorf("LockWait[0] lock: type=%q mode=%q", w.LockType, w.LockMode)
	}
	if w.WaitAgeSec != 15 {
		t.Errorf("LockWait[0] WaitAgeSec: got %d, want 15", w.WaitAgeSec)
	}
}

func TestLockSnapshotEmptyWaits(t *testing.T) {
	t.Parallel()
	orig := &LockSnapshot{
		ClusterName:  "c",
		NodeHostname: "h",
		CapturedAt:   time.Now().UTC(),
		LockWaits:    nil,
	}
	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got LockSnapshot
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.LockWaits) != 0 {
		t.Errorf("empty waits: got %v", got.LockWaits)
	}
}

func TestLockSnapshotNilPointers(t *testing.T) {
	t.Parallel()
	orig := &LockSnapshot{
		ClusterName:  "c",
		NodeHostname: "h",
		CapturedAt:   time.Now().UTC(),
		// All pointer fields nil — no deadlocks, no trx data yet
	}
	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got LockSnapshot
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.DeadlocksDelta != nil {
		t.Errorf("DeadlocksDelta should be nil")
	}
	if got.ActiveTrx != nil {
		t.Errorf("ActiveTrx should be nil")
	}
	if got.BlockedTrx != nil {
		t.Errorf("BlockedTrx should be nil")
	}
}

func TestLockWaitQueryTruncationInJSON(t *testing.T) {
	t.Parallel()
	// Verify long queries survive the JSON round-trip intact (truncation is
	// an advisor concern, not a storage concern).
	longQuery := "SELECT " + string(make([]byte, 300))
	orig := LockWait{BlockerQuery: longQuery, WaiterQuery: "short"}
	data, _ := json.Marshal(orig)
	var got LockWait
	json.Unmarshal(data, &got)
	if got.BlockerQuery != longQuery {
		t.Errorf("long query not preserved in JSON round-trip (len %d → %d)", len(longQuery), len(got.BlockerQuery))
	}
}
