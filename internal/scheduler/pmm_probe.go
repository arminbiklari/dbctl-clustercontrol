package scheduler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/pmm"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// pmmCollectorTask is a Maintenance probe that queries PMM/Prometheus for
// per-node host metrics (QPS, CPU, memory, I/O, buffer pool) and stores the
// snapshots in pmm_samples so the UI can read cached metrics without hitting
// PMM on every page load.
//
// If PMM is not configured in AppSettings the probe exits cleanly with 0 rows
// so it stays visible in the Tasks panel without causing errors.
type pmmCollectorTask struct {
	repo     store.ClusterRepo
	cipher   *crypto.Cipher
	interval time.Duration
	log      *logger.Logger
}

// NewPMMCollectorProbe returns a Maintenance task that collects PMM metrics on
// the given interval. cipher may be nil — in that case the probe still runs but
// skips password-protected PMM endpoints.
func NewPMMCollectorProbe(repo store.ClusterRepo, cipher *crypto.Cipher, interval time.Duration, log *logger.Logger) Maintenance {
	return &pmmCollectorTask{repo: repo, cipher: cipher, interval: interval, log: log}
}

func (t *pmmCollectorTask) Key() string            { return "pmm_collector" }
func (t *pmmCollectorTask) DisplayName() string     { return "PMM metrics collector" }
func (t *pmmCollectorTask) Description() string {
	return "Collects per-node host metrics (QPS, CPU, memory, disk I/O, buffer pool) from PMM/Prometheus and caches them in PostgreSQL"
}
func (t *pmmCollectorTask) Type() string                  { return TypeMonitoring }
func (t *pmmCollectorTask) DefaultInterval() time.Duration { return t.interval }

func (t *pmmCollectorTask) Run(ctx context.Context, run *Run) error {
	settings, err := t.repo.GetAppSettings(ctx)
	if err != nil {
		return fmt.Errorf("get app settings: %w", err)
	}
	if settings == nil || !settings.PMMEnabled || settings.PMMAddress == "" {
		run.Log("PMM not configured or disabled — skipping")
		return nil
	}

	password := ""
	if len(settings.PMMPasswordEnc) > 0 && t.cipher != nil {
		if pw, derr := t.cipher.DecryptString(string(settings.PMMPasswordEnc)); derr == nil {
			password = pw
		} else {
			run.Log("PMM password decryption failed — attempting unauthenticated")
		}
	}

	client, err := pmm.New(pmm.Config{
		Address:       settings.PMMAddress,
		Username:      settings.PMMUsername,
		Password:      password,
		TLSSkipVerify: settings.PMMTLSSkipVerify,
	})
	if err != nil {
		return fmt.Errorf("build PMM client: %w", err)
	}

	// Quick connectivity check.
	if cerr := client.TestConnection(ctx); cerr != nil {
		return fmt.Errorf("PMM unreachable (%s): %w", settings.PMMAddress, cerr)
	}

	clusters, err := t.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("list clusters: %w", err)
	}

	now := time.Now()
	var collected int
	for _, sum := range clusters {
		if ctx.Err() != nil {
			break
		}
		cl, err := t.repo.Get(ctx, sum.Name)
		if err != nil {
			run.Log(fmt.Sprintf("[%s] get cluster failed: %s", sum.Name, err))
			continue
		}
		for _, node := range cl.Nodes {
			sample, err := t.collectNode(ctx, client, cl.Name, node, now)
			if err != nil {
				run.Log(fmt.Sprintf("[%s/%s] PMM query failed: %s", cl.Name, node.Hostname, err))
				continue
			}
			if sample == nil {
				run.Log(fmt.Sprintf("[%s/%s] no matching metrics in PMM (check node_name labels)", cl.Name, node.Hostname))
				continue
			}
			if err := t.repo.InsertPMMSample(ctx, sample); err != nil {
				run.Log(fmt.Sprintf("[%s/%s] insert failed: %s", cl.Name, node.Hostname, err))
				continue
			}
			parts := []string{fmt.Sprintf("[%s/%s] collected", cl.Name, node.Hostname)}
			if sample.QPS != nil {
				parts = append(parts, fmt.Sprintf("qps=%.1f", *sample.QPS))
			}
			if sample.CPUBusy != nil {
				parts = append(parts, fmt.Sprintf("cpu=%.0f%%", *sample.CPUBusy*100))
			}
			if sample.MemUsed != nil {
				parts = append(parts, fmt.Sprintf("mem=%.0f%%", *sample.MemUsed*100))
			}
			run.Log(strings.Join(parts, " "))
			run.AddRows(1)
			collected++
		}
	}

	if collected == 0 && len(clusters) > 0 {
		run.Log("no nodes matched in PMM — verify node_name labels match hostnames or IPs")
	}
	return nil
}

func (t *pmmCollectorTask) collectNode(ctx context.Context, client *pmm.Client, clusterName string, node *store.Node, capturedAt time.Time) (*store.PMMSample, error) {
	sel := pmmProbeNodeSelector(node.Hostname, node.Host)
	if sel == "" {
		return nil, nil
	}

	any := false
	query := func(promQL string) *float64 {
		v, err := client.QueryInstant(ctx, promQL)
		if err != nil {
			return nil
		}
		any = true
		return &v
	}

	s := &store.PMMSample{
		ClusterName:  clusterName,
		NodeHostname: node.Hostname,
		CapturedAt:   capturedAt,
	}
	s.QPS = query(fmt.Sprintf(`sum(rate(mysql_global_status_queries{%s}[5m]))`, sel))
	s.ThreadsRunning = query(fmt.Sprintf(`avg(mysql_global_status_threads_running{%s})`, sel))
	s.BufferPoolHitRatio = query(fmt.Sprintf(
		`1 - (sum(rate(mysql_global_status_innodb_buffer_pool_reads{%s}[5m])) / `+
			`sum(rate(mysql_global_status_innodb_buffer_pool_read_requests{%s}[5m])))`, sel, sel))
	s.CPUBusy = query(fmt.Sprintf(`1 - avg(rate(node_cpu_seconds_total{mode="idle",%s}[5m]))`, sel))
	s.MemUsed = query(fmt.Sprintf(
		`1 - (sum(node_memory_MemAvailable_bytes{%s}) / clamp_min(sum(node_memory_MemTotal_bytes{%s}), 1))`, sel, sel))
	s.DiskIOUtil = query(fmt.Sprintf(`max(rate(node_disk_io_time_seconds_total{%s}[5m]))`, sel))

	if !any {
		return nil, nil
	}
	return s, nil
}

// pmmProbeNodeSelector builds a PromQL node_name label matcher for hostname/IP.
// These helpers are local copies of the advisor package's private functions so
// the scheduler package stays independent of the API handler layer.
func pmmProbeNodeSelector(hosts ...string) string {
	seen := map[string]bool{}
	var toks []string
	for _, h := range hosts {
		t := pmmProbeSanitizeToken(h)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		toks = append(toks, t)
	}
	if len(toks) == 0 {
		return ""
	}
	return fmt.Sprintf(`node_name=~".*(%s).*"`, strings.Join(toks, "|"))
}

func pmmProbeSanitizeToken(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			b.WriteRune(r)
		}
	}
	return b.String()
}
