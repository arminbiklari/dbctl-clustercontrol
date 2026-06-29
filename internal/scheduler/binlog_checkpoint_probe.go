package scheduler

import (
	"context"
	"fmt"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

const binlogCheckpointRetention = 2 * time.Hour

// binlogCheckpointProbe snapshots the master's GTID state every 60 seconds and
// stores it in binlog_checkpoints. Rows older than 2 hours are pruned on each run.
// The stored history is used to quantify the GTID gap during emergency failover.
type binlogCheckpointProbe struct {
	repo     store.ClusterRepo
	factory  *mysqlclient.NodeClientFactory
	creds    credentials.Provider
	interval time.Duration
	log      *logger.Logger
}

// NewBinlogCheckpointProbe returns a Maintenance task that records master GTID
// state on the given interval (recommended: 60s).
func NewBinlogCheckpointProbe(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	interval time.Duration,
	log *logger.Logger,
) Maintenance {
	return &binlogCheckpointProbe{
		repo:     repo,
		factory:  factory,
		creds:    creds,
		interval: interval,
		log:      log,
	}
}

func (p *binlogCheckpointProbe) Key() string         { return "binlog_checkpoint" }
func (p *binlogCheckpointProbe) DisplayName() string { return "Binlog checkpoint" }
func (p *binlogCheckpointProbe) Description() string {
	return "Snapshots master GTID position every minute for emergency-failover gap analysis. Retains 2 hours of history."
}
func (p *binlogCheckpointProbe) Type() string                   { return TypeMonitoring }
func (p *binlogCheckpointProbe) DefaultInterval() time.Duration { return p.interval }

func (p *binlogCheckpointProbe) Run(ctx context.Context, run *Run) error {
	clusters, err := p.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("list clusters: %w", err)
	}

	var written int
	for _, sum := range clusters {
		c, err := p.repo.Get(ctx, sum.Name)
		if err != nil {
			p.log.Warn().Str("cluster", sum.Name).Err(err).Msg("binlog_checkpoint: could not load cluster")
			continue
		}

		replUser, replPwd, err := p.creds.GetMonitorPassword(ctx, c)
		if err != nil {
			p.log.Warn().Str("cluster", sum.Name).Err(err).Msg("binlog_checkpoint: credential error (monitor user not configured?)")
			continue
		}

		cp, err := p.snapshotMaster(ctx, c, replUser, replPwd)
		credentials.ZeroBytes(replPwd)
		if err != nil {
			p.log.Warn().Str("cluster", sum.Name).Err(err).Msg("binlog_checkpoint: snapshot failed")
			continue
		}
		if cp == nil {
			continue // no master found
		}

		if err := p.repo.InsertBinlogCheckpoint(ctx, cp); err != nil {
			p.log.Warn().Str("cluster", sum.Name).Err(err).Msg("binlog_checkpoint: insert failed")
			continue
		}
		written++
		run.AddRows(1)
	}

	// Prune rows older than 2 hours.
	if err := p.repo.PruneBinlogCheckpoints(ctx, time.Now().Add(-binlogCheckpointRetention)); err != nil {
		p.log.Warn().Err(err).Msg("binlog_checkpoint: prune failed")
	}

	run.Log(fmt.Sprintf("wrote %d checkpoint(s) across %d cluster(s)", written, len(clusters)))
	return nil
}

// snapshotMaster connects to each node, finds the master, and records its GTID state.
func (p *binlogCheckpointProbe) snapshotMaster(
	ctx context.Context,
	c *store.Cluster,
	replUser string,
	replPwd []byte,
) (*store.BinlogCheckpoint, error) {
	for _, node := range c.Nodes {
		addr := mysqlclient.NodeAddr{Hostname: node.Hostname, Host: node.Host, Port: node.Port}
		client, err := p.factory.Connect(ctx, addr, replUser, replPwd)
		if err != nil {
			continue
		}

		// FetchNodeStatus does role detection (empty SHOW REPLICA STATUS = master)
		// and parses SHOW MASTER STATUS by column name — robust across MySQL 5.7/8.0,
		// 8.4 (SHOW BINARY LOG STATUS) and MariaDB column orderings.
		ns, err := replication.FetchNodeStatus(ctx, client, node.Hostname, node.Host)
		client.Close()
		if err != nil || ns == nil || !ns.Reachable {
			continue
		}
		if !ns.IsMaster || ns.MasterStatus == nil {
			continue // replica, unknown role, or binary logging disabled
		}

		return &store.BinlogCheckpoint{
			ClusterName:  c.Name,
			NodeHostname: node.Hostname,
			GTIDExecuted: ns.MasterStatus.GTIDSet,
			BinlogFile:   ns.MasterStatus.File,
			BinlogPos:    ns.MasterStatus.Position,
		}, nil
	}
	return nil, nil // no master found — cluster might be fully down
}
