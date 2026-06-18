package replication

import (
	"testing"
)

func TestRankCandidates(t *testing.T) {
	isBackup := map[string]bool{"node-backup": true}
	isData := map[string]bool{"node-data": true}

	opts := DefaultAnalyzeOptions()

	statuses := []*NodeStatus{
		{
			Hostname:  "node-master",
			Reachable: true,
			IsMaster:  true,
		},
		{
			Hostname:  "node-replica-healthy",
			Reachable: true,
			IsMaster:  false,
			ReplicaStatus: &Status{
				IORunning:           "Yes",
				SQLRunning:          "Yes",
				IsRunning:           true,
				SecondsBehindSource: 0,
				GTIDCaughtUp:        true,
				ExecutedGTIDSet:     "abc:1-100",
				RetrievedGTIDSet:    "abc:1-100",
			},
		},
		{
			Hostname:  "node-replica-lagging",
			Reachable: true,
			IsMaster:  false,
			ReplicaStatus: &Status{
				IORunning:           "Yes",
				SQLRunning:          "Yes",
				IsRunning:           true,
				SecondsBehindSource: 30,
				GTIDCaughtUp:        false,
			},
		},
		{
			Hostname:  "node-backup",
			Reachable: true,
			IsMaster:  false,
			ReplicaStatus: &Status{
				IORunning:  "Yes",
				SQLRunning: "Yes",
				IsRunning:  true,
			},
		},
		{
			Hostname:  "node-unreachable",
			Reachable: false,
		},
	}

	ranked := RankCandidates(statuses, isBackup, isData, opts)

	// Verify master is disqualified
	masterEntry := findCandidate(ranked, "node-master")
	if masterEntry == nil {
		t.Fatal("node-master not found in results")
	}
	if masterEntry.Eligible {
		t.Error("node-master should be disqualified as current master")
	}

	// Verify unreachable is disqualified
	unreachable := findCandidate(ranked, "node-unreachable")
	if unreachable == nil {
		t.Fatal("node-unreachable not found in results")
	}
	if unreachable.Eligible {
		t.Error("node-unreachable should be disqualified")
	}

	// Verify backup node is disqualified (AllowBackupNode=false by default)
	backup := findCandidate(ranked, "node-backup")
	if backup == nil {
		t.Fatal("node-backup not found in results")
	}
	if backup.Eligible {
		t.Error("node-backup should be disqualified when AllowBackupNode=false")
	}

	// Best candidate should be the healthy replica
	best := BestCandidate(ranked)
	if best == nil {
		t.Fatal("BestCandidate returned nil, expected node-replica-healthy")
	}
	if best.NodeStatus.Hostname != "node-replica-healthy" {
		t.Errorf("BestCandidate = %q, want 'node-replica-healthy'", best.NodeStatus.Hostname)
	}

	// Healthy replica should score higher than lagging replica
	healthy := findCandidate(ranked, "node-replica-healthy")
	lagging := findCandidate(ranked, "node-replica-lagging")
	if healthy == nil || lagging == nil {
		t.Fatal("missing replica candidates")
	}
	if healthy.Score <= lagging.Score {
		t.Errorf("healthy replica score (%d) should exceed lagging replica score (%d)",
			healthy.Score, lagging.Score)
	}
}

func TestRankCandidates_AllowBackupNode(t *testing.T) {
	isBackup := map[string]bool{"node-backup": true}
	isData := map[string]bool{}

	opts := DefaultAnalyzeOptions()
	opts.AllowBackupNode = true

	statuses := []*NodeStatus{
		{
			Hostname:  "node-backup",
			Reachable: true,
			IsMaster:  false,
			ReplicaStatus: &Status{
				IORunning:  "Yes",
				SQLRunning: "Yes",
				IsRunning:  true,
			},
		},
	}

	ranked := RankCandidates(statuses, isBackup, isData, opts)
	backup := findCandidate(ranked, "node-backup")
	if backup == nil {
		t.Fatal("node-backup not found")
	}
	if !backup.Eligible {
		t.Error("node-backup should be eligible when AllowBackupNode=true")
	}
}

func TestRankCandidates_PreferredHost(t *testing.T) {
	isBackup := map[string]bool{}
	isData := map[string]bool{}

	opts := DefaultAnalyzeOptions()
	opts.PreferredHost = "node-lagging"

	statuses := []*NodeStatus{
		{
			Hostname:  "node-healthy",
			Reachable: true,
			IsMaster:  false,
			ReplicaStatus: &Status{
				IORunning: "Yes", SQLRunning: "Yes", IsRunning: true,
				SecondsBehindSource: 0, GTIDCaughtUp: true,
				ExecutedGTIDSet: "x:1-100", RetrievedGTIDSet: "x:1-100",
			},
		},
		{
			Hostname:  "node-lagging",
			Reachable: true,
			IsMaster:  false,
			ReplicaStatus: &Status{
				IORunning: "Yes", SQLRunning: "Yes", IsRunning: true,
				SecondsBehindSource: 60,
			},
		},
	}

	ranked := RankCandidates(statuses, isBackup, isData, opts)
	best := BestCandidate(ranked)
	if best == nil {
		t.Fatal("BestCandidate returned nil")
	}
	// Preferred host should win despite lag
	if best.NodeStatus.Hostname != "node-lagging" {
		t.Errorf("BestCandidate = %q, want 'node-lagging' (preferred)", best.NodeStatus.Hostname)
	}
}

func TestBestCandidate_NoEligible(t *testing.T) {
	ranked := []*CandidateScore{
		{NodeStatus: &NodeStatus{Hostname: "a"}, Eligible: false, Score: -1},
		{NodeStatus: &NodeStatus{Hostname: "b"}, Eligible: false, Score: -1},
	}
	if best := BestCandidate(ranked); best != nil {
		t.Errorf("expected nil, got %q", best.NodeStatus.Hostname)
	}
}

func findCandidate(ranked []*CandidateScore, hostname string) *CandidateScore {
	for _, c := range ranked {
		if c.NodeStatus.Hostname == hostname {
			return c
		}
	}
	return nil
}
