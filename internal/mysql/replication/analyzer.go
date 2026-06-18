package replication

import (
	"fmt"
	"sort"
)

// CandidateScore holds the evaluated score and reasoning for a potential new master.
type CandidateScore struct {
	NodeStatus *NodeStatus

	// Score is the overall candidacy score (higher = better candidate).
	// Disqualified nodes have score -1.
	Score int

	// Eligible indicates the node can become master.
	Eligible bool

	// Reasons explains the score breakdown (printed in dry-run / analysis output).
	Reasons []string

	// Disqualifications lists reasons the node was excluded (if Eligible=false).
	Disqualifications []string
}

func (c *CandidateScore) addReason(format string, args ...interface{}) {
	c.Reasons = append(c.Reasons, fmt.Sprintf(format, args...))
}

func (c *CandidateScore) disqualify(format string, args ...interface{}) {
	c.Eligible = false
	c.Score = -1
	c.Disqualifications = append(c.Disqualifications, fmt.Sprintf(format, args...))
}

// AnalyzeOptions controls how candidates are ranked.
type AnalyzeOptions struct {
	// AllowBackupNode allows _is_backup_node nodes to be promoted.
	AllowBackupNode bool

	// AllowDataNode allows _is_data_node nodes to be promoted.
	AllowDataNode bool

	// PreferredHost forces a specific hostname as the candidate (still validates health).
	PreferredHost string

	// GTIDWeight is the score bonus for fully caught-up replica (0-100). Default 50.
	GTIDWeight int

	// LagWeight is the score penalty per second of lag. Default 10.
	LagWeight int
}

// DefaultAnalyzeOptions returns balanced scoring weights.
func DefaultAnalyzeOptions() AnalyzeOptions {
	return AnalyzeOptions{
		GTIDWeight: 50,
		LagWeight:  10,
	}
}

// RankCandidates evaluates all nodes in a cluster and returns them sorted
// best-to-worst for master promotion.
//
// A node is disqualified if:
//   - It is the current master (isMaster=true)
//   - It is not reachable
//   - Replication IO or SQL thread is not running (unless it's the preferred node)
//   - It is a backup node and AllowBackupNode=false
//   - It is a data node and AllowDataNode=false
//
// Eligible nodes are scored by:
//   - +50 if GTID set is fully caught up (ExecutedGTIDSet == RetrievedGTIDSet)
//   - -10 * SecondsBehindSource (lag penalty)
//   - +20 if replication is healthy (both threads running, no errors)
//   - +10 if not a backup/data node (prefer regular replicas)
func RankCandidates(statuses []*NodeStatus, nodeIsBackup, nodeIsData map[string]bool, opts AnalyzeOptions) []*CandidateScore {
	if opts.GTIDWeight == 0 {
		opts.GTIDWeight = 50
	}
	if opts.LagWeight == 0 {
		opts.LagWeight = 10
	}

	candidates := make([]*CandidateScore, 0, len(statuses))

	for _, ns := range statuses {
		c := &CandidateScore{NodeStatus: ns, Eligible: true, Score: 0}

		// Disqualification checks
		if !ns.Reachable {
			c.disqualify("node is not reachable")
			candidates = append(candidates, c)
			continue
		}

		if ns.Role == "master" || ns.IsMaster {
			c.disqualify("node is the current master")
			candidates = append(candidates, c)
			continue
		}

		if ns.Role == "unknown" {
			c.disqualify("node role unknown (SHOW REPLICA STATUS query failed)")
			candidates = append(candidates, c)
			continue
		}

		if nodeIsBackup[ns.Hostname] && !opts.AllowBackupNode {
			c.disqualify("node is a backup node (pass --allow-backup-node to override)")
		}

		if nodeIsData[ns.Hostname] && !opts.AllowDataNode {
			c.disqualify("node is a data node (pass --allow-data-node to override)")
		}

		if !c.Eligible {
			candidates = append(candidates, c)
			continue
		}

		// At this point node is a replica and eligible
		if ns.ReplicaStatus == nil {
			c.disqualify("node has no replication configured")
			candidates = append(candidates, c)
			continue
		}

		rs := ns.ReplicaStatus

		// Health bonus
		if rs.IsHealthy() {
			c.Score += 20
			c.addReason("+20: replication threads healthy (IO=Yes, SQL=Yes, no errors)")
		} else {
			if rs.IORunning != "Yes" {
				c.addReason("IO thread not running (%s)", rs.IORunning)
				c.Score -= 30
			}
			if rs.SQLRunning != "Yes" {
				c.addReason("SQL thread not running (%s)", rs.SQLRunning)
				c.Score -= 30
			}
			if rs.LastIOErrno != 0 {
				c.addReason("IO error %d: %s", rs.LastIOErrno, rs.LastIOError)
				c.Score -= 20
			}
			if rs.LastSQLErrno != 0 {
				c.addReason("SQL error %d: %s", rs.LastSQLErrno, rs.LastSQLError)
				c.Score -= 20
			}
		}

		// GTID catch-up bonus
		if rs.GTIDCaughtUp {
			c.Score += opts.GTIDWeight
			c.addReason("+%d: GTID set fully caught up", opts.GTIDWeight)
		} else if rs.ExecutedGTIDSet != "" {
			c.addReason("GTID not fully caught up (retrieved != executed)")
		}

		// Lag penalty
		if rs.SecondsBehindSource > 0 {
			penalty := int(rs.SecondsBehindSource) * opts.LagWeight
			c.Score -= penalty
			c.addReason("-%d: %d seconds behind source (penalty: %d/sec)", penalty, rs.SecondsBehindSource, opts.LagWeight)
		} else if rs.SecondsBehindSource == 0 {
			c.addReason("+0: zero lag")
		}

		// Prefer non-special nodes
		if !nodeIsBackup[ns.Hostname] && !nodeIsData[ns.Hostname] {
			c.Score += 10
			c.addReason("+10: standard replica node")
		}

		// Preferred host bonus
		if opts.PreferredHost != "" && ns.Hostname == opts.PreferredHost {
			c.Score += 1000
			c.addReason("+1000: explicitly preferred by operator")
		}

		candidates = append(candidates, c)
	}

	// Sort: eligible first, then by score descending, then by hostname (deterministic)
	sort.Slice(candidates, func(i, j int) bool {
		ci, cj := candidates[i], candidates[j]
		if ci.Eligible != cj.Eligible {
			return ci.Eligible
		}
		if ci.Score != cj.Score {
			return ci.Score > cj.Score
		}
		return ci.NodeStatus.Hostname < cj.NodeStatus.Hostname
	})

	return candidates
}

// BestCandidate returns the top-ranked eligible candidate, or nil if none qualify.
func BestCandidate(ranked []*CandidateScore) *CandidateScore {
	for _, c := range ranked {
		if c.Eligible && c.Score >= 0 {
			return c
		}
	}
	return nil
}
