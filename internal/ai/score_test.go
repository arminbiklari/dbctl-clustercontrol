package ai

import "testing"

func TestParseScore_StrictFormat(t *testing.T) {
	reply := "SCORE: 73\n" +
		"SUBSCORES: performance=60 schema=80 security=100 config=55 capacity=70\n" +
		"RATIONALE: Buffer pool is undersized for the workload. Add an index on orders.created_at."

	score, subs, rationale, found := parseScore(reply)
	if !found {
		t.Fatal("expected found=true for strict format")
	}
	if score != 73 {
		t.Errorf("score = %d, want 73", score)
	}
	if subs["performance"] != 60 || subs["security"] != 100 || subs["capacity"] != 70 {
		t.Errorf("subscores = %v", subs)
	}
	if rationale == "" {
		t.Error("rationale should not be empty")
	}
}

// TestParseScore_Prose reproduces the qwen3-vl:8b style reply that ignored the
// rigid format entirely (the Health Score screenshot). The score and per-category
// values must still be recovered, and found must be true.
func TestParseScore_Prose(t *testing.T) {
	reply := "Overall Health Score: 0\n\n" +
		"*(Critical failure; immediate intervention required)*\n\n" +
		"Subscores:\n\n" +
		"- Performance: 0 Critical slow queries: 25.9 billion executions/day at 38.4 seconds average.\n" +
		"- Schema: 0 Missing primary keys (14 tables).\n" +
		"- Security: 100 No vulnerabilities detected.\n" +
		"- Config: 0 Buffer pool too large for 7.4 GB RAM."

	score, subs, _, found := parseScore(reply)
	if !found {
		t.Fatal("expected found=true: prose contains a score")
	}
	if score != 0 {
		t.Errorf("score = %d, want 0", score)
	}
	for k, want := range map[string]int{"performance": 0, "schema": 0, "security": 100, "config": 0} {
		if subs[k] != want {
			t.Errorf("subscore[%s] = %d, want %d (subs=%v)", k, subs[k], want, subs)
		}
	}
}

// TestParseScore_NoScore ensures a reply with no parseable score reports found=false
// so the caller can skip persisting a misleading 0.
func TestParseScore_NoScore(t *testing.T) {
	reply := "The node looks healthy overall, nothing urgent to report."
	_, _, _, found := parseScore(reply)
	if found {
		t.Error("expected found=false when no score is present")
	}
}

func TestCapToSentences_KeepsDecimals(t *testing.T) {
	in := "Slow queries average 25.9s up from 38.4s previously. The buffer pool is undersized. Third sentence here."
	got := capToSentences(in, 2)
	want := "Slow queries average 25.9s up from 38.4s previously. The buffer pool is undersized."
	if got != want {
		t.Errorf("capToSentences:\n got=%q\nwant=%q", got, want)
	}
}
