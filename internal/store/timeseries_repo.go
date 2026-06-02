package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	storedb "gitlab.ecoex.ir/a.biklari/dbctl/internal/store/db"
)

// ── Node status samples ─────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertNodeStatusSamples(ctx context.Context, samples []*NodeStatusSample) error {
	for _, s := range samples {
		if err := r.q.InsertNodeStatusSample(ctx, storedb.InsertNodeStatusSampleParams{
			ClusterName:   s.ClusterName,
			NodeHostname:  s.NodeHostname,
			CapturedAt:    pgtype.Timestamptz{Time: s.CapturedAt, Valid: true},
			Reachable:     s.Reachable,
			Role:          textFromPtr(s.Role),
			IsMaster:      s.IsMaster,
			ServerVersion: textFromPtr(s.ServerVersion),
			SecondsBehind: int64FromPtr(s.SecondsBehind),
			IoRunning:     textFromPtr(s.IORunning),
			SqlRunning:    textFromPtr(s.SQLRunning),
			GtidExecuted:  textFromPtr(s.GTIDExecuted),
			ConnectError:  textFromPtr(s.ConnectError),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *pgClusterRepo) LatestNodeStatusSamples(ctx context.Context, clusterName string) ([]*NodeStatusSample, error) {
	rows, err := r.q.LatestNodeStatusSamples(ctx, clusterName)
	if err != nil {
		return nil, err
	}
	out := make([]*NodeStatusSample, 0, len(rows))
	for _, row := range rows {
		s := &NodeStatusSample{
			ClusterName:  row.ClusterName,
			NodeHostname: row.NodeHostname,
			CapturedAt:   row.CapturedAt.Time,
			Reachable:    row.Reachable,
			IsMaster:     row.IsMaster,
		}
		if row.Role.Valid {
			s.Role = &row.Role.String
		}
		if row.ServerVersion.Valid {
			s.ServerVersion = &row.ServerVersion.String
		}
		if row.SecondsBehind.Valid {
			s.SecondsBehind = &row.SecondsBehind.Int64
		}
		if row.IoRunning.Valid {
			s.IORunning = &row.IoRunning.String
		}
		if row.SqlRunning.Valid {
			s.SQLRunning = &row.SqlRunning.String
		}
		if row.GtidExecuted.Valid {
			s.GTIDExecuted = &row.GtidExecuted.String
		}
		if row.ConnectError.Valid {
			s.ConnectError = &row.ConnectError.String
		}
		out = append(out, s)
	}
	return out, nil
}

func (r *pgClusterRepo) DeleteNodeStatusSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.q.DeleteNodeStatusSamplesBefore(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
}

// ── Metrics samples ─────────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertMetricsSamples(ctx context.Context, samples []*MetricsSample) error {
	for _, s := range samples {
		if err := r.q.InsertMetricsSample(ctx, storedb.InsertMetricsSampleParams{
			ClusterName:      s.ClusterName,
			NodeHostname:     s.NodeHostname,
			CapturedAt:       pgtype.Timestamptz{Time: s.CapturedAt, Valid: true},
			Uptime:           int64FromPtr(s.Uptime),
			ThreadsConnected: int64FromPtr(s.ThreadsConnected),
			ThreadsRunning:   int64FromPtr(s.ThreadsRunning),
			Questions:        int64FromPtr(s.Questions),
			SlowQueries:      int64FromPtr(s.SlowQueries),
			Qps:              float64FromPtr(s.QPS),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *pgClusterRepo) LatestMetricsSamples(ctx context.Context, clusterName string) ([]*MetricsSample, error) {
	rows, err := r.q.LatestMetricsSamples(ctx, clusterName)
	if err != nil {
		return nil, err
	}
	out := make([]*MetricsSample, 0, len(rows))
	for _, row := range rows {
		s := &MetricsSample{
			ClusterName:  row.ClusterName,
			NodeHostname: row.NodeHostname,
			CapturedAt:   row.CapturedAt.Time,
		}
		if row.Uptime.Valid {
			s.Uptime = &row.Uptime.Int64
		}
		if row.ThreadsConnected.Valid {
			s.ThreadsConnected = &row.ThreadsConnected.Int64
		}
		if row.ThreadsRunning.Valid {
			s.ThreadsRunning = &row.ThreadsRunning.Int64
		}
		if row.Questions.Valid {
			s.Questions = &row.Questions.Int64
		}
		if row.SlowQueries.Valid {
			s.SlowQueries = &row.SlowQueries.Int64
		}
		if row.Qps.Valid {
			s.QPS = &row.Qps.Float64
		}
		out = append(out, s)
	}
	return out, nil
}

func (r *pgClusterRepo) DeleteMetricsSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.q.DeleteMetricsSamplesBefore(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
}

// ── Scheduled-run history ───────────────────────────────────────────────────────

func (r *pgClusterRepo) StartScheduledRun(ctx context.Context, probeKey string, startedAt time.Time) (int64, error) {
	return r.q.StartScheduledRun(ctx, storedb.StartScheduledRunParams{
		ProbeKey:  probeKey,
		StartedAt: pgtype.Timestamptz{Time: startedAt, Valid: true},
	})
}

func (r *pgClusterRepo) FinishScheduledRun(ctx context.Context, id int64, status string, finishedAt time.Time, clusters, nodes int, rows int64, errMsg string) error {
	var e pgtype.Text
	if errMsg != "" {
		e = pgtype.Text{String: errMsg, Valid: true}
	}
	return r.q.FinishScheduledRun(ctx, storedb.FinishScheduledRunParams{
		ID:           id,
		Status:       status,
		FinishedAt:   pgtype.Timestamptz{Time: finishedAt, Valid: true},
		ClustersSeen: int32(clusters),
		NodesSeen:    int32(nodes),
		RowsWritten:  rows,
		ErrorMsg:     e,
	})
}

func (r *pgClusterRepo) ListScheduledRuns(ctx context.Context, limit int) ([]*ScheduledRun, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.q.ListScheduledRuns(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]*ScheduledRun, 0, len(rows))
	for _, row := range rows {
		s := &ScheduledRun{
			ID:           row.ID,
			ProbeKey:     row.ProbeKey,
			StartedAt:    row.StartedAt.Time,
			Status:       row.Status,
			ClustersSeen: int(row.ClustersSeen),
			NodesSeen:    int(row.NodesSeen),
			RowsWritten:  row.RowsWritten,
		}
		if row.FinishedAt.Valid {
			t := row.FinishedAt.Time
			s.FinishedAt = &t
		}
		if row.ErrorMsg.Valid {
			s.ErrorMsg = &row.ErrorMsg.String
		}
		out = append(out, s)
	}
	return out, nil
}
