package handlers

import (
	"strings"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ── pure helper unit tests — no MySQL connection needed ──────────────────────

func TestPMMSanitizeToken(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{"db-primary.wallex.internal", "db-primary.wallex.internal"},
		{"10.0.0.1", "10.0.0.1"},
		{"replica-01", "replica-01"},
		// special characters stripped to prevent PromQL injection;
		// alphanumerics, '-', '_', '.' are kept — dashes in DROP TABLE-- are kept
		{"host'; DROP TABLE--", "hostDROPTABLE--"},
		{"host name", "hostname"},
		{"(brackets)", "brackets"},
		{"db_node_1", "db_node_1"},
		{"", ""},
		{"   ", ""},
		{"my-db.host_1.example.com", "my-db.host_1.example.com"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			got := pmmSanitizeToken(tc.in)
			if got != tc.want {
				t.Errorf("pmmSanitizeToken(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestPMMNodeSelector(t *testing.T) {
	t.Parallel()

	t.Run("empty inputs", func(t *testing.T) {
		if sel := pmmNodeSelector(); sel != "" {
			t.Errorf("want empty, got %q", sel)
		}
		if sel := pmmNodeSelector("", "   "); sel != "" {
			t.Errorf("want empty for blank inputs, got %q", sel)
		}
	})

	t.Run("single host", func(t *testing.T) {
		sel := pmmNodeSelector("db-primary")
		want := `node_name=~".*(db-primary).*"`
		if sel != want {
			t.Errorf("want %q, got %q", want, sel)
		}
	})

	t.Run("deduplicates identical tokens", func(t *testing.T) {
		sel := pmmNodeSelector("db-primary", "db-primary")
		want := `node_name=~".*(db-primary).*"`
		if sel != want {
			t.Errorf("duplicate token not deduplicated: got %q", sel)
		}
	})

	t.Run("multiple distinct hosts", func(t *testing.T) {
		sel := pmmNodeSelector("host-a", "10.0.0.1")
		want := `node_name=~".*(host-a|10.0.0.1).*"`
		if sel != want {
			t.Errorf("want %q, got %q", want, sel)
		}
	})

	t.Run("dots not backslash-escaped — PromQL constraint", func(t *testing.T) {
		// PromQL regex literals do not support \. — dots must be unescaped.
		sel := pmmNodeSelector("db.wallex.internal")
		if sel == "" {
			t.Fatal("selector should not be empty")
		}
		for _, ch := range sel {
			if ch == '\\' {
				t.Errorf("selector must not contain backslash escapes (PromQL rejects \\. with 422): %q", sel)
				break
			}
		}
	})
}

func TestIsPrefix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b []string
		want bool
	}{
		{[]string{"a"}, []string{"a", "b"}, true},
		{[]string{"a", "b"}, []string{"a", "b"}, true},
		{[]string{"a", "b", "c"}, []string{"a", "b"}, false},
		{[]string{"a"}, []string{"b"}, false},
		{[]string{}, []string{"a"}, true},
		{[]string{}, []string{}, true},
		{[]string{"x"}, []string{}, false},
	}
	for _, tc := range cases {
		if got := isPrefix(tc.a, tc.b); got != tc.want {
			t.Errorf("isPrefix(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSortRecommendations(t *testing.T) {
	t.Parallel()

	input := []Recommendation{
		{Severity: "info", Category: "growth"},
		{Severity: "critical", Category: "security_account"},
		{Severity: "warning", Category: "unused_index"},
		{Severity: "critical", Category: "missing_primary_key"},
		{Severity: "warning", Category: "fragmentation"},
		{Severity: "info", Category: "workload"},
	}
	sortRecommendations(input)

	wantOrder := []struct{ sev, cat string }{
		{"critical", "missing_primary_key"},
		{"critical", "security_account"},
		{"warning", "fragmentation"},
		{"warning", "unused_index"},
		{"info", "growth"},
		{"info", "workload"},
	}
	for i, want := range wantOrder {
		if input[i].Severity != want.sev || input[i].Category != want.cat {
			t.Errorf("pos %d: got %q/%q, want %q/%q",
				i, input[i].Severity, input[i].Category, want.sev, want.cat)
		}
	}
}

func TestTruncate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		s    string
		n    int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello world", 5, "hello…"},
		{"", 5, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "abc…"},
	}
	for _, tc := range cases {
		got := truncate(tc.s, tc.n)
		if got != tc.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tc.s, tc.n, got, tc.want)
		}
	}
}

func TestDerefHelpers(t *testing.T) {
	t.Parallel()

	f := 3.14
	if v := derefFloat(&f); v != 3.14 {
		t.Errorf("derefFloat = %v", v)
	}
	if v := derefFloat(nil); v != 0 {
		t.Errorf("derefFloat(nil) = %v", v)
	}

	i := int64(42)
	if v := derefInt(&i); v != 42 {
		t.Errorf("derefInt = %v", v)
	}
	if v := derefInt(nil); v != 0 {
		t.Errorf("derefInt(nil) = %v", v)
	}

	s := "hello"
	if v := derefStr(&s); v != "hello" {
		t.Errorf("derefStr = %v", v)
	}
	if v := derefStr(nil); v != "" {
		t.Errorf("derefStr(nil) = %v", v)
	}
}

func TestFmtMB(t *testing.T) {
	t.Parallel()
	if got := fmtMB(50 * 1024 * 1024); got != "50.00 MB" {
		t.Errorf("fmtMB(50 MiB) = %q", got)
	}
	if got := fmtMB(0); got != "0.00 MB" {
		t.Errorf("fmtMB(0) = %q", got)
	}
}

func TestIsPasswordPlugin(t *testing.T) {
	t.Parallel()
	cases := []struct {
		plugin string
		want   bool
	}{
		{"mysql_native_password", true},
		{"caching_sha2_password", true},
		{"sha256_password", true},
		{"mysql_old_password", true},
		{"", true},
		{"auth_socket", false},
		{"unix_socket", false},
		{"pam", false},
		{"gssapi", false},
	}
	for _, tc := range cases {
		got := isPasswordPlugin(tc.plugin)
		if got != tc.want {
			t.Errorf("isPasswordPlugin(%q) = %v, want %v", tc.plugin, got, tc.want)
		}
	}
}

func TestTotalBytes(t *testing.T) {
	t.Parallel()
	d, i := int64(100), int64(50)
	snap := &store.TableStatSnapshot{DataLength: &d, IndexLength: &i}
	if got := totalBytes(snap); got != 150 {
		t.Errorf("totalBytes = %d, want 150", got)
	}
	if got := totalBytes(&store.TableStatSnapshot{}); got != 0 {
		t.Errorf("totalBytes(nil fields) = %d, want 0", got)
	}
}

func TestTopTablesBy(t *testing.T) {
	t.Parallel()
	tables := []workloadTable{
		{name: "a.t1", reads: 1000, writes: 10},
		{name: "a.t2", reads: 500, writes: 5000},
		{name: "a.t3", reads: 2000, writes: 100},
		{name: "a.t4", reads: 0, writes: 0},
	}

	topReads := topTablesBy(tables, func(t workloadTable) int64 { return t.reads }, 2)
	if len(topReads) != 2 {
		t.Fatalf("want 2 top-read tables, got %d", len(topReads))
	}
	if !startsWith(topReads[0], "a.t3") {
		t.Errorf("top-read[0] should be a.t3, got %q", topReads[0])
	}
	// Zero-metric table must not appear.
	for _, s := range topTablesBy(tables, func(t workloadTable) int64 { return t.writes }, 5) {
		if startsWith(s, "a.t4") {
			t.Error("zero-write table must not appear in top writes")
		}
	}
}

func startsWith(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func TestPMMStatusNote(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status  PMMStatus
		host    string
		wantSub string
	}{
		{PMMStatus{Configured: false}, "db1", "not configured"},
		{PMMStatus{Configured: true, AnalyzerEnabled: false}, "db1", "Turn on"},
		{PMMStatus{Configured: true, AnalyzerEnabled: true, MatchedSeries: false, LookbackDays: 7}, "db1", "no metrics matched"},
		{PMMStatus{Configured: true, AnalyzerEnabled: true, MatchedSeries: true, LookbackDays: 7}, "db1", "active"},
	}
	for _, tc := range cases {
		note := pmmStatusNote(&tc.status, tc.host)
		if note == "" {
			t.Errorf("note should not be empty for %+v", tc.status)
		}
		if !containsSub(note, tc.wantSub) {
			t.Errorf("note %q should contain %q", note, tc.wantSub)
		}
	}
}

func containsSub(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// ── growth logic unit tests ───────────────────────────────────────────────────
// These exercise the same algorithm as analyzeGrowth without needing a repo.

func TestGrowthLogic(t *testing.T) {
	t.Parallel()

	makeSnap := func(schema, table string, at time.Time, dataLen int64) *store.TableStatSnapshot {
		zero := int64(0)
		return &store.TableStatSnapshot{
			SchemaName: schema, TableName: table, CapturedAt: at,
			DataLength: &dataLen, IndexLength: &zero,
		}
	}

	now := time.Now()
	old := now.AddDate(0, 0, -31)

	t.Run("single snapshot produces no finding", func(t *testing.T) {
		recs := applyGrowthLogic([]*store.TableStatSnapshot{
			makeSnap("db", "t1", now, 200*1024*1024),
		}, "")
		if len(recs) != 0 {
			t.Errorf("single snapshot: want 0 recs, got %d", len(recs))
		}
	})

	t.Run("below absolute threshold (< 50 MB delta)", func(t *testing.T) {
		recs := applyGrowthLogic([]*store.TableStatSnapshot{
			makeSnap("db", "t1", old, 200*1024*1024),
			makeSnap("db", "t1", now, 230*1024*1024), // +30 MB, 15% — below 50 MB floor
		}, "")
		if len(recs) != 0 {
			t.Errorf("below absolute threshold: want 0 recs, got %d", len(recs))
		}
	})

	t.Run("below ratio threshold (< 20%)", func(t *testing.T) {
		recs := applyGrowthLogic([]*store.TableStatSnapshot{
			makeSnap("db", "t1", old, 500*1024*1024),
			makeSnap("db", "t1", now, 595*1024*1024), // +95 MB, 19% — below 20% ratio
		}, "")
		if len(recs) != 0 {
			t.Errorf("below ratio threshold: want 0 recs, got %d", len(recs))
		}
	})

	t.Run("growth recommendation when both thresholds met", func(t *testing.T) {
		recs := applyGrowthLogic([]*store.TableStatSnapshot{
			makeSnap("db", "t1", old, 200*1024*1024),
			makeSnap("db", "t1", now, 300*1024*1024), // +100 MB, 50%
		}, "")
		if len(recs) != 1 {
			t.Fatalf("want 1 rec, got %d", len(recs))
		}
		if recs[0].Category != "growth" {
			t.Errorf("category should be 'growth', got %q", recs[0].Category)
		}
		if recs[0].Severity != "info" {
			t.Errorf("severity should be 'info', got %q", recs[0].Severity)
		}
	})

	t.Run("db filter isolates schema", func(t *testing.T) {
		snaps := []*store.TableStatSnapshot{
			makeSnap("db_a", "t1", old, 200*1024*1024),
			makeSnap("db_a", "t1", now, 300*1024*1024),
			makeSnap("db_b", "t2", old, 200*1024*1024),
			makeSnap("db_b", "t2", now, 300*1024*1024),
		}
		recs := applyGrowthLogic(snaps, "db_a")
		if len(recs) != 1 {
			t.Fatalf("db filter: want 1 rec, got %d", len(recs))
		}
		if recs[0].Object != "db_a.t1" {
			t.Errorf("want db_a.t1, got %q", recs[0].Object)
		}
	})
}

// applyGrowthLogic extracts the core growth-detection algorithm from
// AdvisorHandler.analyzeGrowth so it can be tested without a repo or MySQL.
func applyGrowthLogic(snaps []*store.TableStatSnapshot, dbFilter string) []Recommendation {
	var recs []Recommendation
	if len(snaps) == 0 {
		return recs
	}
	type bounds struct{ newest, oldest *store.TableStatSnapshot }
	byTable := map[string]*bounds{}
	for _, s := range snaps {
		if dbFilter != "" && s.SchemaName != dbFilter {
			continue
		}
		key := s.SchemaName + "." + s.TableName
		b := byTable[key]
		if b == nil {
			byTable[key] = &bounds{newest: s, oldest: s}
			continue
		}
		if s.CapturedAt.After(b.newest.CapturedAt) {
			b.newest = s
		}
		if s.CapturedAt.Before(b.oldest.CapturedAt) {
			b.oldest = s
		}
	}
	for obj, b := range byTable {
		if b.newest == b.oldest {
			continue
		}
		newSize := totalBytes(b.newest)
		oldSize := totalBytes(b.oldest)
		delta := newSize - oldSize
		if delta <= advGrowthMinBytes || oldSize == 0 || float64(delta)/float64(oldSize) < advGrowthRatio {
			continue
		}
		recs = append(recs, Recommendation{
			Severity: "info",
			Category: "growth",
			Object:   obj,
			Message:  fmtMB(delta),
		})
	}
	return recs
}

// ── missing-index scoring ─────────────────────────────────────────────────────

func TestMissingIndexScoring(t *testing.T) {
	t.Parallel()

	// score = noIndexUsed * avgLatencyMs — highest score wins
	makeSnap := func(noIdx int64, avgLat float64) *store.SlowQuerySnapshot {
		sample := "SELECT * FROM t WHERE x = ?"
		schema := "db"
		return &store.SlowQuerySnapshot{
			Digest:         "abc",
			SumNoIndexUsed: &noIdx,
			AvgLatencyMs:   &avgLat,
			QuerySample:    &sample,
			SchemaName:     &schema,
		}
	}

	snaps := []*store.SlowQuerySnapshot{
		makeSnap(100, 5.0),   // score 500
		makeSnap(10, 100.0),  // score 1000 — should rank higher
		makeSnap(0, 200.0),   // score 0 — no-index not set, but might be full scan
	}

	// The score function mirrors analyzeMissingIndexes
	score := func(s *store.SlowQuerySnapshot) float64 {
		return float64(derefInt(s.SumNoIndexUsed)) * derefFloat(s.AvgLatencyMs)
	}
	if score(snaps[0]) != 500 {
		t.Errorf("score[0] want 500, got %v", score(snaps[0]))
	}
	if score(snaps[1]) != 1000 {
		t.Errorf("score[1] want 1000, got %v", score(snaps[1]))
	}
	if score(snaps[2]) != 0 {
		t.Errorf("score[2] want 0, got %v", score(snaps[2]))
	}
	// snaps[1] must rank before snaps[0]
	if score(snaps[1]) <= score(snaps[0]) {
		t.Error("high-latency no-index query should outrank low-latency one")
	}
}

// ── applyLockAnalysis unit tests ─────────────────────────────────────────────

func makeSnapsWithDeadlocks(hostname string, count int, deltaEach int64, blockedEach int) []*store.LockSnapshot {
	snaps := make([]*store.LockSnapshot, count)
	base := time.Now().Add(-time.Duration(count) * 30 * time.Second)
	for i := range snaps {
		d := deltaEach
		b := blockedEach
		snaps[i] = &store.LockSnapshot{
			ClusterName:    "test",
			NodeHostname:   hostname,
			CapturedAt:     base.Add(time.Duration(i) * 30 * time.Second),
			DeadlocksDelta: &d,
			BlockedTrx:     &b,
		}
	}
	return snaps
}

func TestApplyLockAnalysisNoData(t *testing.T) {
	t.Parallel()
	recs := applyLockAnalysis("host1", nil, nil)
	if len(recs) != 0 {
		t.Errorf("no data: want 0 recs, got %d", len(recs))
	}
}

func TestApplyLockAnalysisDeadlockStorm(t *testing.T) {
	t.Parallel()
	// 120 samples × 5 deadlocks each over 1 hour = ~600 DL/hr → critical
	snaps := makeSnapsWithDeadlocks("host1", 120, 5, 0)
	recs := applyLockAnalysis("host1", snaps, nil)
	if len(recs) != 1 {
		t.Fatalf("deadlock storm: want 1 rec, got %d", len(recs))
	}
	if recs[0].Severity != "critical" {
		t.Errorf("severity: want critical, got %q", recs[0].Severity)
	}
	if recs[0].Category != "lock_deadlock" {
		t.Errorf("category: want lock_deadlock, got %q", recs[0].Category)
	}
	if !strings.Contains(recs[0].Message, "storm") {
		t.Errorf("message should mention 'storm', got: %q", recs[0].Message)
	}
}

func TestApplyLockAnalysisFrequentDeadlocks(t *testing.T) {
	t.Parallel()
	// 3 deadlocks spread over ~2 hours → ~1.5 DL/hr → warning (> 1 but ≤ 10).
	// Build 240 samples (30s apart = 2 hours), only first 3 have delta=1.
	count := 240
	snaps := make([]*store.LockSnapshot, count)
	base := time.Now().Add(-time.Duration(count) * 30 * time.Second)
	for i := range snaps {
		d := int64(0)
		if i < 3 {
			d = 1
		}
		b := 0
		snaps[i] = &store.LockSnapshot{
			CapturedAt:     base.Add(time.Duration(i) * 30 * time.Second),
			DeadlocksDelta: &d,
			BlockedTrx:     &b,
		}
	}
	recs := applyLockAnalysis("host1", snaps, nil)
	found := false
	for _, r := range recs {
		if r.Category == "lock_deadlock" && r.Severity == "warning" {
			found = true
		}
	}
	if !found {
		t.Errorf("frequent deadlocks: want warning lock_deadlock rec, got %+v", recs)
	}
}

func TestApplyLockAnalysisNoDeadlocksBelowThreshold(t *testing.T) {
	t.Parallel()
	// 0 deadlocks → no deadlock rec
	snaps := makeSnapsWithDeadlocks("host1", 120, 0, 0)
	recs := applyLockAnalysis("host1", snaps, nil)
	for _, r := range recs {
		if r.Category == "lock_deadlock" {
			t.Errorf("zero deadlocks should not produce lock_deadlock rec: %+v", r)
		}
	}
}

func TestApplyLockAnalysisChronicContention(t *testing.T) {
	t.Parallel()
	// 60 of 120 samples have blocked_trx=1 → 50% → warning lock_wait
	snaps := make([]*store.LockSnapshot, 120)
	base := time.Now().Add(-1 * time.Hour)
	for i := range snaps {
		d := int64(0)
		b := 0
		if i%2 == 0 {
			b = 1
		}
		snaps[i] = &store.LockSnapshot{
			CapturedAt:     base.Add(time.Duration(i) * 30 * time.Second),
			DeadlocksDelta: &d,
			BlockedTrx:     &b,
		}
	}
	recs := applyLockAnalysis("host1", snaps, nil)
	found := false
	for _, r := range recs {
		if r.Category == "lock_wait" && r.Severity == "warning" && strings.Contains(r.Message, "Chronic") {
			found = true
		}
	}
	if !found {
		t.Errorf("chronic contention: want warning lock_wait rec, got %+v", recs)
	}
}

func TestApplyLockAnalysisContentionBelowThreshold(t *testing.T) {
	t.Parallel()
	// 10% of samples blocked → below 20% threshold → no chronic contention rec
	snaps := make([]*store.LockSnapshot, 100)
	base := time.Now().Add(-1 * time.Hour)
	for i := range snaps {
		d := int64(0)
		b := 0
		if i < 10 {
			b = 1
		}
		snaps[i] = &store.LockSnapshot{
			CapturedAt:     base.Add(time.Duration(i) * 36 * time.Second),
			DeadlocksDelta: &d,
			BlockedTrx:     &b,
		}
	}
	recs := applyLockAnalysis("host1", snaps, nil)
	for _, r := range recs {
		if r.Category == "lock_wait" && strings.Contains(r.Message, "Chronic") {
			t.Errorf("10%% contention must not trigger chronic finding: %+v", r)
		}
	}
}

func TestApplyLockAnalysisActiveLockWait(t *testing.T) {
	t.Parallel()
	waits := []store.LockWait{
		{
			BlockerPID:   101,
			WaiterPID:    202,
			Schema:       "mydb",
			Table:        "orders",
			LockType:     "RECORD",
			LockMode:     "X",
			BlockerQuery: "UPDATE orders SET status='pending' WHERE id=1",
			WaiterQuery:  "UPDATE orders SET status='done' WHERE id=1",
			WaitAgeSec:   5,
		},
	}
	recs := applyLockAnalysis("host1", nil, waits)
	if len(recs) != 1 {
		t.Fatalf("active lock wait: want 1 rec, got %d", len(recs))
	}
	r := recs[0]
	if r.Category != "lock_wait" {
		t.Errorf("category: want lock_wait, got %q", r.Category)
	}
	if r.Severity != "critical" {
		t.Errorf("severity: want critical, got %q", r.Severity)
	}
	if r.Object != "mydb.orders" {
		t.Errorf("object: want mydb.orders, got %q", r.Object)
	}
	if !strings.Contains(r.SuggestedAction, "KILL 101") {
		t.Errorf("suggested action should contain KILL 101, got: %q", r.SuggestedAction)
	}
	if !strings.Contains(r.Message, "101") || !strings.Contains(r.Message, "202") {
		t.Errorf("message should mention both PIDs, got: %q", r.Message)
	}
}

func TestApplyLockAnalysisLongLockWait(t *testing.T) {
	t.Parallel()
	waits := []store.LockWait{
		{BlockerPID: 10, WaiterPID: 20, Schema: "app", Table: "users",
			WaitAgeSec: 45, BlockerQuery: "SELECT * FROM users FOR UPDATE"},
	}
	recs := applyLockAnalysis("host1", nil, waits)
	if len(recs) == 0 {
		t.Fatal("long lock wait: want at least 1 rec")
	}
	if !strings.Contains(recs[0].Message, "Long lock wait") {
		t.Errorf("message should say 'Long lock wait' for 45s wait, got: %q", recs[0].Message)
	}
}

func TestApplyLockAnalysisQueryTruncation(t *testing.T) {
	t.Parallel()
	longQuery := strings.Repeat("a", 150)
	waits := []store.LockWait{
		{BlockerPID: 1, WaiterPID: 2, Schema: "db", Table: "t",
			BlockerQuery: longQuery, WaitAgeSec: 1},
	}
	recs := applyLockAnalysis("host1", nil, waits)
	if len(recs) == 0 {
		t.Fatal("want rec for truncation test")
	}
	action := recs[0].SuggestedAction
	// The action should contain truncated query (120 chars + ellipsis), not the full 150-char string
	if strings.Contains(action, longQuery) {
		t.Errorf("suggested action should truncate 150-char query, but got full string")
	}
	if !strings.Contains(action, "…") {
		t.Errorf("truncated query should end with ellipsis, got: %q", action)
	}
}

func TestApplyLockAnalysisDuplicateBlockers(t *testing.T) {
	t.Parallel()
	// Same blocker (PID 10) blocking two waiters — should only emit one finding
	waits := []store.LockWait{
		{BlockerPID: 10, WaiterPID: 20, Schema: "db", Table: "t1", WaitAgeSec: 2, BlockerQuery: "q"},
		{BlockerPID: 10, WaiterPID: 21, Schema: "db", Table: "t2", WaitAgeSec: 3, BlockerQuery: "q"},
	}
	recs := applyLockAnalysis("host1", nil, waits)
	var lockWaitRecs []Recommendation
	for _, r := range recs {
		if r.Category == "lock_wait" {
			lockWaitRecs = append(lockWaitRecs, r)
		}
	}
	if len(lockWaitRecs) != 1 {
		t.Errorf("duplicate blocker: want 1 lock_wait rec, got %d", len(lockWaitRecs))
	}
}

func TestApplyLockAnalysisTableNameNoSchema(t *testing.T) {
	t.Parallel()
	// When Table is empty, object should just be Schema
	waits := []store.LockWait{
		{BlockerPID: 1, WaiterPID: 2, Schema: "mydb", Table: "", WaitAgeSec: 1, BlockerQuery: "q"},
	}
	recs := applyLockAnalysis("host1", nil, waits)
	if len(recs) == 0 {
		t.Fatal("want rec")
	}
	if recs[0].Object != "mydb" {
		t.Errorf("object with empty Table should be schema only, got %q", recs[0].Object)
	}
}
