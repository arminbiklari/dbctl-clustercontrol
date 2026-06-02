import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { jobsAPI } from '@/api/endpoints';
import type { Job, ScheduledRun } from '@/types';

import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import Chip from '@mui/material/Chip';
import IconButton from '@mui/material/IconButton';
import Collapse from '@mui/material/Collapse';
import LinearProgress from '@mui/material/LinearProgress';
import Tooltip from '@mui/material/Tooltip';
import {
  Refresh, ExpandMore, ExpandLess, CheckCircle, Cancel,
  HourglassEmpty, Sync, RadioButtonUnchecked,
} from '@mui/icons-material';

function statusChip(status: Job['status']) {
  switch (status) {
    case 'done':    return <Chip icon={<CheckCircle sx={{ fontSize: '14px !important' }} />} label="Done" size="small" color="success" variant="outlined" />;
    case 'failed':  return <Chip icon={<Cancel sx={{ fontSize: '14px !important' }} />} label="Failed" size="small" color="error" variant="outlined" />;
    case 'running': return <Chip icon={<Sync sx={{ fontSize: '14px !important' }} />} label="Running" size="small" color="primary" variant="outlined" />;
    case 'canceled':return <Chip icon={<Cancel sx={{ fontSize: '14px !important' }} />} label="Canceled" size="small" color="default" variant="outlined" />;
    default:        return <Chip icon={<HourglassEmpty sx={{ fontSize: '14px !important' }} />} label="Pending" size="small" color="default" variant="outlined" />;
  }
}

function stepIcon(status: string) {
  switch (status) {
    case 'ok':      return <CheckCircle sx={{ fontSize: 16, color: '#22c55e' }} />;
    case 'failed':  return <Cancel sx={{ fontSize: 16, color: '#ef4444' }} />;
    case 'running': return <Sync sx={{ fontSize: 16, color: '#4f8ef7' }} />;
    default:        return <RadioButtonUnchecked sx={{ fontSize: 16, color: '#64748b' }} />;
  }
}

function duration(job: Job): string {
  const start = new Date(job.started_at).getTime();
  const end = job.finished_at ? new Date(job.finished_at).getTime() : Date.now();
  const sec = Math.max(0, (end - start) / 1000);
  return sec < 60 ? `${sec.toFixed(1)}s` : `${Math.floor(sec / 60)}m ${Math.round(sec % 60)}s`;
}

function JobRow({ job }: { job: Job }) {
  const [open, setOpen] = useState(job.status === 'running' || job.status === 'failed');
  const isDryRun = job.type.toLowerCase().includes('dry') ||
    (job.steps ?? []).some(s => s.detail?.toLowerCase().includes('dry run'));

  return (
    <Box sx={{ borderBottom: '1px solid #1e2130' }}>
      <Box
        sx={{ display: 'flex', alignItems: 'center', gap: 2, px: 2, py: 1.5, cursor: 'pointer', '&:hover': { bgcolor: '#0f1117' } }}
        onClick={() => setOpen(o => !o)}
      >
        <IconButton size="small" sx={{ color: 'text.secondary' }}>
          {open ? <ExpandLess fontSize="small" /> : <ExpandMore fontSize="small" />}
        </IconButton>

        <Box sx={{ minWidth: 160 }}>
          <Typography variant="body2" sx={{ fontWeight: 600, color: 'text.primary', textTransform: 'capitalize' }}>
            {job.type.replace(/_/g, ' ')}
            {isDryRun && <Chip label="dry-run" size="small" sx={{ ml: 1, height: 16, fontSize: '0.6rem' }} />}
          </Typography>
          <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }}>
            {job.id.slice(0, 8)}
          </Typography>
        </Box>

        <Chip label={job.cluster} size="small" variant="outlined" sx={{ fontSize: '0.7rem' }} />

        <Box sx={{ flex: 1 }} />

        <Typography variant="caption" color="text.secondary">
          {job.steps?.length ?? 0} steps · {duration(job)}
        </Typography>

        {statusChip(job.status)}
      </Box>

      {job.status === 'running' && <LinearProgress sx={{ height: 2 }} />}

      <Collapse in={open}>
        <Box sx={{ px: 5, py: 1.5, bgcolor: '#0c0e14' }}>
          {job.error && (
            <Box sx={{ mb: 1.5, p: 1.5, borderRadius: 1, bgcolor: 'rgba(239,68,68,0.1)', border: '1px solid rgba(239,68,68,0.3)' }}>
              <Typography variant="caption" sx={{ color: '#ef4444', fontFamily: 'monospace' }}>
                {job.error}
              </Typography>
            </Box>
          )}
          {(job.steps ?? []).length === 0 ? (
            <Typography variant="caption" color="text.secondary">No steps recorded.</Typography>
          ) : (
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.5 }}>
              {job.steps!.map((step, i) => (
                <Box key={i} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1.5 }}>
                  <Box sx={{ mt: 0.3 }}>{stepIcon(step.status)}</Box>
                  <Box sx={{ flex: 1 }}>
                    <Typography variant="body2" sx={{ color: 'text.primary', fontSize: '0.8rem' }}>
                      <span style={{ color: '#64748b', marginRight: 6 }}>#{step.number}</span>
                      {step.name}
                      {step.target && <span style={{ color: '#64748b', marginLeft: 6, fontFamily: 'monospace' }}>→ {step.target}</span>}
                    </Typography>
                    {step.detail && (
                      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', fontFamily: 'monospace', mt: 0.2 }}>
                        {step.detail}
                      </Typography>
                    )}
                  </Box>
                </Box>
              ))}
            </Box>
          )}
        </Box>
      </Collapse>
    </Box>
  );
}

// relativeTime renders a compact "Ns ago" / "Nm ago" label.
function relativeTime(iso?: string): string {
  if (!iso) return '—';
  const sec = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (sec < 60) return `${Math.round(sec)}s ago`;
  if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
  return `${Math.floor(sec / 3600)}h ago`;
}

function scheduledStatusIcon(status: ScheduledRun['status']) {
  switch (status) {
    case 'ok':      return <CheckCircle sx={{ fontSize: 16, color: '#22c55e' }} />;
    case 'failed':  return <Cancel sx={{ fontSize: 16, color: '#ef4444' }} />;
    default:        return <Sync sx={{ fontSize: 16, color: '#4f8ef7' }} />;
  }
}

function ScheduledRuns() {
  const { data: runs = [] } = useQuery({
    queryKey: ['scheduled-runs'],
    queryFn: () => jobsAPI.scheduled(50),
    refetchInterval: 5000,
  });

  // Show the most recent run per probe so the panel reflects current health.
  const latestByProbe = new Map<string, ScheduledRun>();
  for (const run of runs) {
    if (!latestByProbe.has(run.probe_key)) latestByProbe.set(run.probe_key, run);
  }
  const latest = Array.from(latestByProbe.values());

  return (
    <Box sx={{ borderBottom: '1px solid #1e2130' }}>
      <Box sx={{ px: 2, py: 1.5, borderBottom: '1px solid #1e2130' }}>
        <Typography variant="subtitle2" color="text.secondary">Scheduled collection jobs</Typography>
        <Typography variant="caption" color="text.secondary">
          Background probes feeding the dashboards from PostgreSQL
        </Typography>
      </Box>
      {latest.length === 0 ? (
        <Box sx={{ px: 2, py: 2 }}>
          <Typography variant="caption" color="text.secondary">No scheduled runs yet.</Typography>
        </Box>
      ) : latest.map(run => (
        <Box key={run.probe_key} sx={{ display: 'flex', alignItems: 'center', gap: 1.5, px: 2, py: 1 }}>
          {scheduledStatusIcon(run.status)}
          <Typography variant="body2" sx={{ fontFamily: 'monospace', minWidth: 130 }}>{run.probe_key}</Typography>
          <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>
            {run.nodes_seen} nodes · {run.rows_written} rows · {relativeTime(run.started_at)}
          </Typography>
          {run.error_msg && (
            <Tooltip title={run.error_msg}>
              <Typography variant="caption" sx={{ color: '#ef4444' }}>error</Typography>
            </Tooltip>
          )}
        </Box>
      ))}
    </Box>
  );
}

interface Props { cluster?: string; }

export default function JobsPanel({ cluster }: Props) {
  const { data: jobs = [], isLoading, refetch } = useQuery({
    queryKey: ['jobs'],
    queryFn: () => jobsAPI.list(),
    refetchInterval: 3000, // poll while jobs may be running
  });

  const filtered = cluster ? jobs.filter(j => j.cluster === cluster) : jobs;

  return (
    <Card>
      <CardContent sx={{ p: '0 !important' }}>
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', px: 2, py: 1.5, borderBottom: '1px solid #1e2130' }}>
          <Box>
            <Typography variant="subtitle2" color="text.secondary">Operations & Jobs</Typography>
            <Typography variant="caption" color="text.secondary">
              {cluster ? `Cluster: ${cluster}` : 'All clusters'} · auto-refreshes every 3s
            </Typography>
          </Box>
          <Tooltip title="Refresh">
            <IconButton size="small" onClick={() => refetch()} sx={{ color: 'text.secondary' }}>
              <Refresh fontSize="small" />
            </IconButton>
          </Tooltip>
        </Box>

        <ScheduledRuns />

        {isLoading ? (
          <LinearProgress />
        ) : filtered.length === 0 ? (
          <Box sx={{ py: 6, textAlign: 'center' }}>
            <HourglassEmpty sx={{ fontSize: 40, color: 'text.secondary', mb: 1 }} />
            <Typography variant="body2" color="text.secondary">No jobs yet.</Typography>
            <Typography variant="caption" color="text.secondary">
              Run a change-master or failover operation to see it here.
            </Typography>
          </Box>
        ) : (
          filtered.map(job => <JobRow key={job.id} job={job} />)
        )}
      </CardContent>
    </Card>
  );
}
