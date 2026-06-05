import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { jobsAPI } from '@/api/endpoints';
import type { Job } from '@/types';
import { useConfirm } from '@/components/ui/ConfirmProvider';

import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import Chip from '@mui/material/Chip';
import IconButton from '@mui/material/IconButton';
import Collapse from '@mui/material/Collapse';
import LinearProgress from '@mui/material/LinearProgress';
import Tooltip from '@mui/material/Tooltip';
import Button from '@mui/material/Button';
import ExpandMore from '@mui/icons-material/ExpandMore';
import ExpandLess from '@mui/icons-material/ExpandLess';
import CheckCircle from '@mui/icons-material/CheckCircle';
import Cancel from '@mui/icons-material/Cancel';
import HourglassEmpty from '@mui/icons-material/HourglassEmpty';
import Sync from '@mui/icons-material/Sync';
import RadioButtonUnchecked from '@mui/icons-material/RadioButtonUnchecked';
import Delete from '@mui/icons-material/Delete';
import DeleteSweep from '@mui/icons-material/DeleteSweep';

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

const deletableStatuses: Job['status'][] = ['done', 'failed', 'canceled', 'pending'];

interface JobRowProps {
  job: Job;
  onDelete?: (id: string) => void;
}

// JobRow renders one async operation (change-master, kill, node action, …) with
// expandable per-step detail. Exported for reuse alongside the Tasks table.
export function JobRow({ job, onDelete }: JobRowProps) {
  const confirmDialog = useConfirm();
  const [open, setOpen] = useState(false);
  const isDryRun = job.type.toLowerCase().includes('dry') ||
    (job.steps ?? []).some(s => s.detail?.toLowerCase().includes('dry run'));
  const canDelete = deletableStatuses.includes(job.status);

  const handleDelete = async (e: React.MouseEvent) => {
    e.stopPropagation();
    const ok = await confirmDialog({
      title: `Delete job ${job.id}`,
      description: 'This operation record will be permanently removed.',
      action: 'Delete Job',
      variant: 'standard',
    });
    if (!ok) return;
    onDelete?.(job.id);
  };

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

        {canDelete && onDelete && (
          <Tooltip title="Delete job">
            <IconButton
              size="small"
              sx={{ color: 'text.disabled', '&:hover': { color: '#ef4444' } }}
              onClick={handleDelete}
            >
              <Delete fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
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

interface Props {
  cluster?: string;
  /** When set, only jobs whose type is in this list are shown. */
  jobTypes?: string[];
  /** When true, render only the rows (no header) — used inside TasksPanel. */
  embedded?: boolean;
}

// OperationsList shows the async one-shot operations (jobs), auto-polling while any
// may still be running.
export default function OperationsList({ cluster, jobTypes, embedded }: Props) {
  const confirmDialog = useConfirm();
  const queryClient = useQueryClient();
  const { data: jobs = [], isLoading } = useQuery({
    queryKey: ['jobs'],
    queryFn: () => jobsAPI.list(),
    refetchInterval: 3000,
  });

  const filtered = jobs
    .filter(j => !cluster || j.cluster === cluster)
    .filter(j => !jobTypes || jobTypes.includes(j.type));

  const hasCompleted = filtered.some(j => deletableStatuses.includes(j.status));

  const handleDelete = async (id: string) => {
    await jobsAPI.delete(id);
    queryClient.invalidateQueries({ queryKey: ['jobs'] });
  };

  const handlePurge = async () => {
    const ok = await confirmDialog({
      title: 'Purge completed operations',
      description: 'All completed, failed, and canceled job records will be permanently deleted.',
      action: 'Purge',
      variant: 'destructive',
      confirmPhrase: 'purge',
    });
    if (!ok) return;
    await jobsAPI.purge();
    queryClient.invalidateQueries({ queryKey: ['jobs'] });
  };

  const body = isLoading ? (
    <LinearProgress />
  ) : filtered.length === 0 ? (
    <Box sx={{ py: 6, textAlign: 'center' }}>
      <HourglassEmpty sx={{ fontSize: 40, color: 'text.secondary', mb: 1 }} />
      <Typography variant="body2" color="text.secondary">No operations yet.</Typography>
      <Typography variant="caption" color="text.secondary">
        Run a change-master or failover operation to see it here.
      </Typography>
    </Box>
  ) : (
    filtered.map(job => <JobRow key={job.id} job={job} onDelete={handleDelete} />)
  );

  if (embedded) return <>{body}</>;

  return (
    <Box>
      <Box sx={{ px: 2, py: 1.5, borderBottom: '1px solid #1e2130', display: 'flex', alignItems: 'center', gap: 1 }}>
        <Box sx={{ flex: 1 }}>
          <Typography variant="subtitle2" color="text.secondary">Operations</Typography>
          <Typography variant="caption" color="text.secondary">
            {cluster ? `Cluster: ${cluster}` : 'All clusters'} · async one-shot jobs · auto-refreshes every 3s
          </Typography>
        </Box>
        {hasCompleted && (
          <Tooltip title="Delete all completed, failed, and canceled operations">
            <Button
              size="small"
              variant="outlined"
              color="error"
              startIcon={<DeleteSweep fontSize="small" />}
              onClick={handlePurge}
              sx={{ fontSize: '0.7rem', py: 0.5 }}
            >
              Clear completed
            </Button>
          </Tooltip>
        )}
      </Box>
      {body}
    </Box>
  );
}
