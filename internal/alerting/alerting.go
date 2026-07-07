package alerting

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

type SMTPConfig struct {
	Host            string
	Port            int
	Username        string
	UsernameEnv     string
	PasswordEnv     string
	From            string
	TLSSkipVerify   bool
	ConnectTimeout  time.Duration
	DeliveryTimeout time.Duration
}

type Engine struct {
	repo   store.ClusterRepo
	cipher *crypto.Cipher
	smtp   SMTPConfig
	client *http.Client
	log    *logger.Logger
}

func NewEngine(repo store.ClusterRepo, cipher *crypto.Cipher, smtpCfg SMTPConfig, log *logger.Logger) *Engine {
	timeout := smtpCfg.DeliveryTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Engine{
		repo:   repo,
		cipher: cipher,
		smtp:   smtpCfg,
		client: &http.Client{Timeout: timeout},
		log:    log,
	}
}

func (e *Engine) EvaluateAll(ctx context.Context) (int64, error) {
	clusters, err := e.repo.List(ctx)
	if err != nil {
		return 0, fmt.Errorf("alerting: list clusters: %w", err)
	}
	var rows int64
	for _, cl := range clusters {
		n, err := e.evaluateCluster(ctx, cl.Name)
		rows += n
		if err != nil {
			return rows, err
		}
	}
	return rows, nil
}

func (e *Engine) SendReport(ctx context.Context, rep *store.Report) (int64, error) {
	rules, err := e.repo.ListAlertRules(ctx, rep.ClusterName, true)
	if err != nil {
		return 0, err
	}
	var sent int64
	for _, rule := range rules {
		if rule.RuleType != "report_delivery" {
			continue
		}
		event := &store.AlertEvent{
			RuleID:      rule.ID,
			ClusterName: rule.ClusterName,
			DedupeKey:   fmt.Sprintf("report:%d", rep.ID),
			Status:      "firing",
			Severity:    rule.Severity,
			Message:     fmt.Sprintf("dbctl report #%d generated for %s", rep.ID, rep.ClusterName),
			Payload:     json.RawMessage(fmt.Sprintf(`{"report_id":%d,"report_type":%q}`, rep.ID, rep.ReportType)),
		}
		created, _, err := e.repo.UpsertAlertEvent(ctx, event)
		if err != nil {
			return sent, err
		}
		n, err := e.notify(ctx, rule, created, rep.Payload)
		sent += n
		if err != nil {
			return sent, err
		}
		if err := e.repo.ResolveAlertEvent(ctx, rule.ID, event.DedupeKey); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

func (e *Engine) TestContact(ctx context.Context, cp *store.AlertContactPoint) error {
	rule := &store.AlertRule{ID: uuid.New(), ClusterName: "dbctl", Name: "Contact test", Severity: "info"}
	event := &store.AlertEvent{ID: uuid.New(), Status: "firing", Severity: "info", Message: "dbctl alerting contact point test"}
	_, _, err := e.send(ctx, cp, rule, event, nil)
	return sanitizeDeliveryError(err)
}

func (e *Engine) evaluateCluster(ctx context.Context, clusterName string) (int64, error) {
	rules, err := e.repo.ListAlertRules(ctx, clusterName, true)
	if err != nil {
		return 0, err
	}
	metrics, err := e.latestValues(ctx, clusterName)
	if err != nil {
		return 0, err
	}
	var rows int64
	for _, rule := range rules {
		if rule.RuleType == "report_delivery" {
			continue
		}
		value, ok := metrics[rule.MetricKey]
		if !ok {
			continue
		}
		if rule.Threshold == nil {
			continue
		}
		if rule.RuleType == "query_advisor" {
			window := time.Duration(rule.WindowSeconds) * time.Second
			if window <= 0 {
				window = 5 * time.Minute
			}
			queryMetrics, err := e.queryAdvisorValues(ctx, clusterName, window, allowedSchemasFromLabels(rule.Labels))
			if err != nil {
				return rows, err
			}
			value, ok = queryMetrics[rule.MetricKey]
			if !ok {
				continue
			}
		}
		dedupe := rule.MetricKey
		if compare(value, rule.Operator, *rule.Threshold) {
			payload, _ := json.Marshal(map[string]any{"metric": rule.MetricKey, "value": value, "threshold": *rule.Threshold})
			event := &store.AlertEvent{
				RuleID:       rule.ID,
				ClusterName:  rule.ClusterName,
				DedupeKey:    dedupe,
				Status:       "firing",
				Severity:     rule.Severity,
				CurrentValue: &value,
				Threshold:    rule.Threshold,
				Message:      fmt.Sprintf("%s %s %.2f (current %.2f)", rule.MetricKey, rule.Operator, *rule.Threshold, value),
				Payload:      payload,
			}
			created, inserted, err := e.repo.UpsertAlertEvent(ctx, event)
			if err != nil {
				return rows, err
			}
			rows++
			ready := rule.DurationSeconds <= 0 || time.Since(created.FirstSeenAt) >= time.Duration(rule.DurationSeconds)*time.Second
			notified := false
			if !inserted && rule.DurationSeconds > 0 && ready {
				notified, err = e.repo.HasAlertNotification(ctx, created.ID)
				if err != nil {
					return rows, err
				}
			}
			if ready && (inserted || rule.DurationSeconds > 0) && !notified {
				n, err := e.notify(ctx, rule, created, payload)
				rows += n
				if err != nil {
					return rows, err
				}
			}
		} else if err := e.repo.ResolveAlertEvent(ctx, rule.ID, dedupe); err != nil {
			return rows, err
		}
	}
	return rows, nil
}

func (e *Engine) latestValues(ctx context.Context, clusterName string) (map[string]float64, error) {
	out := map[string]float64{}
	metrics, err := e.repo.LatestMetricsSamples(ctx, clusterName)
	if err != nil {
		return out, err
	}
	var qps, threadsRunning, threadsConnected, slowQueries float64
	for _, m := range metrics {
		if m.QPS != nil {
			qps += *m.QPS
		}
		if m.ThreadsRunning != nil {
			threadsRunning += float64(*m.ThreadsRunning)
		}
		if m.ThreadsConnected != nil {
			threadsConnected += float64(*m.ThreadsConnected)
		}
		if m.SlowQueries != nil {
			slowQueries += float64(*m.SlowQueries)
		}
	}
	out["qps"] = qps
	out["threads_running"] = threadsRunning
	out["threads_connected"] = threadsConnected
	out["slow_queries"] = slowQueries

	status, err := e.repo.LatestNodeStatusSamples(ctx, clusterName)
	if err != nil {
		return out, err
	}
	var reachable, maxLag float64
	for _, s := range status {
		if s.Reachable {
			reachable++
		}
		if s.SecondsBehind != nil && *s.SecondsBehind > int64(maxLag) {
			maxLag = float64(*s.SecondsBehind)
		}
	}
	out["reachable_nodes"] = reachable
	out["replica_lag"] = maxLag
	if len(status) > 0 {
		out["health_percentage"] = reachable / float64(len(status)) * 100
	}

	events, err := e.repo.ListClusterAnomalyEvents(ctx, clusterName, time.Now().Add(-24*time.Hour), true, "", 1000)
	if err == nil {
		out["active_incidents"] = float64(len(events))
		var critical, warning float64
		for _, ev := range events {
			if ev.Severity == "critical" {
				critical++
			}
			if ev.Severity == "warning" {
				warning++
			}
		}
		out["critical_incidents"] = critical
		out["warning_incidents"] = warning
	}

	innodb, err := e.repo.LatestInnoDBSamples(ctx, clusterName)
	if err == nil {
		var worst *float64
		for _, s := range innodb {
			if s.BufferPoolHitRatio == nil {
				continue
			}
			if worst == nil || *s.BufferPoolHitRatio < *worst {
				v := *s.BufferPoolHitRatio
				worst = &v
			}
		}
		if worst != nil {
			out["buffer_pool_hit_ratio"] = *worst
		}
	}

	cluster, err := e.repo.Get(ctx, clusterName)
	if err == nil {
		var critical, warning float64
		for _, node := range cluster.Nodes {
			recs, err := e.repo.ListRecommendations(ctx, clusterName, node.Hostname)
			if err != nil {
				continue
			}
			for _, rec := range recs {
				switch rec.Severity {
				case "critical":
					critical++
				case "warning":
					warning++
				}
			}
		}
		out["advisor_critical_count"] = critical
		out["advisor_warning_count"] = warning
	}
	return out, nil
}

func (e *Engine) queryAdvisorValues(ctx context.Context, clusterName string, window time.Duration, schemas []string) (map[string]float64, error) {
	if window <= 0 {
		window = 5 * time.Minute
	}
	return e.repo.AggregateSlowQueryAlertMetrics(ctx, clusterName, time.Now().Add(-window), schemas)
}

func (e *Engine) notify(ctx context.Context, rule *store.AlertRule, event *store.AlertEvent, extra json.RawMessage) (int64, error) {
	var sent int64
	for _, id := range rule.ContactPointIDs {
		cp, err := e.repo.GetAlertContactPoint(ctx, id)
		if err != nil || !cp.Enabled {
			continue
		}
		status, response, sendErr := e.send(ctx, cp, rule, event, extra)
		now := time.Now()
		n := &store.AlertNotification{
			EventID:        &event.ID,
			RuleID:         &rule.ID,
			ContactPointID: &cp.ID,
			Status:         status,
			Attempts:       1,
			Response:       response,
		}
		if sendErr != nil {
			n.LastError = sanitizeDeliveryError(sendErr).Error()
		} else {
			n.SentAt = &now
		}
		if err := e.repo.InsertAlertNotification(ctx, n); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

func (e *Engine) send(ctx context.Context, cp *store.AlertContactPoint, rule *store.AlertRule, event *store.AlertEvent, extra json.RawMessage) (string, string, error) {
	switch cp.Kind {
	case "webhook", "mattermost":
		return e.sendWebhook(ctx, cp, rule, event, extra)
	case "email":
		return e.sendEmail(ctx, cp, rule, event)
	default:
		return "failed", "", fmt.Errorf("unknown contact point kind %q", cp.Kind)
	}
}

func (e *Engine) sendWebhook(ctx context.Context, cp *store.AlertContactPoint, rule *store.AlertRule, event *store.AlertEvent, extra json.RawMessage) (string, string, error) {
	url, err := e.decryptSecret(cp)
	if err != nil {
		return "failed", "", err
	}
	body := map[string]any{
		"cluster":  rule.ClusterName,
		"rule":     rule.Name,
		"severity": event.Severity,
		"status":   event.Status,
		"message":  event.Message,
		"event_id": event.ID.String(),
	}
	if cp.Kind == "mattermost" {
		body = map[string]any{"text": fmt.Sprintf("[%s] %s: %s", event.Severity, rule.Name, event.Message)}
	}
	if len(extra) > 0 {
		body["extra"] = json.RawMessage(extra)
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "failed", "", fmt.Errorf("invalid webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return "failed", "", sanitizeDeliveryError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "failed", resp.Status, fmt.Errorf("webhook returned %s", resp.Status)
	}
	return "sent", resp.Status, nil
}

type emailConfig struct {
	Recipients []string `json:"recipients"`
}

func (e *Engine) sendEmail(ctx context.Context, cp *store.AlertContactPoint, rule *store.AlertRule, event *store.AlertEvent) (string, string, error) {
	if e.smtp.Host == "" || e.smtp.From == "" {
		return "failed", "", fmt.Errorf("smtp not configured")
	}
	var cfg emailConfig
	if err := json.Unmarshal(cp.Config, &cfg); err != nil {
		return "failed", "", err
	}
	if len(cfg.Recipients) == 0 {
		return "failed", "", fmt.Errorf("email contact has no recipients")
	}
	username := e.smtp.Username
	if username == "" && e.smtp.UsernameEnv != "" {
		username = os.Getenv(e.smtp.UsernameEnv)
	}
	password := ""
	if e.smtp.PasswordEnv != "" {
		password = os.Getenv(e.smtp.PasswordEnv)
	}
	addr := fmt.Sprintf("%s:%d", e.smtp.Host, e.smtp.Port)
	if e.smtp.Port == 0 {
		addr = e.smtp.Host + ":587"
	}
	msg := []byte("To: " + strings.Join(cfg.Recipients, ",") + "\r\n" +
		"Subject: dbctl alert " + rule.Name + "\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\n" +
		event.Message + "\r\n")
	if err := e.sendSMTP(ctx, addr, username, password, cfg.Recipients, msg); err != nil {
		return "failed", "", sanitizeDeliveryError(err)
	}
	return "sent", "smtp accepted", nil
}

func (e *Engine) sendSMTP(ctx context.Context, addr, username, password string, recipients []string, msg []byte) error {
	timeout := e.smtp.DeliveryTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialTimeout := e.smtp.ConnectTimeout
	if dialTimeout <= 0 || dialTimeout > timeout {
		dialTimeout = timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid smtp address")
	}
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if ok {
		_ = conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		if e.smtp.TLSSkipVerify {
			tlsCfg.InsecureSkipVerify = true
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if username != "" || password != "" {
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(smtp.PlainAuth("", username, password, host)); err != nil {
				return err
			}
		}
	}
	if err := c.Mail(e.smtp.From); err != nil {
		return err
	}
	for _, rcpt := range recipients {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func sanitizeDeliveryError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if u, parseErr := url.Parse(msg); parseErr == nil && u.Scheme != "" && u.Host != "" {
		return fmt.Errorf("delivery failed for %s endpoint", u.Scheme)
	}
	for _, scheme := range []string{"https://", "http://"} {
		for {
			i := strings.Index(msg, scheme)
			if i < 0 {
				break
			}
			j := i + len(scheme)
			for j < len(msg) && !strings.ContainsRune(" \t\r\n\"')]", rune(msg[j])) {
				j++
			}
			msg = msg[:i] + "[redacted-url]" + msg[j:]
		}
	}
	replacers := []string{"token=", "access_token=", "secret=", "password=", "passwd=", "key=", "hook/"}
	lower := strings.ToLower(msg)
	for _, marker := range replacers {
		for {
			i := strings.Index(lower, marker)
			if i < 0 {
				break
			}
			start := i + len(marker)
			end := start
			for end < len(msg) && !strings.ContainsRune("& \t\r\n\"')]", rune(msg[end])) {
				end++
			}
			msg = msg[:start] + "[redacted]" + msg[end:]
			lower = strings.ToLower(msg)
		}
	}
	if strings.TrimSpace(msg) == "" {
		msg = "delivery failed"
	}
	return fmt.Errorf("%s", msg)
}

func (e *Engine) decryptSecret(cp *store.AlertContactPoint) (string, error) {
	if len(cp.SecretEnc) == 0 {
		return "", fmt.Errorf("contact point secret not set")
	}
	if e.cipher == nil {
		return "", fmt.Errorf("encryption key not configured")
	}
	return e.cipher.DecryptString(string(cp.SecretEnc))
}

func compare(value float64, op string, threshold float64) bool {
	switch op {
	case ">":
		return value > threshold
	case ">=":
		return value >= threshold
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	case "==":
		return value == threshold
	case "!=":
		return value != threshold
	default:
		return false
	}
}

func allowedSchemasFromLabels(labels json.RawMessage) []string {
	if len(labels) == 0 {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(labels, &raw); err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" {
			seen[v] = struct{}{}
		}
	}
	if v, ok := raw["schema"].(string); ok {
		add(v)
	}
	if v, ok := raw["schemas"].([]any); ok {
		for _, item := range v {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for schema := range seen {
		out = append(out, schema)
	}
	return out
}
