import Dialog from '@mui/material/Dialog';
import DialogTitle from '@mui/material/DialogTitle';
import DialogContent from '@mui/material/DialogContent';
import DialogActions from '@mui/material/DialogActions';
import Button from '@mui/material/Button';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Chip from '@mui/material/Chip';
import LinearProgress from '@mui/material/LinearProgress';
import Box from '@mui/material/Box';
import type { ClusterMetrics, NodeMetrics } from '@/types';

interface Props {
  open: boolean;
  onClose: () => void;
  metric: 'uptime' | 'lag' | 'connections' | 'qps';
  metrics: ClusterMetrics | undefined;
}

function fmtUptime(sec: number) {
  if (sec < 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  return d > 0 ? `${d}d ${h}h ${m}m` : h > 0 ? `${h}h ${m}m` : `${m}m`;
}

const META = {
  uptime:      { title: 'Uptime — Per Node',             aggLabel: 'Master uptime' },
  lag:         { title: 'Replication Lag — Per Replica',  aggLabel: 'Avg lag' },
  connections: { title: 'Connections — Per Node',         aggLabel: 'Cluster total' },
  qps:         { title: 'QPS — Per Node',                 aggLabel: 'Cluster total' },
};

function valueFor(metric: Props['metric'], n: NodeMetrics): { display: string; progress: number; color: 'success' | 'warning' | 'error' | 'primary' } {
  if (!n.reachable) return { display: 'Down', progress: 0, color: 'error' };

  switch (metric) {
    case 'uptime':
      return { display: fmtUptime(n.uptime), progress: 0, color: 'primary' };
    case 'lag': {
      if (n.role === 'master') return { display: 'Source', progress: 0, color: 'primary' };
      if (n.replica_lag < 0) return { display: '—', progress: 0, color: 'primary' };
      const c = n.replica_lag < 5 ? 'success' : n.replica_lag < 15 ? 'warning' : 'error';
      return { display: `${n.replica_lag}s`, progress: Math.min(n.replica_lag / 30 * 100, 100), color: c };
    }
    case 'connections': {
      if (n.connection_count < 0) return { display: '—', progress: 0, color: 'primary' };
      const pct = Math.min(n.connection_count / 1000 * 100, 100);
      const c = n.connection_count < 500 ? 'success' : n.connection_count < 800 ? 'warning' : 'error';
      return { display: `${n.connection_count}`, progress: pct, color: c };
    }
    case 'qps':
      if (n.qps < 0) return { display: '—', progress: 0, color: 'primary' };
      return { display: `${Math.round(n.qps)}`, progress: 0, color: 'primary' };
  }
}

export default function NodeMetricsDialog({ open, onClose, metric, metrics }: Props) {
  const { title, aggLabel } = META[metric];
  const nodes = metrics?.nodes ?? [];
  const showLoad = metric === 'lag' || metric === 'connections';

  // Aggregate summary line
  let aggValue = '—';
  if (metric === 'uptime') aggValue = fmtUptime(metrics?.master_uptime ?? -1);
  else if (metric === 'lag') aggValue = (metrics?.replica_lag?.length ?? 0) > 0 ? `${metrics!.avg_replica_lag.toFixed(1)}s` : '—';
  else if (metric === 'connections') aggValue = (metrics?.connection_count ?? -1) >= 0 ? `${metrics!.connection_count}` : '—';
  else if (metric === 'qps') aggValue = (metrics?.qps ?? -1) >= 0 ? `${Math.round(metrics!.qps)} q/s` : '—';

  return (
    <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle sx={{ fontSize: '1rem', fontWeight: 600, borderBottom: '1px solid #1e2130', pb: 1.5, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        {title}
        <Chip label={`${aggLabel}: ${aggValue}`} size="small" color="primary" variant="outlined" sx={{ fontSize: '0.72rem' }} />
      </DialogTitle>
      <DialogContent sx={{ pt: 2 }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Node</TableCell>
              <TableCell>Role</TableCell>
              <TableCell>Status</TableCell>
              <TableCell>Value</TableCell>
              {showLoad ? <TableCell sx={{ width: 140 }}>Load</TableCell> : null}
            </TableRow>
          </TableHead>
          <TableBody>
            {nodes.map(n => {
              const { display, progress, color } = valueFor(metric, n);
              return (
                <TableRow key={n.hostname} hover>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: '0.8rem' }}>{n.hostname}</TableCell>
                  <TableCell>
                    <Chip
                      label={n.role === 'master' ? 'Master' : n.role === 'replica' ? 'Replica' : 'Unknown'}
                      size="small"
                      color={n.role === 'master' ? 'primary' : 'default'}
                      sx={{ fontSize: '0.7rem', height: 20 }}
                    />
                  </TableCell>
                  <TableCell>
                    <Chip
                      label={n.reachable ? 'Up' : 'Down'}
                      size="small"
                      color={n.reachable ? 'success' : 'error'}
                      variant="outlined"
                      sx={{ fontSize: '0.7rem', height: 20 }}
                    />
                  </TableCell>
                  <TableCell sx={{ fontWeight: 600, color: 'text.primary' }}>{display}</TableCell>
                  {showLoad && (
                    <TableCell>
                      {progress > 0 ? (
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                          <LinearProgress variant="determinate" value={progress} color={color} sx={{ flex: 1, height: 6 }} />
                          <span style={{ fontSize: '0.7rem', color: '#64748b', minWidth: 30 }}>{Math.round(progress)}%</span>
                        </Box>
                      ) : null}
                    </TableCell>
                  )}
                </TableRow>
              );
            })}
            {nodes.length === 0 && (
              <TableRow>
                <TableCell colSpan={showLoad ? 5 : 4} sx={{ textAlign: 'center', color: 'text.secondary', py: 3 }}>
                  No node metrics available.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </DialogContent>
      <DialogActions sx={{ borderTop: '1px solid #1e2130', px: 2, py: 1.5 }}>
        <Button onClick={onClose} size="small">Close</Button>
      </DialogActions>
    </Dialog>
  );
}
