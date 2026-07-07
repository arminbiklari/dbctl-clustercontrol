package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *pgClusterRepo) ListAlertContactPoints(ctx context.Context) ([]*AlertContactPoint, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, kind, config, secret_enc, enabled, created_at, updated_at
		FROM alert_contact_points
		ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list alert contact points: %w", err)
	}
	defer rows.Close()
	out := []*AlertContactPoint{}
	for rows.Next() {
		cp, err := scanAlertContactPoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, cp)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) GetAlertContactPoint(ctx context.Context, id uuid.UUID) (*AlertContactPoint, error) {
	cp, err := scanAlertContactPoint(r.pool.QueryRow(ctx, `
		SELECT id, name, kind, config, secret_enc, enabled, created_at, updated_at
		FROM alert_contact_points
		WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get alert contact point: %w", err)
	}
	return cp, nil
}

func (r *pgClusterRepo) UpsertAlertContactPoint(ctx context.Context, cp *AlertContactPoint) error {
	if len(cp.Config) == 0 {
		cp.Config = json.RawMessage(`{}`)
	}
	if cp.ID == uuid.Nil {
		err := r.pool.QueryRow(ctx, `
			INSERT INTO alert_contact_points (name, kind, config, secret_enc, enabled)
			VALUES ($1,$2,$3,$4,$5)
			RETURNING id, created_at, updated_at`,
			cp.Name, cp.Kind, cp.Config, cp.SecretEnc, cp.Enabled).
			Scan(&cp.ID, &cp.CreatedAt, &cp.UpdatedAt)
		if err != nil {
			return fmt.Errorf("insert alert contact point: %w", err)
		}
		return nil
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE alert_contact_points
		SET name = $2, kind = $3, config = $4, secret_enc = $5, enabled = $6, updated_at = now()
		WHERE id = $1`,
		cp.ID, cp.Name, cp.Kind, cp.Config, cp.SecretEnc, cp.Enabled)
	if err != nil {
		return fmt.Errorf("update alert contact point: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgClusterRepo) DeleteAlertContactPoint(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM alert_contact_points WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete alert contact point: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgClusterRepo) ListAlertRules(ctx context.Context, clusterName string, enabledOnly bool) ([]*AlertRule, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, name, rule_type, source, metric_key, operator, threshold,
		       duration_seconds, severity, window_seconds, labels, contact_point_ids,
		       enabled, beta, created_at, updated_at
		FROM alert_rules
		WHERE ($1 = '' OR cluster_name = $1)
		  AND ($2 = false OR enabled = true)
		ORDER BY cluster_name ASC, name ASC`, clusterName, enabledOnly)
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}
	defer rows.Close()
	out := []*AlertRule{}
	for rows.Next() {
		rule, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) GetAlertRule(ctx context.Context, id uuid.UUID) (*AlertRule, error) {
	rule, err := scanAlertRule(r.pool.QueryRow(ctx, `
		SELECT id, cluster_name, name, rule_type, source, metric_key, operator, threshold,
		       duration_seconds, severity, window_seconds, labels, contact_point_ids,
		       enabled, beta, created_at, updated_at
		FROM alert_rules
		WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get alert rule: %w", err)
	}
	return rule, nil
}

func (r *pgClusterRepo) UpsertAlertRule(ctx context.Context, rule *AlertRule) error {
	if len(rule.Labels) == 0 {
		rule.Labels = json.RawMessage(`{}`)
	}
	if rule.ContactPointIDs == nil {
		rule.ContactPointIDs = []uuid.UUID{}
	}
	if rule.ID == uuid.Nil {
		err := r.pool.QueryRow(ctx, `
			INSERT INTO alert_rules
				(cluster_name, name, rule_type, source, metric_key, operator, threshold,
				 duration_seconds, severity, window_seconds, labels, contact_point_ids, enabled, beta)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,true)
			RETURNING id, created_at, updated_at`,
			rule.ClusterName, rule.Name, rule.RuleType, rule.Source, rule.MetricKey, rule.Operator,
			rule.Threshold, rule.DurationSeconds, rule.Severity, rule.WindowSeconds,
			rule.Labels, rule.ContactPointIDs, rule.Enabled).
			Scan(&rule.ID, &rule.CreatedAt, &rule.UpdatedAt)
		if err != nil {
			return fmt.Errorf("insert alert rule: %w", err)
		}
		rule.Beta = true
		return nil
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE alert_rules
		SET name = $2, rule_type = $3, source = $4, metric_key = $5, operator = $6,
		    threshold = $7, duration_seconds = $8, severity = $9, window_seconds = $10,
		    labels = $11, contact_point_ids = $12, enabled = $13, updated_at = now()
		WHERE id = $1 AND cluster_name = $14`,
		rule.ID, rule.Name, rule.RuleType, rule.Source, rule.MetricKey, rule.Operator,
		rule.Threshold, rule.DurationSeconds, rule.Severity, rule.WindowSeconds,
		rule.Labels, rule.ContactPointIDs, rule.Enabled, rule.ClusterName)
	if err != nil {
		return fmt.Errorf("update alert rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgClusterRepo) DeleteAlertRule(ctx context.Context, clusterName string, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM alert_rules WHERE id = $1 AND cluster_name = $2`, id, clusterName)
	if err != nil {
		return fmt.Errorf("delete alert rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgClusterRepo) HasAlertNotification(ctx context.Context, eventID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM alert_notifications
			WHERE event_id = $1 AND status = 'sent'
		)`, eventID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("has alert notification: %w", err)
	}
	return exists, nil
}

func (r *pgClusterRepo) AggregateSlowQueryAlertMetrics(ctx context.Context, clusterName string, since time.Time, schemas []string) (map[string]float64, error) {
	if len(schemas) == 0 {
		schemas = nil
	}
	out := map[string]float64{
		"slow_query_count":          0,
		"slow_query_avg_latency_ms": 0,
		"slow_query_max_latency_ms": 0,
		"no_index_query_count":      0,
	}
	var slowCount, avgLatency, maxLatency, noIndex float64
	err := r.pool.QueryRow(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (digest, node_hostname)
				exec_count, avg_latency_ms, max_latency_ms,
				sum_no_index_used, sum_no_good_index_used
			FROM slow_query_snapshots
			WHERE cluster_name = $1
			  AND snapshot_at >= $2
			  AND ($3::text[] IS NULL OR schema_name = ANY($3))
			  AND COALESCE(total_latency_ms, 0) >= 0
			  AND COALESCE(avg_latency_ms, 0) >= 0
			  AND COALESCE(max_latency_ms, 0) >= 0
			  AND COALESCE(total_latency_ms, 0) < 1000000000
			  AND COALESCE(avg_latency_ms, 0) < 1000000000
			  AND COALESCE(max_latency_ms, 0) < 1000000000
			ORDER BY digest, node_hostname, snapshot_at DESC
		)
		SELECT
			COALESCE(sum(exec_count), 0)::double precision,
			COALESCE(max(avg_latency_ms), 0)::double precision,
			COALESCE(max(max_latency_ms), 0)::double precision,
			COALESCE(sum(COALESCE(sum_no_index_used, 0) + COALESCE(sum_no_good_index_used, 0)), 0)::double precision
		FROM latest`, clusterName, since, schemas).
		Scan(&slowCount, &avgLatency, &maxLatency, &noIndex)
	if err != nil {
		return nil, fmt.Errorf("aggregate slow query alert metrics: %w", err)
	}
	out["slow_query_count"] = slowCount
	out["slow_query_avg_latency_ms"] = avgLatency
	out["slow_query_max_latency_ms"] = maxLatency
	out["no_index_query_count"] = noIndex
	return out, nil
}

func (r *pgClusterRepo) UpsertAlertEvent(ctx context.Context, event *AlertEvent) (*AlertEvent, bool, error) {
	if len(event.Payload) == 0 {
		event.Payload = json.RawMessage(`{}`)
	}
	var inserted bool
	out := &AlertEvent{}
	err := r.pool.QueryRow(ctx, `
		INSERT INTO alert_events
			(rule_id, cluster_name, dedupe_key, status, severity, current_value, threshold, message, payload)
		VALUES ($1,$2,$3,'firing',$4,$5,$6,$7,$8)
		ON CONFLICT (rule_id, dedupe_key) WHERE resolved_at IS NULL
		DO UPDATE SET
			status = 'firing',
			severity = EXCLUDED.severity,
			current_value = EXCLUDED.current_value,
			threshold = EXCLUDED.threshold,
			message = EXCLUDED.message,
			last_seen_at = now(),
			payload = EXCLUDED.payload
		RETURNING id, rule_id, cluster_name, dedupe_key, status, severity, current_value,
		          threshold, message, first_seen_at, last_seen_at, resolved_at, payload,
		          (xmax = 0) AS inserted`,
		event.RuleID, event.ClusterName, event.DedupeKey, event.Severity, event.CurrentValue,
		event.Threshold, event.Message, event.Payload).
		Scan(&out.ID, &out.RuleID, &out.ClusterName, &out.DedupeKey, &out.Status,
			&out.Severity, &out.CurrentValue, &out.Threshold, &out.Message,
			&out.FirstSeenAt, &out.LastSeenAt, &out.ResolvedAt, &out.Payload, &inserted)
	if err != nil {
		return nil, false, fmt.Errorf("upsert alert event: %w", err)
	}
	return out, inserted, nil
}

func (r *pgClusterRepo) ResolveAlertEvent(ctx context.Context, ruleID uuid.UUID, dedupeKey string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE alert_events
		SET status = 'resolved', resolved_at = now(), last_seen_at = now()
		WHERE rule_id = $1 AND dedupe_key = $2 AND resolved_at IS NULL`, ruleID, dedupeKey)
	if err != nil {
		return fmt.Errorf("resolve alert event: %w", err)
	}
	return nil
}

func (r *pgClusterRepo) ListAlertEvents(ctx context.Context, clusterName string, activeOnly bool, limit int) ([]*AlertEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, rule_id, cluster_name, dedupe_key, status, severity, current_value,
		       threshold, message, first_seen_at, last_seen_at, resolved_at, payload
		FROM alert_events
		WHERE cluster_name = $1
		  AND ($2 = false OR resolved_at IS NULL)
		ORDER BY (resolved_at IS NULL) DESC, last_seen_at DESC
		LIMIT $3`, clusterName, activeOnly, limit)
	if err != nil {
		return nil, fmt.Errorf("list alert events: %w", err)
	}
	defer rows.Close()
	out := []*AlertEvent{}
	for rows.Next() {
		event, err := scanAlertEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) InsertAlertNotification(ctx context.Context, n *AlertNotification) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO alert_notifications
			(event_id, rule_id, contact_point_id, status, attempts, last_error, response, sent_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, created_at`,
		n.EventID, n.RuleID, n.ContactPointID, n.Status, n.Attempts, n.LastError, n.Response, n.SentAt).
		Scan(&n.ID, &n.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert alert notification: %w", err)
	}
	return nil
}

func (r *pgClusterRepo) ListAlertNotifications(ctx context.Context, clusterName string, limit int) ([]*AlertNotification, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT n.id, n.event_id, n.rule_id, n.contact_point_id, n.status,
		       n.attempts, n.last_error, n.response, n.sent_at, n.created_at
		FROM alert_notifications n
		LEFT JOIN alert_rules r ON r.id = n.rule_id
		WHERE r.cluster_name = $1
		ORDER BY n.created_at DESC
		LIMIT $2`, clusterName, limit)
	if err != nil {
		return nil, fmt.Errorf("list alert notifications: %w", err)
	}
	defer rows.Close()
	out := []*AlertNotification{}
	for rows.Next() {
		n := &AlertNotification{}
		if err := rows.Scan(&n.ID, &n.EventID, &n.RuleID, &n.ContactPointID, &n.Status,
			&n.Attempts, &n.LastError, &n.Response, &n.SentAt, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func scanAlertContactPoint(row pgx.Row) (*AlertContactPoint, error) {
	cp := &AlertContactPoint{}
	if err := row.Scan(&cp.ID, &cp.Name, &cp.Kind, &cp.Config, &cp.SecretEnc, &cp.Enabled, &cp.CreatedAt, &cp.UpdatedAt); err != nil {
		return nil, err
	}
	return cp, nil
}

func scanAlertRule(row pgx.Row) (*AlertRule, error) {
	rule := &AlertRule{}
	if err := row.Scan(&rule.ID, &rule.ClusterName, &rule.Name, &rule.RuleType, &rule.Source,
		&rule.MetricKey, &rule.Operator, &rule.Threshold, &rule.DurationSeconds,
		&rule.Severity, &rule.WindowSeconds, &rule.Labels, &rule.ContactPointIDs,
		&rule.Enabled, &rule.Beta, &rule.CreatedAt, &rule.UpdatedAt); err != nil {
		return nil, err
	}
	return rule, nil
}

func scanAlertEvent(row pgx.Row) (*AlertEvent, error) {
	event := &AlertEvent{}
	if err := row.Scan(&event.ID, &event.RuleID, &event.ClusterName, &event.DedupeKey,
		&event.Status, &event.Severity, &event.CurrentValue, &event.Threshold,
		&event.Message, &event.FirstSeenAt, &event.LastSeenAt, &event.ResolvedAt,
		&event.Payload); err != nil {
		return nil, err
	}
	return event, nil
}
