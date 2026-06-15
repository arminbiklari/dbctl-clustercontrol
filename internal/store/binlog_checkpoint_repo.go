package store

import (
	"context"
	"fmt"
	"time"
)

// BinlogCheckpoint is a point-in-time snapshot of a MySQL master's binary log
// position. The binlog_checkpoint scheduler probe writes one row per minute per
// cluster; rows older than 2 hours are pruned. Used to quantify the GTID gap
// (data loss risk) when the master fails unexpectedly.
type BinlogCheckpoint struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	CheckpointAt time.Time `json:"checkpoint_at"`
	GTIDExecuted string    `json:"gtid_executed"`
	BinlogFile   string    `json:"binlog_file"`
	BinlogPos    int64     `json:"binlog_pos"`
}

// InsertBinlogCheckpoint writes a new master GTID snapshot to the store.
func (r *pgClusterRepo) InsertBinlogCheckpoint(ctx context.Context, cp *BinlogCheckpoint) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO binlog_checkpoints
			(cluster_name, node_hostname, checkpoint_at, gtid_executed, binlog_file, binlog_pos)
		VALUES ($1, $2, now(), $3, $4, $5)`,
		cp.ClusterName, cp.NodeHostname, cp.GTIDExecuted, cp.BinlogFile, cp.BinlogPos)
	if err != nil {
		return fmt.Errorf("insert binlog checkpoint: %w", err)
	}
	return nil
}

// LatestBinlogCheckpoint returns the most recent checkpoint for the cluster's master node.
func (r *pgClusterRepo) LatestBinlogCheckpoint(ctx context.Context, clusterName string) (*BinlogCheckpoint, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, cluster_name, node_hostname, checkpoint_at, gtid_executed, binlog_file, binlog_pos
		FROM binlog_checkpoints
		WHERE cluster_name = $1
		ORDER BY checkpoint_at DESC
		LIMIT 1`,
		clusterName)

	cp := &BinlogCheckpoint{}
	if err := row.Scan(&cp.ID, &cp.ClusterName, &cp.NodeHostname, &cp.CheckpointAt,
		&cp.GTIDExecuted, &cp.BinlogFile, &cp.BinlogPos); err != nil {
		return nil, fmt.Errorf("latest binlog checkpoint: %w", err)
	}
	return cp, nil
}

// ListBinlogCheckpoints returns checkpoints for the cluster newer than since, newest first.
func (r *pgClusterRepo) ListBinlogCheckpoints(ctx context.Context, clusterName string, since time.Time) ([]*BinlogCheckpoint, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, node_hostname, checkpoint_at, gtid_executed, binlog_file, binlog_pos
		FROM binlog_checkpoints
		WHERE cluster_name = $1 AND checkpoint_at >= $2
		ORDER BY checkpoint_at DESC`,
		clusterName, since)
	if err != nil {
		return nil, fmt.Errorf("list binlog checkpoints: %w", err)
	}
	defer rows.Close()

	var result []*BinlogCheckpoint
	for rows.Next() {
		cp := &BinlogCheckpoint{}
		if err := rows.Scan(&cp.ID, &cp.ClusterName, &cp.NodeHostname, &cp.CheckpointAt,
			&cp.GTIDExecuted, &cp.BinlogFile, &cp.BinlogPos); err != nil {
			return nil, fmt.Errorf("scan binlog checkpoint: %w", err)
		}
		result = append(result, cp)
	}
	return result, rows.Err()
}

// PruneBinlogCheckpoints deletes rows older than before (2-hour rolling window).
func (r *pgClusterRepo) PruneBinlogCheckpoints(ctx context.Context, before time.Time) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM binlog_checkpoints WHERE checkpoint_at < $1`, before)
	if err != nil {
		return fmt.Errorf("prune binlog checkpoints: %w", err)
	}
	return nil
}
