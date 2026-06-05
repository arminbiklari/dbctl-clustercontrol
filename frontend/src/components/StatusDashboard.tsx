import { useState, lazy, Suspense } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { clustersAPI } from '@/api/endpoints';
import { useReplicationHistory } from '@/hooks/useReplicationHistory';

import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import Chip from '@mui/material/Chip';
import Tooltip from '@mui/material/Tooltip';
import IconButton from '@mui/material/IconButton';
import LinearProgress from '@mui/material/LinearProgress';
import Skeleton from '@mui/material/Skeleton';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import { LineChart } from '@mui/x-charts/LineChart';

import AccessTime from '@mui/icons-material/AccessTime';
import FlashOn from '@mui/icons-material/FlashOn';
import PeopleAlt from '@mui/icons-material/PeopleAlt';
import Speed from '@mui/icons-material/Speed';
import FiberManualRecord from '@mui/icons-material/FiberManualRecord';
import Refresh from '@mui/icons-material/Refresh';
import ArrowDropUp from '@mui/icons-material/ArrowDropUp';
import Troubleshoot from '@mui/icons-material/Troubleshoot';

const NodeMetricsDialog = lazy(() => import('./Dashboard/NodeMetricsDialog'));
import type { InstanceStatus } from '@/types';

interface Props { cluster: string; }

// ── helpers ─────────────────────────────────────────────────────────────────

function fmtUptime(sec: number): string {
  if (sec < 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

function lagChipColor(lag: number): 'success' | 'warning' | 'error' {
  if (lag < 5)  return 'success';
  if (lag < 30) return 'warning';
  return 'error';
}

function nodeStatusIcon(node: InstanceStatus) {
  if (!node.reachable) return { color: '#ef4444', label: 'Down' };
  if (node.role === 'master') return { color: '#4f8ef7', label: 'Master' };
  const lag = node.replica_status?.seconds_behind_source ?? 0;
  if (lag < 5)  return { color: '#22c55e', label: `${lag}s lag` };
  if (lag < 30) return { color: '#f59e0b', label: `${lag}s lag` };
  return { color: '#ef4444', label: `${lag}s lag` };
}

type DrillDown = 'uptime' | 'lag' | 'connections' | 'qps' | null;

// ── component ────────────────────────────────────────────────────────────────

export default function StatusDashboard({ cluster }: Props) {
  const navigate = useNavigate();
  const [drillDown, setDrillDown] = useState<DrillDown>(null);
  const lagHistory = useReplicationHistory(cluster);

  const {
    data: status,
    isLoading: statusLoading,
    error: statusError,
    refetch: refetchStatus,
  } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: () => clustersAPI.status(cluster),
    refetchInterval: (query) => (query.state.error ? false : 15_000),
    retry: false,
  });

  const { data: metrics, isLoading: metricsLoading, error: metricsError, refetch: refetchMetrics } = useQuery({
    queryKey: ['cluster-metrics', cluster],
    queryFn: () => clustersAPI.metrics(cluster),
    refetchInterval: (query) => (query.state.error ? false : 30_000),
    retry: false,
  });

  const handleRefresh = () => { refetchStatus(); refetchMetrics(); };

  const isLoading = statusLoading || metricsLoading;

  // ── derive summary fields ────────────────────────────────────────────────
  const healthyNodes = status?.nodes.filter(n => n.reachable).length ?? 0;
  const totalNodes   = status?.nodes.length ?? 0;
  const healthPct    = totalNodes > 0 ? Math.round(healthyNodes / totalNodes * 100) : 0;
  const masterNode   = status?.nodes.find(n => n.role === 'master');
  const replicaNodes = status?.nodes.filter(n => n.role === 'replica') ?? [];

  // ── lag chart data ───────────────────────────────────────────────────────
  const replicaNames = lagHistory.length > 0
    ? Object.keys(lagHistory[lagHistory.length - 1].lags)
    : [];

  // Strip common prefix so legend labels stay short but unambiguous.
  const shortLabel = (name: string): string => {
    if (replicaNames.length < 2) return name;
    let prefixLen = 0;
    const first = replicaNames[0];
    for (let i = 0; i < first.length; i++) {
      if (replicaNames.every(n => n[i] === first[i])) prefixLen = i + 1;
      else break;
    }
    // keep prefix to last separator to avoid cutting mid-token
    const trimmed = first.slice(0, prefixLen);
    const sep = Math.max(trimmed.lastIndexOf('-'), trimmed.lastIndexOf('_'), trimmed.lastIndexOf('.'));
    const cut = sep > 0 ? sep + 1 : 0;
    const suffix = name.slice(cut);
    return suffix.length > 0 ? `…${suffix}` : name;
  };

  const chartXData = lagHistory.map(p => p.time);
  const chartSeries = replicaNames.map((name, i) => ({
    data: lagHistory.map(p => p.lags[name] ?? null),
    label: shortLabel(name),
    showMark: false,
    curve: 'monotoneX' as const,
    color: ['#4f8ef7', '#22c55e', '#f59e0b', '#ef4444', '#a78bfa'][i % 5],
  }));

  // Dynamic Y-axis max: at least 2s headroom so flat low-lag lines are visible.
  const observedMax = Math.max(
    1,
    ...lagHistory.flatMap(p => Object.values(p.lags)),
  );
  const chartYMax = Math.ceil(observedMax + Math.max(1, observedMax * 0.2));

  // ── error state ──────────────────────────────────────────────────────────
  if (statusError) {
    const axiosErr = statusError as any;
    const apiMsg: string = axiosErr?.response?.data?.error ?? '';
    const httpStatus: number = axiosErr?.response?.status ?? 0;
    const isCredentialErr = apiMsg.toLowerCase().includes('credential') ||
      apiMsg.toLowerCase().includes('decrypt') ||
      httpStatus === 503;

    return (
      <Alert
        severity="error"
        sx={{ mt: 2 }}
        action={
          isCredentialErr ? (
            <Button color="inherit" size="small" onClick={() => {
              // Bubble up to App's settings view via custom event
              navigate('/settings');
            }}>
              Configure Credentials
            </Button>
          ) : (
            <Button color="inherit" size="small" onClick={handleRefresh}>
              Retry
            </Button>
          )
        }
      >
        {isCredentialErr
          ? 'Credential error — open Settings to configure cluster credentials.'
          : `Could not reach cluster — check node connectivity. ${apiMsg}`}
      </Alert>
    );
  }

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>

      {/* ── Metrics warning (shown when metrics fail but status succeeds) ── */}
      {metricsError && !statusError && (() => {
        const axiosErr = metricsError as any;
        const apiMsg: string = axiosErr?.response?.data?.error ?? '';
        return (
          <Alert severity="warning" sx={{ mb: 0 }}>
            {apiMsg.includes('credential') || apiMsg.includes('decrypt')
              ? 'Metrics unavailable — credential error. KPI cards will show "—".'
              : 'Metrics unavailable — KPI cards will show "—".'}
          </Alert>
        );
      })()}

      {/* ── Cluster status bar (ClusterControl style) ──────────────────── */}
      <Card>
        <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
          {isLoading ? (
            <Skeleton variant="rectangular" height={32} />
          ) : (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 2, flexWrap: 'wrap' }}>
              <Chip
                icon={<FiberManualRecord sx={{ fontSize: '10px !important' }} />}
                label={healthPct === 100 ? 'Operational' : healthPct > 50 ? 'Degraded' : 'Critical'}
                color={healthPct === 100 ? 'success' : healthPct > 50 ? 'warning' : 'error'}
                size="small"
                variant="outlined"
              />

              <Typography variant="body2" color="text.secondary">
                Nodes:
              </Typography>

              {/* Cluster topology icons (ClusterControl style) */}
              {status?.nodes.map(node => {
                const { color, label } = nodeStatusIcon(node);
                return (
                  <Tooltip key={node.hostname} title={`${node.hostname} — ${label}`} arrow>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, cursor: 'default' }}>
                      <FiberManualRecord sx={{ fontSize: 12, color }} />
                      <Typography variant="caption" color="text.secondary">
                        {node.role === 'master' ? 'Primary' : 'Replica'}
                      </Typography>
                    </Box>
                  </Tooltip>
                );
              })}

              <Box sx={{ flex: 1 }} />

              {/* Health percentage */}
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <LinearProgress
                  variant="determinate"
                  value={healthPct}
                  color={healthPct === 100 ? 'success' : healthPct > 50 ? 'warning' : 'error'}
                  sx={{ width: 80, height: 6, borderRadius: 3 }}
                />
                <Typography variant="caption" color="text.secondary">
                  {healthyNodes}/{totalNodes} up
                </Typography>
              </Box>

              {status?.data_age_seconds != null && (
                <Tooltip title={status.captured_at ? `Sampled at ${new Date(status.captured_at).toLocaleString()}` : ''}>
                  <Typography variant="caption" color="text.secondary">
                    updated {status.data_age_seconds < 60
                      ? `${Math.round(status.data_age_seconds)}s`
                      : `${Math.floor(status.data_age_seconds / 60)}m`} ago
                  </Typography>
                </Tooltip>
              )}

              <Tooltip title="Refresh metrics">
                <IconButton size="small" onClick={handleRefresh} sx={{ color: 'text.secondary' }}>
                  <Refresh fontSize="small" />
                </IconButton>
              </Tooltip>
            </Box>
          )}
        </CardContent>
      </Card>

      {/* ── KPI cards ───────────────────────────────────────────────────── */}
      <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 2 }}>

        <KpiCard
          loading={isLoading}
          icon={<AccessTime />}
          iconColor="#f59e0b"
          label="Master Uptime"
          value={fmtUptime(metrics?.master_uptime ?? -1)}
          sub={masterNode ? masterNode.hostname : 'No master found'}
          trend={metrics?.master_uptime != null && metrics.master_uptime > 86400 ? '+' : undefined}
          onDetail={() => setDrillDown('uptime')}
        />

        <KpiCard
          loading={isLoading}
          icon={<FlashOn />}
          iconColor={
            (metrics?.avg_replica_lag ?? 0) < 5 ? '#22c55e' :
            (metrics?.avg_replica_lag ?? 0) < 30 ? '#f59e0b' : '#ef4444'
          }
          label="Avg Replica Lag"
          value={
            (metrics?.replica_lag?.length ?? 0) > 0
              ? `${(metrics!.avg_replica_lag).toFixed(1)}s`
              : '—'
          }
          sub={
            (metrics?.replica_lag?.length ?? 0) > 0
              ? `Max ${metrics!.max_replica_lag}s · ${metrics!.replica_lag.length} replica${metrics!.replica_lag.length !== 1 ? 's' : ''}`
              : 'No replicas'
          }
          alert={(metrics?.max_replica_lag ?? 0) > 30}
          onDetail={() => setDrillDown('lag')}
        />

        <KpiCard
          loading={isLoading}
          icon={<PeopleAlt />}
          iconColor="#4f8ef7"
          label="Connections"
          value={
            metrics?.connection_count != null && metrics.connection_count >= 0
              ? String(metrics.connection_count)
              : '—'
          }
          sub={
            metrics?.threads_running != null && metrics.threads_running >= 0
              ? `${metrics.threads_running} running · cluster total`
              : 'Cluster total'
          }
          onDetail={() => setDrillDown('connections')}
        />

        <KpiCard
          loading={isLoading}
          icon={<Speed />}
          iconColor="#a78bfa"
          label="QPS"
          value={
            metrics?.qps != null && metrics.qps >= 0
              ? metrics.qps >= 1000 ? `${(metrics.qps / 1000).toFixed(1)}k` : `${Math.round(metrics.qps)}`
              : '—'
          }
          sub={
            metrics?.slow_queries != null && metrics.slow_queries >= 0
              ? `${metrics.slow_queries} slow · cluster total`
              : 'Cluster total'
          }
          onDetail={() => setDrillDown('qps')}
        />
      </Box>

      {/* ── Replication lag timeline ─────────────────────────────────────── */}
      <Card>
        <CardContent>
          <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', mb: 2 }}>
            <Box>
              <Typography variant="subtitle2" color="text.secondary">
                Replication Lag Timeline
              </Typography>
              <Typography variant="caption" color="text.secondary">
                {lagHistory.length > 0
                  ? `${lagHistory.length} samples · updates every 15s`
                  : replicaNodes.length === 0
                    ? 'No replicas in this cluster'
                    : 'Collecting data — first sample incoming…'}
              </Typography>
            </Box>
            <Chip
              label={replicaNodes.length === 0 ? 'Standalone' : `${replicaNodes.length} replica${replicaNodes.length !== 1 ? 's' : ''}`}
              size="small"
              color={replicaNodes.length > 0 ? 'primary' : 'default'}
              variant="outlined"
            />
          </Box>

          {isLoading ? (
            <Skeleton variant="rectangular" height={220} sx={{ borderRadius: 1 }} />
          ) : replicaNodes.length === 0 ? (
            <Box
              sx={{
                height: 160,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                border: '1px dashed #1e2130',
                borderRadius: 1,
                flexDirection: 'column',
                gap: 1,
              }}
            >
              <Troubleshoot sx={{ fontSize: 40, color: 'text.secondary' }} />
              <Typography variant="body2" color="text.secondary">
                Single-node cluster — no replication configured
              </Typography>
            </Box>
          ) : lagHistory.length < 2 ? (
            <Box
              sx={{
                height: 160,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexDirection: 'column',
                gap: 1,
              }}
            >
              <LinearProgress sx={{ width: 200 }} />
              <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                Collecting replication lag data…
              </Typography>
            </Box>
          ) : (
            <LineChart
              height={240}
              series={chartSeries}
              xAxis={[{
                data: chartXData,
                scaleType: 'time',
                valueFormatter: (v: Date) =>
                  v.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
              }]}
              yAxis={[{
                min: 0,
                max: chartYMax,
                valueFormatter: (v: number) => `${v}s`,
              }]}
              margin={{ top: 28, right: 16, bottom: 24, left: 40 }}
              sx={{
                '& .MuiChartsAxis-tickLabel': { fill: '#64748b', fontSize: '11px' },
                '& .MuiChartsAxis-line':      { stroke: '#1e2130' },
                '& .MuiChartsAxis-tick':      { stroke: '#1e2130' },
                '& .MuiChartsGrid-line':      { stroke: '#1e2130', strokeDasharray: '3 3' },
                '& .MuiLineElement-root':     { strokeWidth: 2.5 },
              }}
              grid={{ horizontal: true }}
            />
          )}
        </CardContent>
      </Card>

      {/* ── Node status table ────────────────────────────────────────────── */}
      <Card>
        <CardContent sx={{ pb: '12px !important' }}>
          <Typography variant="subtitle2" color="text.secondary" sx={{ mb: 2 }}>
            Node Status
          </Typography>

          {isLoading ? (
            <Skeleton variant="rectangular" height={120} />
          ) : (
            <Box sx={{ overflowX: 'auto' }}>
              <table style={{ width: '100%', borderCollapse: 'collapse' }}>
                <thead>
                  <tr style={{ borderBottom: '1px solid #1e2130' }}>
                    {['Node', 'Role', 'Status', 'Lag', 'IO/SQL', 'Binlog', 'Version'].map(h => (
                      <th
                        key={h}
                        style={{
                          padding: '6px 12px',
                          textAlign: 'left',
                          fontSize: '0.68rem',
                          fontWeight: 600,
                          textTransform: 'uppercase',
                          letterSpacing: '0.05em',
                          color: '#64748b',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {h}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {status?.nodes.map(node => {
                    const { color } = nodeStatusIcon(node);
                    const lag = node.replica_status?.seconds_behind_source;
                    const binlog = node.binlog_coordinates
                      ? `${node.binlog_coordinates.binlog_file}@${node.binlog_coordinates.binlog_pos.toLocaleString()}`
                      : '—';
                    const ioSql = node.replica_status
                      ? `${node.replica_status.io_running}/${node.replica_status.sql_running}`
                      : node.role === 'master' ? '— (source)' : '—';

                    return (
                      <tr
                        key={node.hostname}
                        style={{ borderBottom: '1px solid #1e2130' }}
                        onMouseEnter={e => (e.currentTarget.style.backgroundColor = '#0f1117')}
                        onMouseLeave={e => (e.currentTarget.style.backgroundColor = '')}
                      >
                        <td style={{ padding: '8px 12px', fontFamily: 'monospace', fontSize: '0.78rem', color: '#e2e8f0' }}>
                          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                            <FiberManualRecord sx={{ fontSize: 8, color }} />
                            {node.hostname}
                          </Box>
                        </td>
                        <td style={{ padding: '8px 12px' }}>
                          <Chip
                            label={node.role === 'master' ? 'Master' : node.role === 'replica' ? 'Replica' : 'Unknown'}
                            size="small"
                            color={node.role === 'master' ? 'primary' : 'default'}
                            sx={{ fontSize: '0.68rem', height: 20 }}
                          />
                        </td>
                        <td style={{ padding: '8px 12px' }}>
                          <Chip
                            label={node.reachable ? 'Up' : 'Down'}
                            size="small"
                            color={node.reachable ? 'success' : 'error'}
                            variant="outlined"
                            sx={{ fontSize: '0.68rem', height: 20 }}
                          />
                        </td>
                        <td style={{ padding: '8px 12px', fontSize: '0.82rem' }}>
                          {lag != null && lag >= 0 ? (
                            <Chip
                              label={`${lag}s`}
                              size="small"
                              color={lagChipColor(lag)}
                              variant="outlined"
                              sx={{ fontSize: '0.68rem', height: 20 }}
                            />
                          ) : (
                            <span style={{ color: '#64748b' }}>—</span>
                          )}
                        </td>
                        <td style={{ padding: '8px 12px', fontSize: '0.78rem', fontFamily: 'monospace', color: '#64748b' }}>
                          {ioSql}
                        </td>
                        <td
                          style={{
                            padding: '8px 12px',
                            fontSize: '0.72rem',
                            fontFamily: 'monospace',
                            color: '#64748b',
                            maxWidth: 200,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                          title={binlog}
                        >
                          {binlog}
                        </td>
                        <td style={{ padding: '8px 12px', fontSize: '0.75rem', color: '#64748b' }}>
                          {node.server_version || '—'}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </Box>
          )}
        </CardContent>
      </Card>

      {/* ── Per-node drill-down dialog (lazy — only loaded on first click) ── */}
      {drillDown !== null && (
        <Suspense fallback={null}>
          <NodeMetricsDialog
            open={drillDown !== null}
            onClose={() => setDrillDown(null)}
            metric={drillDown ?? 'lag'}
            metrics={metrics}
          />
        </Suspense>
      )}
    </Box>
  );
}

// ── KpiCard ──────────────────────────────────────────────────────────────────

interface KpiCardProps {
  loading: boolean;
  icon: React.ReactNode;
  iconColor: string;
  label: string;
  value: string;
  sub: string;
  trend?: string;
  alert?: boolean;
  onDetail: () => void;
}

function KpiCard({ loading, icon, iconColor, label, value, sub, trend, alert, onDetail }: KpiCardProps) {
  return (
    <Card sx={{ position: 'relative', overflow: 'visible' }}>
      {alert && (
        <Box
          sx={{
            position: 'absolute', top: -4, right: -4,
            width: 10, height: 10, borderRadius: '50%',
            backgroundColor: '#ef4444',
            boxShadow: '0 0 6px #ef4444',
          }}
        />
      )}
      <CardContent sx={{ pb: '12px !important' }}>
        <Box sx={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between' }}>
          <Box
            sx={{
              p: 0.8,
              borderRadius: 1.5,
              backgroundColor: `${iconColor}18`,
              display: 'flex',
              color: iconColor,
              '& .MuiSvgIcon-root': { fontSize: 18 },
            }}
          >
            {icon}
          </Box>
          <Tooltip title="View per node">
            <IconButton
              size="small"
              onClick={onDetail}
              sx={{ color: 'text.secondary', opacity: 0.6, '&:hover': { opacity: 1 } }}
            >
              <Troubleshoot sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        </Box>

        <Box sx={{ mt: 1.5 }}>
          <Typography variant="subtitle2" color="text.secondary" sx={{ mb: 0.5 }}>
            {label}
          </Typography>
          {loading ? (
            <Skeleton width={80} height={36} />
          ) : (
            <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 0.5 }}>
              <Typography variant="h5" sx={{ fontWeight: 700, color: 'text.primary', lineHeight: 1.1 }}>
                {value}
              </Typography>
              {trend && (
                <Box sx={{ display: 'flex', alignItems: 'center', color: '#22c55e' }}>
                  <ArrowDropUp sx={{ fontSize: 18 }} />
                </Box>
              )}
            </Box>
          )}
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>
            {sub}
          </Typography>
        </Box>

        <Button
          size="small"
          onClick={onDetail}
          sx={{
            mt: 1,
            px: 0,
            minWidth: 0,
            fontSize: '0.7rem',
            color: 'primary.main',
            textTransform: 'none',
            '&:hover': { backgroundColor: 'transparent', textDecoration: 'underline' },
          }}
        >
          View per node →
        </Button>
      </CardContent>
    </Card>
  );
}
