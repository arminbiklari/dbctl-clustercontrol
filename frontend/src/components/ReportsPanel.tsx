import { useMemo, useState, type ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { reportsAPI } from '@/api/endpoints';
import type { Report } from '@/types';
import { useAuthStore } from '@/stores/auth';
import { hasRole } from '@/utils/roles';

import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Chip from '@mui/material/Chip';
import Divider from '@mui/material/Divider';
import Drawer from '@mui/material/Drawer';
import IconButton from '@mui/material/IconButton';
import LinearProgress from '@mui/material/LinearProgress';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import Assessment from '@mui/icons-material/Assessment';
import Close from '@mui/icons-material/Close';
import PlayArrow from '@mui/icons-material/PlayArrow';
import Refresh from '@mui/icons-material/Refresh';

interface Props {
  cluster: string;
}

function fmtDate(iso?: string) {
  if (!iso) return '-';
  return new Date(iso).toLocaleString();
}

function fmtNum(v: unknown) {
  if (typeof v !== 'number') return '-';
  if (Math.abs(v) >= 1000) return v.toLocaleString(undefined, { maximumFractionDigits: 0 });
  return v.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

function payloadNumber(payload: Record<string, unknown>, key: string) {
  return typeof payload[key] === 'number' ? payload[key] as number : 0;
}

function payloadMaybeNumber(payload: Record<string, unknown>, key: string) {
  return typeof payload[key] === 'number' ? payload[key] as number : undefined;
}

function payloadObject(payload: Record<string, unknown>, key: string): Record<string, unknown> {
  const value = payload[key];
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

function payloadArray(payload: Record<string, unknown>, key: string): Record<string, unknown>[] {
  const value = payload[key];
  return Array.isArray(value) ? value.filter(v => v && typeof v === 'object') as Record<string, unknown>[] : [];
}

function textValue(row: Record<string, unknown>, key: string) {
  const v = row[key];
  return typeof v === 'string' ? v : '';
}

function MetricCard({ label, value, tone }: { label: string; value: string | number; tone?: string }) {
  return (
    <Card>
      <CardContent sx={{ py: 2 }}>
        <Typography variant="caption" color="text.secondary">{label}</Typography>
        <Typography variant="h5" sx={{ color: tone ?? 'text.primary', mt: 0.5 }}>{value}</Typography>
      </CardContent>
    </Card>
  );
}

function DetailCard({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card sx={{ mb: 2 }}>
      <CardContent>
        <Typography variant="subtitle2" sx={{ mb: 1 }}>{title}</Typography>
        {children}
      </CardContent>
    </Card>
  );
}

function ReportDetail({ report, onClose }: { report: Report | null; onClose: () => void }) {
  const payload = (report?.payload ?? {}) as Record<string, unknown>;
  const nodeHealth = payloadObject(payload, 'node_health');
  const repl = payloadObject(payload, 'replication');
  const load = payloadObject(payload, 'mysql_load');
  const scheduler = payloadObject(payload, 'scheduler');
  const anomalies = payloadArray(payloadObject(payload, 'anomalies'), 'details');
  const nodes = payloadArray(nodeHealth, 'nodes');
  const replicas = payloadArray(repl, 'replica_details');
  const schedulerFailures = payloadArray(scheduler, 'failures');
  const slowQueries = payloadMaybeNumber(load, 'slow_queries');

  return (
    <Drawer
      anchor="right"
      open={!!report}
      onClose={onClose}
      slotProps={{ paper: { sx: { width: { xs: '100vw', sm: 720 }, bgcolor: '#0d0f18', borderLeft: '1px solid #1e2130' } } }}
    >
      <Box sx={{ display: 'flex', alignItems: 'center', px: 2, py: 1.5, borderBottom: '1px solid #1e2130' }}>
        <Assessment sx={{ color: 'text.secondary', mr: 1.5, fontSize: 20 }} />
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="subtitle2">Report #{report?.id}</Typography>
          <Typography variant="caption" color="text.secondary">
            {fmtDate(report?.period_start)} - {fmtDate(report?.period_end)}
          </Typography>
        </Box>
        <IconButton size="small" onClick={onClose} sx={{ color: 'text.secondary' }}>
          <Close fontSize="small" />
        </IconButton>
      </Box>

      <Box sx={{ p: 2, overflowY: 'auto' }}>
        <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 1.5, mb: 2 }}>
          <MetricCard label="Nodes" value={payloadNumber(payload, 'total_nodes')} />
          <MetricCard label="Active anomalies" value={payloadNumber(payload, 'active_anomalies')} tone={payloadNumber(payload, 'active_anomalies') > 0 ? '#ef4444' : '#22c55e'} />
          <MetricCard label="Reachable" value={payloadNumber(nodeHealth, 'reachable')} />
          <MetricCard label="Unknown" value={payloadNumber(nodeHealth, 'unknown')} tone={payloadNumber(nodeHealth, 'unknown') ? '#f59e0b' : '#22c55e'} />
          <MetricCard label="Lagging replicas" value={payloadNumber(repl, 'lagging_replicas')} tone={payloadNumber(repl, 'lagging_replicas') ? '#f59e0b' : '#22c55e'} />
          <MetricCard label="Scheduler failures" value={payloadNumber(scheduler, 'failed_runs')} tone={payloadNumber(scheduler, 'failed_runs') ? '#ef4444' : '#22c55e'} />
        </Box>

        <DetailCard title="Anomaly details">
          {anomalies.length === 0 ? (
            <Typography variant="body2" color="text.secondary">No anomaly events in this report window.</Typography>
          ) : (
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
              {anomalies.slice(0, 50).map((a) => {
                const active = a.active === true;
                return (
                  <Box key={`${a.id}-${a.node_hostname}-${a.metric}`} sx={{ p: 1.25, border: '1px solid #1e2130', borderRadius: 1 }}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                      <Chip size="small" label={textValue(a, 'severity') || 'info'} variant="outlined" />
                      <Chip size="small" label={active ? 'active' : 'resolved'} color={active ? 'error' : 'default'} variant="outlined" />
                      <Typography variant="body2" sx={{ fontWeight: 700 }}>{textValue(a, 'node_hostname')}</Typography>
                      <Typography variant="body2">{textValue(a, 'metric')} / {textValue(a, 'kind')}</Typography>
                    </Box>
                    <Typography variant="body2" color="text.secondary" sx={{ mt: 0.75 }}>{textValue(a, 'description')}</Typography>
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>
                      Observed {fmtNum(a.observed)}{textValue(a, 'unit') ? ` ${textValue(a, 'unit')}` : ''} · baseline {fmtNum(a.baseline)} · last seen {fmtDate(textValue(a, 'last_seen_at'))}
                    </Typography>
                    {textValue(a, 'assessment') && (
                      <Typography variant="caption" sx={{ color: '#c4b5fd', display: 'block', mt: 0.75 }}>
                        AI assessment available{ textValue(a, 'assessment_model') ? ` · ${textValue(a, 'assessment_model')}` : '' }
                      </Typography>
                    )}
                  </Box>
                );
              })}
              {anomalies.length > 50 && (
                <Typography variant="caption" color="text.secondary">Showing first 50 of {anomalies.length} anomaly events.</Typography>
              )}
            </Box>
          )}
        </DetailCard>

        <DetailCard title="Replication">
          <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
            Replicas: {payloadNumber(repl, 'replicas')} · Max lag: {payloadNumber(repl, 'max_lag_seconds') || '-'}s · Avg lag: {fmtNum(repl.avg_lag_seconds)}s · Lag samples: {payloadNumber(repl, 'lagging_samples')}
          </Typography>
          {replicas.length === 0 ? (
            <Typography variant="body2" color="text.secondary">No replica lag samples in this report window.</Typography>
          ) : replicas.map((r) => (
            <Box key={textValue(r, 'hostname')} sx={{ py: 0.75, borderTop: '1px solid #1e2130' }}>
              <Typography variant="body2" sx={{ fontWeight: 600 }}>{textValue(r, 'hostname')}</Typography>
              <Typography variant="caption" color="text.secondary">
                Current {fmtNum(r.current_lag_seconds)}s · max {fmtNum(r.max_lag_seconds)}s · p95 {fmtNum(r.p95_lag_seconds)}s · lagging samples {payloadNumber(r, 'lagging_samples')} · thread stops {payloadNumber(r, 'stopped_samples')}
              </Typography>
            </Box>
          ))}
        </DetailCard>

        <DetailCard title="Node health">
          {nodes.length === 0 ? (
            <Typography variant="body2" color="text.secondary">No node status samples in this report window.</Typography>
          ) : nodes.map((n) => (
            <Box key={textValue(n, 'hostname')} sx={{ py: 0.75, borderTop: '1px solid #1e2130' }}>
              <Typography variant="body2" sx={{ fontWeight: 600 }}>{textValue(n, 'hostname')}</Typography>
              <Typography variant="caption" color="text.secondary">
                {textValue(n, 'status')} · availability {fmtNum(n.availability_pct)}% · samples {payloadNumber(n, 'sample_count')} · last seen {fmtDate(textValue(n, 'last_seen_at'))}
              </Typography>
              {textValue(n, 'connect_error') && (
                <Typography variant="caption" color="error" sx={{ display: 'block' }}>{textValue(n, 'connect_error')}</Typography>
              )}
            </Box>
          ))}
        </DetailCard>

        <DetailCard title="MySQL load">
          <Typography variant="body2" color="text.secondary">
            Avg QPS: {fmtNum(load.avg_qps)} · p95 QPS: {fmtNum(load.p95_qps)} · Max running threads: {fmtNum(load.max_threads_running)} · Max connections: {fmtNum(load.max_threads_connected)} · Slow queries: {slowQueries == null ? 'unavailable' : fmtNum(slowQueries)}
          </Typography>
          {payloadNumber(load, 'counter_resets') > 0 && (
            <Typography variant="caption" color="warning.main" sx={{ display: 'block', mt: 0.75 }}>
              Slow query counter reset detected on {payloadNumber(load, 'counter_resets')} node(s); delta may be partial.
            </Typography>
          )}
        </DetailCard>

        <DetailCard title="Scheduler">
          <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
            Scope: {textValue(scheduler, 'scope') || 'global'} · runs: {payloadNumber(scheduler, 'recent_runs')} · failures: {payloadNumber(scheduler, 'failed_runs')}
          </Typography>
          {schedulerFailures.length === 0 ? (
            <Typography variant="body2" color="text.secondary">No scheduler failures in this report window.</Typography>
          ) : schedulerFailures.map((f, i) => (
            <Box key={`${f.probe_key}-${f.started_at}-${i}`} sx={{ py: 0.75, borderTop: '1px solid #1e2130' }}>
              <Typography variant="body2" sx={{ fontWeight: 600 }}>{textValue(f, 'probe_key')}</Typography>
              <Typography variant="caption" color="text.secondary">{fmtDate(textValue(f, 'started_at'))} · {textValue(f, 'error') || 'failed'}</Typography>
            </Box>
          ))}
        </DetailCard>

        <Card>
          <CardContent>
            <Box component="details">
              <Typography component="summary" variant="subtitle2" sx={{ cursor: 'pointer' }}>Raw payload</Typography>
              <Box component="pre" sx={{ mt: 1, fontSize: 12, color: '#94a3b8', whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                {JSON.stringify(payload, null, 2)}
              </Box>
            </Box>
          </CardContent>
        </Card>
      </Box>
    </Drawer>
  );
}

export default function ReportsPanel({ cluster }: Props) {
  const qc = useQueryClient();
  const { user } = useAuthStore();
  const [selected, setSelected] = useState<Report | null>(null);
  const canRun = hasRole(user?.role, 'operator');

  const { data: reports = [], isLoading, isError, refetch } = useQuery({
    queryKey: ['cluster-reports', cluster],
    queryFn: () => reportsAPI.listCluster(cluster, 100),
    refetchInterval: 30_000,
  });

  const latest = reports[0];
  const latestPayload = useMemo(() => (latest?.payload ?? {}) as Record<string, unknown>, [latest]);
  const latestScheduler = useMemo(() => payloadObject(latestPayload, 'scheduler'), [latestPayload]);

  const runMut = useMutation({
    mutationFn: () => reportsAPI.runCluster(cluster),
    onSuccess: (report) => {
      qc.invalidateQueries({ queryKey: ['cluster-reports', cluster] });
      setSelected(report);
    },
  });

  const cards = useMemo(() => ([
    { label: 'Latest nodes', value: payloadNumber(latestPayload, 'total_nodes') },
    { label: 'Active anomalies', value: payloadNumber(latestPayload, 'active_anomalies'), tone: payloadNumber(latestPayload, 'active_anomalies') > 0 ? '#ef4444' : '#22c55e' },
    { label: 'Lag samples', value: payloadNumber(latestPayload, 'lag_incidents'), tone: payloadNumber(latestPayload, 'lag_incidents') > 0 ? '#f59e0b' : '#22c55e' },
    { label: 'Scheduler failures', value: payloadNumber(latestScheduler, 'failed_runs'), tone: payloadNumber(latestScheduler, 'failed_runs') > 0 ? '#ef4444' : '#22c55e' },
  ]), [latestPayload, latestScheduler]);

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
      <Card>
        <CardContent sx={{ display: 'flex', alignItems: 'center', gap: 2 }}>
          <Assessment sx={{ color: 'text.secondary' }} />
          <Box sx={{ flex: 1 }}>
            <Typography variant="subtitle2" color="text.secondary">Reports</Typography>
            <Typography variant="caption" color="text.secondary">
              Rolling 30-day operational summaries scoped to this cluster.
            </Typography>
          </Box>
          <Tooltip title="Refresh">
            <IconButton size="small" onClick={() => refetch()} sx={{ color: 'text.secondary' }}>
              <Refresh fontSize="small" />
            </IconButton>
          </Tooltip>
          {canRun && (
            <Button
              size="small"
              variant="outlined"
              startIcon={<PlayArrow />}
              disabled={runMut.isPending}
              onClick={() => runMut.mutate()}
            >
              Run now
            </Button>
          )}
        </CardContent>
      </Card>

      {isLoading ? (
        <LinearProgress />
      ) : isError ? (
        <Card><CardContent><Typography color="error">Failed to load reports.</Typography></CardContent></Card>
      ) : reports.length === 0 ? (
        <Card>
          <CardContent sx={{ py: 6, textAlign: 'center' }}>
            <Assessment sx={{ color: 'text.secondary', fontSize: 42, mb: 1 }} />
            <Typography variant="body2" color="text.secondary">
              No reports yet. Run a cluster report from this page or wait for scheduler cadence.
            </Typography>
          </CardContent>
        </Card>
      ) : (
        <>
          <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: 2 }}>
            {cards.map(c => <MetricCard key={c.label} label={c.label} value={c.value} tone={c.tone} />)}
          </Box>

          <Card>
            <CardContent sx={{ p: '0 !important' }}>
              {reports.map((report, i) => (
                <Box key={report.id}>
                  <Box
                    onClick={() => setSelected(report)}
                    sx={{ px: 2, py: 1.5, display: 'grid', gridTemplateColumns: '1fr 140px 150px', gap: 2, alignItems: 'center', cursor: 'pointer', '&:hover': { bgcolor: '#0f1117' } }}
                  >
                    <Box>
                      <Typography variant="body2" sx={{ fontWeight: 600 }}>Report #{report.id}</Typography>
                      <Typography variant="caption" color="text.secondary">
                        {fmtDate(report.period_start)} - {fmtDate(report.period_end)}
                      </Typography>
                    </Box>
                    <Chip size="small" label={report.report_type} variant="outlined" />
                    <Typography variant="caption" color="text.secondary">{fmtDate(report.generated_at)}</Typography>
                  </Box>
                  {i < reports.length - 1 && <Divider sx={{ borderColor: '#14161f' }} />}
                </Box>
              ))}
            </CardContent>
          </Card>
        </>
      )}

      <ReportDetail report={selected} onClose={() => setSelected(null)} />
    </Box>
  );
}
