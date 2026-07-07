import { useMemo, useState, type ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  Area, AreaChart, Bar, BarChart, CartesianGrid, Cell, Legend, Line, LineChart,
  Pie, PieChart, ResponsiveContainer, Tooltip, XAxis, YAxis,
} from 'recharts';
import { insightsAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import type {
  AuthInsightResponse, InsightGrowthResponse, InsightRange, InsightSlowQuery,
  Job, MetricNodeSeries, ScheduledRun,
} from '@/types';
import Box from '@mui/material/Box';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Chip from '@mui/material/Chip';
import LinearProgress from '@mui/material/LinearProgress';
import Typography from '@mui/material/Typography';
import AlertTriangle from '@mui/icons-material/WarningAmber';
import BarChartIcon from '@mui/icons-material/BarChart';
import CheckCircle from '@mui/icons-material/CheckCircle';
import Lock from '@mui/icons-material/Lock';
import PlayCircle from '@mui/icons-material/PlayCircle';
import QueryStats from '@mui/icons-material/QueryStats';
import Speed from '@mui/icons-material/Speed';
import Storage from '@mui/icons-material/Storage';
import SyncAlt from '@mui/icons-material/SyncAlt';
import TableChart from '@mui/icons-material/TableChart';
import Timeline from '@mui/icons-material/Timeline';
import Troubleshoot from '@mui/icons-material/Troubleshoot';

interface Props {
  cluster: string;
}

type InsightTab = 'overview' | 'workload' | 'replication' | 'innodb' | 'queries' | 'operations' | 'growth' | 'security';

const ranges: InsightRange[] = ['1h', '3h', '12h', '24h', '7d', '30d'];
const tabs: Array<{ key: InsightTab; label: string }> = [
  { key: 'overview', label: 'Overview' },
  { key: 'workload', label: 'Workload' },
  { key: 'replication', label: 'Replication' },
  { key: 'innodb', label: 'InnoDB' },
  { key: 'queries', label: 'Queries' },
  { key: 'operations', label: 'Operations' },
  { key: 'growth', label: 'Growth' },
  { key: 'security', label: 'Security' },
];
const colors = ['#4f8ef7', '#22c55e', '#f59e0b', '#ef4444', '#a78bfa', '#38bdf8'];

type MetricCardDef = {
  label: string;
  value: string;
  sub?: string;
  tone?: string;
  icon?: ReactNode;
};

function fmtNum(v?: number, digits = 1) {
  if (v == null || Number.isNaN(v)) return '-';
  if (Math.abs(v) >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`;
  if (Math.abs(v) >= 1000) return `${(v / 1000).toFixed(1)}k`;
  return v.toLocaleString(undefined, { maximumFractionDigits: digits });
}

function fmtMetricValue(metric: keyof MetricNodeSeries['points'][number], v?: number, unit?: string) {
  if (v == null || Number.isNaN(v)) return '-';
  if (metric === 'replica_lag') return `${Math.round(v)}${unit ?? 's'}`;
  if (metric === 'buffer_pool_hit_ratio') return `${fmtNum(v, 2)}${unit ?? '%'}`;
  if (metric === 'rows_read' || metric === 'rows_inserted' || metric === 'rows_updated' || metric === 'rows_deleted'
    || metric === 'rows_read_delta' || metric === 'rows_inserted_delta' || metric === 'rows_updated_delta' || metric === 'rows_deleted_delta') {
    return fmtNum(v, 2);
  }
  if (metric === 'deadlocks' || metric === 'deadlocks_delta' || metric === 'threads_connected' || metric === 'threads_running'
    || metric === 'slow_queries' || metric === 'slow_queries_delta') {
    return fmtNum(v, 0);
  }
  return `${fmtNum(v, 2)}${unit ?? ''}`;
}

function fmtMs(v?: number) {
  if (v == null || Number.isNaN(v)) return '-';
  return `${fmtNum(v, 2)} ms`;
}

function fmtTime(ts: string) {
  const d = new Date(ts);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

function fmtBytes(v?: number) {
  if (v == null || Number.isNaN(v)) return '-';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let n = Math.abs(v);
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${v < 0 ? '-' : ''}${n.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

function latestPoint(series: MetricNodeSeries[], metric: keyof MetricNodeSeries['points'][number]) {
  let value = 0;
  let seen = false;
  for (const s of series) {
    const p = [...s.points].reverse().find((point) => typeof point[metric] === 'number');
    if (p && typeof p[metric] === 'number') {
      value += p[metric] as number;
      seen = true;
    }
  }
  return seen ? value : undefined;
}

function flattenSeries(series: MetricNodeSeries[], metric: keyof MetricNodeSeries['points'][number]) {
  const byTS = new Map<string, Record<string, number | string>>();
  for (const s of series) {
    for (const p of s.points) {
      if (typeof p[metric] !== 'number') continue;
      const row = byTS.get(p.ts) ?? { ts: p.ts, label: fmtTime(p.ts) };
      row[s.node_hostname] = p[metric] as number;
      byTS.set(p.ts, row);
    }
  }
  return [...byTS.values()].sort((a, b) => String(a.ts).localeCompare(String(b.ts)));
}

function nodeBars(series: MetricNodeSeries[], metric: keyof MetricNodeSeries['points'][number]) {
  return series.map((s) => {
    const p = [...s.points].reverse().find((point) => typeof point[metric] === 'number');
    return { node: s.node_hostname, value: p ? Number(p[metric] ?? 0) : 0 };
  });
}

function growthTables(growth?: InsightGrowthResponse) {
  return Array.isArray(growth?.tables) ? growth.tables : [];
}

function MetricCard({ label, value, sub, tone, icon }: {
  label: string; value: string; sub?: string; tone?: string; icon?: ReactNode;
}) {
  return (
    <Card>
      <CardContent sx={{ py: 2 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
          <Typography variant="caption" color="text.secondary">{label}</Typography>
          {icon && <Box sx={{ color: tone ?? 'text.secondary', display: 'flex', '& .MuiSvgIcon-root': { fontSize: 18 } }}>{icon}</Box>}
        </Box>
        <Typography variant="h5" sx={{ mt: 0.5, color: tone ?? 'text.primary', fontWeight: 700 }}>{value}</Typography>
        {sub && <Typography variant="caption" color="text.secondary">{sub}</Typography>}
      </CardContent>
    </Card>
  );
}

function Panel({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <Card>
      <CardContent>
        <Typography variant="subtitle2" color="text.secondary">{title}</Typography>
        {subtitle && <Typography variant="caption" color="text.secondary">{subtitle}</Typography>}
        <Box sx={{ mt: 2, minHeight: 220 }}>{children}</Box>
      </CardContent>
    </Card>
  );
}

function EmptyChart({ message = 'No samples in selected range.' }: { message?: string }) {
  return (
    <Box sx={{ height: 220, display: 'flex', alignItems: 'center', justifyContent: 'center', color: 'text.secondary', fontSize: 13 }}>
      {message}
    </Box>
  );
}

function MultiLineChart({ series, metric, unit }: { series: MetricNodeSeries[]; metric: keyof MetricNodeSeries['points'][number]; unit?: string }) {
  const data = useMemo(() => flattenSeries(series, metric), [series, metric]);
  if (data.length === 0) return <EmptyChart />;
  return (
    <ResponsiveContainer width="100%" height={240}>
      <LineChart data={data}>
        <CartesianGrid stroke="#1e293b" />
        <XAxis dataKey="label" stroke="#64748b" fontSize={11} minTickGap={30} />
        <YAxis stroke="#64748b" fontSize={11} tickFormatter={(v) => fmtMetricValue(metric, Number(v), unit)} />
        <Tooltip
          contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }}
          formatter={(v) => fmtMetricValue(metric, Number(v), unit)}
          labelFormatter={(_, row) => row?.[0]?.payload?.ts ? new Date(row[0].payload.ts).toLocaleString() : ''}
        />
        <Legend />
        {series.map((s, i) => <Line key={s.node_hostname} type="monotone" dataKey={s.node_hostname} stroke={colors[i % colors.length]} dot={false} strokeWidth={1.8} />)}
      </LineChart>
    </ResponsiveContainer>
  );
}

function NodeBarChart({ series, metric }: { series: MetricNodeSeries[]; metric: keyof MetricNodeSeries['points'][number] }) {
  const data = useMemo(() => nodeBars(series, metric), [series, metric]);
  if (data.length === 0) return <EmptyChart />;
  return (
    <ResponsiveContainer width="100%" height={220}>
      <BarChart data={data}>
        <CartesianGrid stroke="#1e293b" />
        <XAxis dataKey="node" stroke="#64748b" fontSize={11} />
        <YAxis stroke="#64748b" fontSize={11} tickFormatter={(v) => fmtMetricValue(metric, Number(v))} />
        <Tooltip contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }} formatter={(v) => fmtMetricValue(metric, Number(v))} />
        <Bar dataKey="value" fill="#4f8ef7" radius={[4, 4, 0, 0]} />
      </BarChart>
    </ResponsiveContainer>
  );
}

function QueryContext({ cluster, series }: { cluster: string; series: MetricNodeSeries[] }) {
  const qps = latestPoint(series, 'qps');
  const slow = latestPoint(series, 'slow_queries_delta');
  return (
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', lg: '1fr 1fr' }, gap: 2 }}>
      <Panel title="Query Throughput" subtitle="Cluster QPS by node">
        <MultiLineChart series={series} metric="qps" />
      </Panel>
      <Card>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">Query Analysis Entry Point</Typography>
          <Typography variant="body2" sx={{ mt: 2, color: 'text.primary' }}>
            Current workload is {fmtNum(qps, 0)} qps with {fmtNum(slow, 0)} new slow queries in latest sampled bucket.
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mt: 1.5 }}>
            Digest-level latency, schema grouping, no-index flags and query samples live in Advisor / Query Analytics.
          </Typography>
          <Box sx={{ mt: 2 }}>
            <RouterLink to={`/${cluster}/advisor`} style={{ color: '#4f8ef7', fontSize: 13 }}>
              Open Query Analytics
            </RouterLink>
          </Box>
        </CardContent>
      </Card>
    </Box>
  );
}

function StatusChip({ status }: { status: string }) {
  const tone: 'default' | 'error' | 'info' | 'success' = status === 'failed'
    ? 'error'
    : status === 'running'
      ? 'info'
      : status === 'done' || status === 'ok'
        ? 'success'
        : 'default';
  return <Chip size="small" color={tone === 'default' ? undefined : tone} variant="outlined" label={status} />;
}

function tabKpis(args: {
  activeTab: InsightTab;
  isAdmin: boolean;
  overview?: Awaited<ReturnType<typeof insightsAPI.overview>>;
  series: MetricNodeSeries[];
  slowQueries: InsightSlowQuery[];
  growth?: InsightGrowthResponse;
  failedOps: number;
  auth?: AuthInsightResponse;
}): MetricCardDef[] {
  const { activeTab, isAdmin, overview, series, slowQueries, growth, failedOps, auth } = args;
  const qps = latestPoint(series, 'qps');
  const conns = latestPoint(series, 'threads_connected');
  const running = latestPoint(series, 'threads_running');
  const slowDelta = latestPoint(series, 'slow_queries_delta');
  const bpHit = latestPoint(series, 'buffer_pool_hit_ratio');
  const deadlocksDelta = latestPoint(series, 'deadlocks_delta');
  const rowsReadDelta = latestPoint(series, 'rows_read_delta');
  const rowsInsertedDelta = latestPoint(series, 'rows_inserted_delta');
  const rowsUpdatedDelta = latestPoint(series, 'rows_updated_delta');
  const rowsDeletedDelta = latestPoint(series, 'rows_deleted_delta');
  const topSlowLatency = slowQueries[0]?.max_latency_ms ?? slowQueries[0]?.avg_latency_ms ?? slowQueries[0]?.total_latency_ms;
  const tables = growthTables(growth);
  const topGrowth = tables[0]?.growth_bytes;
  const lag = overview?.health.max_replica_lag;
  const base: MetricCardDef[] = [
    { label: 'Health', value: `${fmtNum(overview?.health.health_percentage, 0)}%`, sub: `${overview?.health.reachable_nodes ?? 0}/${overview?.health.total_nodes ?? 0} nodes reachable`, tone: (overview?.health.health_percentage ?? 0) >= 100 ? '#22c55e' : '#f59e0b', icon: <CheckCircle /> },
    { label: 'QPS', value: fmtNum(qps, 0), sub: 'cluster aggregate', tone: '#4f8ef7', icon: <Speed /> },
    { label: 'Connections', value: fmtNum(conns, 0), sub: `${fmtNum(running, 0)} running`, icon: <Timeline /> },
    { label: 'Replica Lag', value: `${fmtNum(lag, 0)}s`, sub: 'max latest lag', tone: (lag ?? 0) > 30 ? '#ef4444' : '#22c55e', icon: <SyncAlt /> },
    { label: 'Incidents', value: String(overview?.health.active_incidents ?? 0), sub: `${overview?.health.critical_incidents ?? 0} critical`, tone: (overview?.health.active_incidents ?? 0) > 0 ? '#ef4444' : '#22c55e', icon: <AlertTriangle /> },
  ];

  switch (activeTab) {
    case 'workload':
      return [
        { label: 'QPS', value: fmtNum(qps, 0), sub: 'cluster aggregate', tone: '#4f8ef7', icon: <Speed /> },
        { label: 'Connections', value: fmtNum(conns, 0), sub: 'connected threads', icon: <Timeline /> },
        { label: 'Running', value: fmtNum(running, 0), sub: 'active executor threads', icon: <BarChartIcon /> },
        { label: 'Slow Query Counter', value: fmtNum(slowDelta, 0), sub: 'SHOW GLOBAL STATUS delta', tone: (slowDelta ?? 0) > 0 ? '#f59e0b' : '#22c55e', icon: <Troubleshoot /> },
      ];
    case 'replication':
      return [
        { label: 'Replica Lag', value: `${fmtNum(lag, 0)}s`, sub: 'max latest lag', tone: (lag ?? 0) > 30 ? '#ef4444' : '#22c55e', icon: <SyncAlt /> },
        { label: 'Health', value: `${fmtNum(overview?.health.health_percentage, 0)}%`, sub: `${overview?.health.reachable_nodes ?? 0}/${overview?.health.total_nodes ?? 0} nodes reachable`, tone: (overview?.health.health_percentage ?? 0) >= 100 ? '#22c55e' : '#f59e0b', icon: <CheckCircle /> },
      ];
    case 'innodb':
      return [
        { label: 'Buffer Pool Hit', value: `${fmtNum(bpHit, 2)}%`, sub: 'latest aggregate', tone: (bpHit ?? 100) < 95 ? '#f59e0b' : '#22c55e', icon: <Storage /> },
        { label: 'InnoDB Rows Read', value: fmtNum(rowsReadDelta, 0), sub: 'engine row-counter delta', icon: <BarChartIcon /> },
        { label: 'InnoDB Rows Written', value: fmtNum((rowsInsertedDelta ?? 0) + (rowsUpdatedDelta ?? 0) + (rowsDeletedDelta ?? 0), 0), sub: 'insert/update/delete row-counter delta', icon: <TableChart /> },
        { label: 'Deadlocks', value: fmtNum(deadlocksDelta, 0), sub: 'new in latest bucket', tone: (deadlocksDelta ?? 0) > 0 ? '#ef4444' : '#22c55e', icon: <AlertTriangle /> },
      ];
    case 'queries':
      return [
        { label: 'Slow Query Counter', value: fmtNum(slowDelta, 0), sub: 'SHOW GLOBAL STATUS delta', tone: (slowDelta ?? 0) > 0 ? '#f59e0b' : '#22c55e', icon: <Troubleshoot /> },
        { label: 'Worst Digest Latency', value: fmtMs(topSlowLatency), sub: slowQueries[0]?.node_hostname ?? 'no snapshots', tone: (topSlowLatency ?? 0) > 1000 ? '#f59e0b' : '#22c55e', icon: <QueryStats /> },
        { label: 'Digest Samples', value: fmtNum(slowQueries.length, 0), sub: 'ranked snapshots', icon: <BarChartIcon /> },
      ];
    case 'operations':
      return [
        { label: 'Operations', value: String(failedOps), sub: 'failed jobs/runs in latest window', tone: failedOps > 0 ? '#ef4444' : '#22c55e', icon: <PlayCircle /> },
        { label: 'Incidents', value: String(overview?.health.active_incidents ?? 0), sub: `${overview?.health.critical_incidents ?? 0} critical`, tone: (overview?.health.active_incidents ?? 0) > 0 ? '#ef4444' : '#22c55e', icon: <AlertTriangle /> },
      ];
    case 'growth':
      return [
        { label: 'Table Growth', value: fmtBytes(topGrowth), sub: tables[0] ? `${tables[0].schema_name}.${tables[0].table_name}` : growth?.empty_reason ?? 'no growth samples', tone: (topGrowth ?? 0) > 0 ? '#22c55e' : undefined, icon: <TableChart /> },
        { label: 'Snapshots', value: fmtNum(growth?.coverage?.sample_count, 0), sub: `${fmtNum(growth?.coverage?.table_count, 0)} tables covered`, icon: <Storage /> },
      ];
    case 'security':
      return isAdmin ? [
        { label: 'Login Failures', value: String(auth?.failed_attempts ?? 0), sub: `${auth?.total_attempts ?? 0} login attempts`, tone: (auth?.failed_attempts ?? 0) > 0 ? '#ef4444' : '#22c55e', icon: <Lock /> },
        { label: 'Refresh Errors', value: String(auth?.refresh_errors ?? 0), sub: 'session refresh excluded from login chart', tone: (auth?.refresh_errors ?? 0) > 0 ? '#f59e0b' : '#22c55e', icon: <AlertTriangle /> },
      ] : base;
    default:
      return [
        ...base.slice(0, 3),
        { label: 'Slow Query Counter', value: fmtNum(slowDelta, 0), sub: 'SHOW GLOBAL STATUS delta', tone: (slowDelta ?? 0) > 0 ? '#f59e0b' : '#22c55e', icon: <Troubleshoot /> },
        { label: 'Worst Digest Latency', value: fmtMs(topSlowLatency), sub: slowQueries[0]?.node_hostname ?? 'no snapshots', tone: (topSlowLatency ?? 0) > 1000 ? '#f59e0b' : '#22c55e', icon: <QueryStats /> },
        { label: 'Table Growth', value: fmtBytes(topGrowth), sub: tables[0] ? `${tables[0].schema_name}.${tables[0].table_name}` : 'no growth samples', tone: (topGrowth ?? 0) > 0 ? '#22c55e' : undefined, icon: <TableChart /> },
        { label: 'Operations', value: String(failedOps), sub: 'failed jobs/runs in latest window', tone: failedOps > 0 ? '#ef4444' : '#22c55e', icon: <PlayCircle /> },
        ...(isAdmin ? [{ label: 'Login Failures', value: String(auth?.failed_attempts ?? 0), sub: `${auth?.total_attempts ?? 0} login attempts`, tone: (auth?.failed_attempts ?? 0) > 0 ? '#ef4444' : '#22c55e', icon: <Lock /> }] : []),
        ...base.slice(3),
      ];
  }
}

function SlowQueriesContext({ queries }: { queries: InsightSlowQuery[] }) {
  const chartData = queries.map((q) => ({
    name: q.schema_name ? `${q.schema_name}.${q.node_hostname}` : q.node_hostname,
    latency: q.max_latency_ms ?? q.avg_latency_ms ?? q.total_latency_ms ?? 0,
  }));
  return (
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '0.95fr 1.2fr' }, gap: 2 }}>
      <Panel title="Top Latency Digests" subtitle="Latest persisted performance_schema digest snapshots, ranked by worst latency">
        {chartData.length ? (
          <ResponsiveContainer width="100%" height={240}>
            <BarChart data={chartData} layout="vertical" margin={{ left: 20 }}>
              <CartesianGrid stroke="#1e293b" />
              <XAxis type="number" stroke="#64748b" fontSize={11} tickFormatter={(v) => `${fmtNum(Number(v), 0)} ms`} />
              <YAxis type="category" dataKey="name" stroke="#64748b" fontSize={11} width={110} />
              <Tooltip contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }} />
              <Bar dataKey="latency" fill="#f59e0b" radius={[0, 4, 4, 0]} />
            </BarChart>
          </ResponsiveContainer>
        ) : <EmptyChart />}
      </Panel>
      <Card>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">Digest Details</Typography>
          <Box sx={{ mt: 1.5, display: 'flex', flexDirection: 'column', gap: 1 }}>
            {queries.length === 0 && <Typography variant="body2" color="text.secondary">No digest snapshots in selected range.</Typography>}
            {queries.map((q) => (
              <Box key={`${q.node_hostname}-${q.digest}`} sx={{ border: '1px solid #1e2130', borderRadius: 1, p: 1.25 }}>
                <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap', alignItems: 'center' }}>
                  <Chip size="small" label={q.node_hostname} />
                  {q.schema_name && <Chip size="small" variant="outlined" label={q.schema_name} />}
                  <Typography variant="caption" color="text.secondary">
                    max {fmtMs(q.max_latency_ms)} · avg {fmtMs(q.avg_latency_ms)} · exec {fmtNum(q.exec_count, 0)}
                  </Typography>
                </Box>
                <Typography variant="body2" sx={{ mt: 1, fontFamily: 'monospace', color: 'text.primary', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                  {q.query_sample || q.digest}
                </Typography>
              </Box>
            ))}
          </Box>
        </CardContent>
      </Card>
    </Box>
  );
}

function OperationsContext({ jobs, runs }: { jobs: Job[]; runs: ScheduledRun[] }) {
  return (
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '1fr 1fr' }, gap: 2 }}>
      <Card>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">Latest Operations</Typography>
          <Box sx={{ mt: 1.5, display: 'flex', flexDirection: 'column', gap: 1 }}>
            {jobs.length === 0 && <Typography variant="body2" color="text.secondary">No one-shot jobs recorded for this cluster.</Typography>}
            {jobs.map((job) => (
              <Box key={job.id} sx={{ display: 'grid', gridTemplateColumns: '1fr auto', gap: 1, borderBottom: '1px solid #1e2130', pb: 1 }}>
                <Box>
                  <Typography variant="body2">{job.type}</Typography>
                  <Typography variant="caption" color="text.secondary">{job.id} · {new Date(job.started_at).toLocaleString()}</Typography>
                </Box>
                <StatusChip status={job.status} />
              </Box>
            ))}
          </Box>
        </CardContent>
      </Card>
      <Card>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">Latest Scheduler Runs</Typography>
          <Box sx={{ mt: 1.5, display: 'flex', flexDirection: 'column', gap: 1 }}>
            {runs.length === 0 && <Typography variant="body2" color="text.secondary">No scheduler runs recorded.</Typography>}
            {runs.map((run) => (
              <Box key={run.id} sx={{ display: 'grid', gridTemplateColumns: '1fr auto', gap: 1, borderBottom: '1px solid #1e2130', pb: 1 }}>
                <Box>
                  <Typography variant="body2">{run.probe_key}</Typography>
                  <Typography variant="caption" color="text.secondary">
                    {new Date(run.started_at).toLocaleString()} · {fmtNum(run.rows_written, 0)} rows · {fmtNum(run.nodes_seen, 0)} nodes
                  </Typography>
                </Box>
                <StatusChip status={run.status} />
              </Box>
            ))}
          </Box>
        </CardContent>
      </Card>
    </Box>
  );
}

function GrowthContext({ growth }: { growth?: InsightGrowthResponse }) {
  const tables = growthTables(growth);
  const chartData = tables.map((t) => ({
    name: `${t.schema_name}.${t.table_name}`,
    growth: t.growth_bytes,
  }));
  const coverage = growth?.coverage;
  return (
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '0.95fr 1.2fr' }, gap: 2 }}>
      <Panel title="Top Table Growth" subtitle="Data + index bytes delta from persisted table_stat snapshots">
        {chartData.length ? (
          <ResponsiveContainer width="100%" height={260}>
            <BarChart data={chartData}>
              <CartesianGrid stroke="#1e293b" />
              <XAxis dataKey="name" stroke="#64748b" fontSize={11} minTickGap={18} />
              <YAxis stroke="#64748b" fontSize={11} tickFormatter={(v) => fmtBytes(Number(v))} />
              <Tooltip contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }} formatter={(v) => fmtBytes(Number(v))} />
              <Bar dataKey="growth" fill="#22c55e" radius={[4, 4, 0, 0]} />
            </BarChart>
          </ResponsiveContainer>
        ) : <EmptyChart message={growth?.empty_reason ?? 'No table growth samples in selected range.'} />}
      </Panel>
      <Card>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">Growth Details</Typography>
          {growth && (
            <Typography variant="caption" color="text.secondary">
              Range {growth.range} · {new Date(growth.since).toLocaleString()} to {new Date(growth.until).toLocaleString()}
            </Typography>
          )}
          <Box sx={{ mt: 1.5, display: 'flex', flexDirection: 'column', gap: 1 }}>
            {tables.length === 0 && (
              <Box>
                <Typography variant="body2" color="text.secondary">{growth?.empty_reason ?? 'No table growth samples in selected range.'}</Typography>
                {coverage && (
                  <Typography variant="caption" color="text.secondary">
                    {fmtNum(coverage.sample_count, 0)} snapshots · {fmtNum(coverage.table_count, 0)} tables
                    {coverage.last_sample_at ? ` · last sample ${new Date(coverage.last_sample_at).toLocaleString()}` : ''}
                    {coverage.last_probe_at ? ` · last probe ${new Date(coverage.last_probe_at).toLocaleString()}` : ''}
                  </Typography>
                )}
              </Box>
            )}
            {tables.map((t) => (
              <Box key={`${t.node_hostname}-${t.schema_name}-${t.table_name}`} sx={{ border: '1px solid #1e2130', borderRadius: 1, p: 1.25 }}>
                <Typography variant="body2">{t.schema_name}.{t.table_name}</Typography>
                <Typography variant="caption" color="text.secondary">
                  {t.node_hostname} · {fmtBytes(t.first_bytes)} to {fmtBytes(t.last_bytes)} · delta {fmtBytes(t.growth_bytes)}
                  {typeof t.growth_rows === 'number' ? ` · rows ${fmtNum(t.growth_rows, 0)}` : ''}
                </Typography>
                <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
                  samples {new Date(t.first_seen_at).toLocaleString()} to {new Date(t.last_seen_at).toLocaleString()}
                </Typography>
              </Box>
            ))}
          </Box>
        </CardContent>
      </Card>
    </Box>
  );
}

function SecurityContext({ auth }: { auth?: AuthInsightResponse }) {
  const authRows = auth?.by_user ?? [];
  const prereqs = [
    'Enable MySQL Enterprise Audit, MariaDB audit plugin, or structured error-log collection.',
    'Capture user, host/IP, timestamp and success/failure result for each authentication event.',
    'Grant dbctl collector read access to chosen source or ship normalized logs into dbctl store.',
    'Persist future mysql_auth_events before rendering MySQL authentication charts.',
  ];
  return (
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '1fr 1fr' }, gap: 2 }}>
      <Panel title="dbctl Login Authentication" subtitle="Admin-only auth.login monitoring from audit_log">
        {authRows.length ? (
          <ResponsiveContainer width="100%" height={240}>
            <BarChart data={authRows}>
              <CartesianGrid stroke="#1e293b" />
              <XAxis dataKey="username" stroke="#64748b" fontSize={11} />
              <YAxis stroke="#64748b" fontSize={11} />
              <Tooltip contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }} />
              <Bar dataKey="success" stackId="a" fill="#22c55e" />
              <Bar dataKey="failed" stackId="a" fill="#ef4444" />
            </BarChart>
          </ResponsiveContainer>
        ) : <EmptyChart />}
      </Panel>
      <Card>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">MySQL Authentication Monitoring Prerequisites</Typography>
          <Box component="ul" sx={{ mt: 1.5, pl: 2.25, color: 'text.secondary', fontSize: 13 }}>
            {prereqs.map((item) => <li key={item}>{item}</li>)}
          </Box>
        </CardContent>
      </Card>
      <Card sx={{ gridColumn: { xs: 'auto', xl: '1 / -1' } }}>
        <CardContent>
          <Typography variant="subtitle2" color="text.secondary">Recent Failed Authentication</Typography>
          <Box sx={{ mt: 1.5, display: 'flex', flexDirection: 'column', gap: 1 }}>
            {(auth?.recent_failures ?? []).length === 0 && <Typography variant="body2" color="text.secondary">No failed dbctl login attempts in selected range.</Typography>}
            {(auth?.recent_failures ?? []).map((e) => (
              <Box key={e.id} sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '160px 1fr 140px' }, gap: 1, borderBottom: '1px solid #1e2130', pb: 1 }}>
                <Typography variant="caption" color="text.secondary">{new Date(e.timestamp).toLocaleString()}</Typography>
                <Typography variant="body2">{e.user || '(unknown)'} · {e.action}</Typography>
                <Typography variant="caption" color="text.secondary">{e.ip_address}</Typography>
              </Box>
            ))}
            {(auth?.refresh_errors ?? 0) > 0 && (
              <Typography variant="caption" color="text.secondary">
                {fmtNum(auth?.refresh_errors, 0)} failed session refresh events excluded from login chart.
              </Typography>
            )}
          </Box>
        </CardContent>
      </Card>
    </Box>
  );
}

export default function InsightDashboard({ cluster }: Props) {
  const [range, setRange] = useState<InsightRange>('24h');
  const [activeTab, setActiveTab] = useState<InsightTab>('overview');
  const user = useAuthStore((s) => s.user);
  const isAdmin = user?.role === 'admin';

  const overviewQ = useQuery({
    queryKey: ['insight-overview', cluster, range],
    queryFn: () => insightsAPI.overview(cluster, range),
    refetchInterval: 30_000,
  });
  const tsQ = useQuery({
    queryKey: ['insight-metrics-timeseries', cluster, range],
    queryFn: () => insightsAPI.metricsTimeseries(cluster, range),
    refetchInterval: 60_000,
  });
  const slowQ = useQuery({
    queryKey: ['insight-slow-queries', cluster, range],
    queryFn: () => insightsAPI.slowQueries(cluster, range, 5),
    refetchInterval: 60_000,
  });
  const jobsQ = useQuery({
    queryKey: ['insight-jobs', cluster],
    queryFn: () => insightsAPI.jobs(cluster, 8),
    refetchInterval: 30_000,
  });
  const growthQ = useQuery({
    queryKey: ['insight-growth', cluster, range],
    queryFn: () => insightsAPI.growth(cluster, range, 10),
    refetchInterval: 120_000,
  });
  const authQ = useQuery({
    queryKey: ['insight-auth', range],
    queryFn: () => insightsAPI.auth(range),
    enabled: isAdmin,
    refetchInterval: 60_000,
  });

  const overview = overviewQ.data;
  const series = tsQ.data?.series ?? [];
  const slowQueries = slowQ.data?.queries ?? [];
  const growth = growthQ.data;
  const latestJobs = jobsQ.data?.latest_jobs ?? [];
  const scheduledRuns = jobsQ.data?.scheduled_runs ?? [];
  const bpHit = latestPoint(series, 'buffer_pool_hit_ratio');
  const deadlocks = latestPoint(series, 'deadlocks_delta');
  const failedOps = (jobsQ.data?.failed_jobs ?? 0) + (jobsQ.data?.failed_runs ?? 0);
  const loading = overviewQ.isLoading || tsQ.isLoading || slowQ.isLoading || jobsQ.isLoading || growthQ.isLoading || authQ.isLoading;
  const visibleTabs = isAdmin ? tabs : tabs.filter((tab) => tab.key !== 'security');
  const metricCards = tabKpis({
    activeTab,
    isAdmin,
    overview,
    series,
    slowQueries,
    growth,
    failedOps,
    auth: authQ.data,
  });

  const healthPie = [
    { name: 'Reachable', value: overview?.health.reachable_nodes ?? 0, color: '#22c55e' },
    { name: 'Down/Unknown', value: Math.max((overview?.health.total_nodes ?? 0) - (overview?.health.reachable_nodes ?? 0), 0), color: '#ef4444' },
  ];

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
      <Card>
        <CardContent sx={{ py: 1.5, display: 'flex', alignItems: 'center', gap: 2, flexWrap: 'wrap' }}>
          <Box sx={{ flex: 1, minWidth: 220 }}>
            <Typography variant="h6" sx={{ fontSize: 18 }}>Insight / Statistics</Typography>
            <Typography variant="caption" color="text.secondary">
              Database observability from dbctl scheduler samples, reports and incident radar.
            </Typography>
          </Box>
          <Box sx={{ display: 'flex', gap: 0.75, bgcolor: '#0f1117', border: '1px solid #1e2130', borderRadius: 1, p: 0.5 }}>
            {ranges.map((r) => (
              <button
                key={r}
                onClick={() => setRange(r)}
                className={`px-3 py-1 rounded text-xs ${range === r ? 'bg-db-accent text-white' : 'text-db-muted hover:text-db-text'}`}
              >
                {r}
              </button>
            ))}
          </Box>
        </CardContent>
      </Card>

      <Box sx={{ display: 'flex', gap: 0, borderBottom: '1px solid #1e2130' }}>
        {visibleTabs.map((tab) => (
          <button
            key={tab.key}
            onClick={() => setActiveTab(tab.key)}
            className={`px-4 py-2 text-sm border-b-2 -mb-px ${activeTab === tab.key ? 'border-db-accent text-db-accent' : 'border-transparent text-db-muted hover:text-db-text'}`}
          >
            {tab.label}
          </button>
        ))}
      </Box>

      {loading && <LinearProgress />}
      {(overviewQ.isError || tsQ.isError || slowQ.isError || jobsQ.isError || growthQ.isError || authQ.isError) && (
        <Card><CardContent><Typography color="error">Failed to load insight dashboard data.</Typography></CardContent></Card>
      )}

      {!overviewQ.isError && !tsQ.isError && !slowQ.isError && !jobsQ.isError && !growthQ.isError && !authQ.isError && (
        <>
          <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 2 }}>
            {metricCards.map((card) => (
              <MetricCard key={`${activeTab}-${card.label}`} {...card} />
            ))}
          </Box>

          {activeTab === 'overview' && (
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '360px 1fr' }, gap: 2 }}>
              <Panel title="Cluster Health" subtitle="Reachable nodes from latest scheduler samples">
                <ResponsiveContainer width="100%" height={220}>
                  <PieChart>
                    <Pie data={healthPie} dataKey="value" nameKey="name" innerRadius={62} outerRadius={88} paddingAngle={3}>
                      {healthPie.map((entry) => <Cell key={entry.name} fill={entry.color} />)}
                    </Pie>
                    <Tooltip contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }} />
                    <Legend />
                  </PieChart>
                </ResponsiveContainer>
              </Panel>
              <Panel title="QPS Trend" subtitle={`Sample window: ${range}`}>
                <MultiLineChart series={series} metric="qps" />
              </Panel>
              <Panel title="Node Inventory" subtitle="Latest connection pressure by node">
                <NodeBarChart series={series} metric="threads_connected" />
              </Panel>
              <Card>
                <CardContent>
                  <Typography variant="subtitle2" color="text.secondary">Latest Operational Report</Typography>
                  {overview?.latest_report ? (
                    <Box sx={{ mt: 2 }}>
                      <Chip size="small" label={overview.latest_report.report_type} variant="outlined" />
                      <Typography variant="body2" sx={{ mt: 1 }}>Report #{overview.latest_report.id}</Typography>
                      <Typography variant="caption" color="text.secondary">
                        Generated {new Date(overview.latest_report.generated_at).toLocaleString()}
                      </Typography>
                      <Box sx={{ mt: 2 }}>
                        <RouterLink to={`/${cluster}/reports`} style={{ color: '#4f8ef7', fontSize: 13 }}>
                          Open Reports
                        </RouterLink>
                      </Box>
                    </Box>
                  ) : (
                    <Typography variant="body2" color="text.secondary" sx={{ mt: 2 }}>No reports generated yet.</Typography>
                  )}
                </CardContent>
              </Card>
            </Box>
          )}

          {activeTab === 'workload' && (
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '1fr 1fr' }, gap: 2 }}>
              <Panel title="QPS by Node"><MultiLineChart series={series} metric="qps" /></Panel>
              <Panel title="Connected Threads"><MultiLineChart series={series} metric="threads_connected" /></Panel>
              <Panel title="Running Threads"><MultiLineChart series={series} metric="threads_running" /></Panel>
              <Panel title="Slow Query Counter Delta"><MultiLineChart series={series} metric="slow_queries_delta" /></Panel>
            </Box>
          )}

          {activeTab === 'replication' && (
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '1fr 1fr' }, gap: 2 }}>
              <Panel title="Replica Lag"><MultiLineChart series={series} metric="replica_lag" unit="s" /></Panel>
              <Panel title="Latest Lag by Node"><NodeBarChart series={series} metric="replica_lag" /></Panel>
            </Box>
          )}

          {activeTab === 'innodb' && (
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', xl: '1fr 1fr' }, gap: 2 }}>
              <MetricCard label="Buffer Pool Hit" value={`${fmtNum(bpHit, 2)}%`} sub="latest aggregate" tone={(bpHit ?? 100) < 95 ? '#f59e0b' : '#22c55e'} />
              <MetricCard label="Deadlocks" value={fmtNum(deadlocks, 0)} sub="new in latest bucket" tone={(deadlocks ?? 0) > 0 ? '#ef4444' : '#22c55e'} />
              <Panel title="Buffer Pool Hit Ratio"><MultiLineChart series={series} metric="buffer_pool_hit_ratio" unit="%" /></Panel>
              <Panel title="Rows Read Delta"><MultiLineChart series={series} metric="rows_read_delta" /></Panel>
              <Panel title="Rows Written Mix">
                <ResponsiveContainer width="100%" height={240}>
                  <AreaChart data={flattenSeries(series, 'rows_inserted_delta')}>
                    <CartesianGrid stroke="#1e293b" />
                    <XAxis dataKey="label" stroke="#64748b" fontSize={11} />
                    <YAxis stroke="#64748b" fontSize={11} tickFormatter={(v) => fmtNum(Number(v), 0)} />
                    <Tooltip contentStyle={{ background: '#111827', border: '1px solid #334155', fontSize: 12 }} />
                    {series.map((s, i) => <Area key={s.node_hostname} type="monotone" dataKey={s.node_hostname} stroke={colors[i % colors.length]} fill={colors[i % colors.length]} fillOpacity={0.18} />)}
                  </AreaChart>
                </ResponsiveContainer>
              </Panel>
              <Panel title="Deadlocks"><MultiLineChart series={series} metric="deadlocks_delta" /></Panel>
            </Box>
          )}

          {activeTab === 'queries' && (
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              <SlowQueriesContext queries={slowQueries} />
              <QueryContext cluster={cluster} series={series} />
            </Box>
          )}
          {activeTab === 'operations' && <OperationsContext jobs={latestJobs} runs={scheduledRuns} />}
          {activeTab === 'growth' && <GrowthContext growth={growth} />}
          {activeTab === 'security' && isAdmin && <SecurityContext auth={authQ.data} />}
        </>
      )}
    </Box>
  );
}
