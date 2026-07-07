import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { tasksAPI } from '@/api/endpoints';
import type { ScheduledTask, ScheduledRun, TaskStatus, TaskType } from '@/types';
import OperationsList from './OperationsList';
import EditScheduleDialog from './EditScheduleDialog';

import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import Chip from '@mui/material/Chip';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import LinearProgress from '@mui/material/LinearProgress';
import Switch from '@mui/material/Switch';
import Drawer from '@mui/material/Drawer';
import Divider from '@mui/material/Divider';
import Refresh from '@mui/icons-material/Refresh';
import PlayArrow from '@mui/icons-material/PlayArrow';
import Edit from '@mui/icons-material/Edit';
import Cancel from '@mui/icons-material/Cancel';
import Sync from '@mui/icons-material/Sync';
import HourglassEmpty from '@mui/icons-material/HourglassEmpty';
import Block from '@mui/icons-material/Block';
import History from '@mui/icons-material/History';
import Close from '@mui/icons-material/Close';
import CheckCircle from '@mui/icons-material/CheckCircle';

// scheduleLabel renders interval_seconds the way Nexus shows it.
function scheduleLabel(sec: number): string {
  if (sec <= 0) return 'manual';
  if (sec < 60) return `every ${sec}s`;
  if (sec === 3600) return 'hourly';
  if (sec === 86400) return 'daily';
  if (sec === 604800) return 'weekly';
  if (sec >= 2592000 && sec < 2678400) return 'monthly';
  if (sec % 86400 === 0) return `every ${sec / 86400}d`;
  if (sec % 3600 === 0) return `every ${sec / 3600}h`;
  if (sec % 60 === 0) return `every ${sec / 60}m`;
  return `every ${sec}s`;
}

function relativeTime(iso?: string): string {
  if (!iso) return '—';
  const diff = (Date.now() - new Date(iso).getTime()) / 1000;
  const abs = Math.abs(diff);
  const suffix = diff >= 0 ? 'ago' : 'from now';
  let s: string;
  if (abs < 60) s = `${Math.round(abs)}s`;
  else if (abs < 3600) s = `${Math.floor(abs / 60)}m`;
  else if (abs < 86400) s = `${Math.floor(abs / 3600)}h`;
  else s = `${Math.floor(abs / 86400)}d`;
  return `${s} ${suffix}`;
}

function statusChip(status?: TaskStatus) {
  switch (status) {
    case 'running':  return <Chip icon={<Sync sx={{ fontSize: '14px !important' }} />} label="Running" size="small" color="primary" variant="outlined" />;
    case 'error':    return <Chip icon={<Cancel sx={{ fontSize: '14px !important' }} />} label="Error" size="small" color="error" variant="outlined" />;
    case 'disabled': return <Chip icon={<Block sx={{ fontSize: '14px !important' }} />} label="Disabled" size="small" color="default" variant="outlined" />;
    default:         return <Chip icon={<HourglassEmpty sx={{ fontSize: '14px !important' }} />} label="Waiting" size="small" color="default" variant="outlined" />;
  }
}

const typeColor: Record<TaskType, string> = {
  collection: '#4f8ef7',
  monitoring: '#a855f7',
  cleanup:    '#f59e0b',
  report:     '#22c55e',
};

// lastResult mirrors the Nexus "Last result" column: Ok / Error with run duration.
function lastResult(task: ScheduledTask) {
  const run = task.last_run;
  if (!run) return <Typography variant="caption" color="text.secondary">—</Typography>;
  const dur = run.finished_at
    ? Math.max(0, (new Date(run.finished_at).getTime() - new Date(run.started_at).getTime()) / 1000)
    : null;
  const durStr = dur === null ? '' : ` [${dur < 1 ? `${Math.round(dur * 1000)}ms` : `${dur.toFixed(1)}s`}]`;
  if (run.status === 'failed') {
    return (
      <Tooltip title={run.error_msg ?? 'failed'}>
        <Typography variant="caption" sx={{ color: '#ef4444' }}>{`Error${durStr}`}</Typography>
      </Tooltip>
    );
  }
  return (
    <Tooltip title={`${run.rows_written} rows · ${run.nodes_seen} nodes`}>
      <Typography variant="caption" sx={{ color: '#22c55e' }}>{`Ok${durStr}`}</Typography>
    </Tooltip>
  );
}

// ── Task Run History Drawer ────────────────────────────────────────────────────

function runDuration(run: ScheduledRun): string | null {
  if (!run.finished_at) return null;
  const ms = new Date(run.finished_at).getTime() - new Date(run.started_at).getTime();
  const sec = ms / 1000;
  if (sec < 1) return `${Math.round(ms)}ms`;
  if (sec < 60) return `${sec.toFixed(1)}s`;
  return `${Math.floor(sec / 60)}m ${Math.round(sec % 60)}s`;
}

function runStatusIcon(status: string) {
  switch (status) {
    case 'ok':      return <CheckCircle sx={{ fontSize: 16, color: '#22c55e', flexShrink: 0 }} />;
    case 'failed':  return <Cancel sx={{ fontSize: 16, color: '#ef4444', flexShrink: 0 }} />;
    case 'running': return <Sync sx={{ fontSize: 16, color: '#4f8ef7', flexShrink: 0 }} />;
    default:        return <HourglassEmpty sx={{ fontSize: 16, color: '#64748b', flexShrink: 0 }} />;
  }
}

interface RunHistoryDrawerProps {
  probeKey: string | null;
  displayName: string;
  onClose: () => void;
}

function TaskRunHistoryDrawer({ probeKey, displayName, onClose }: RunHistoryDrawerProps) {
  const { data: runs = [], isLoading } = useQuery({
    queryKey: ['task-runs', probeKey],
    queryFn: () => tasksAPI.runs(probeKey!, 100),
    enabled: !!probeKey,
  });

  return (
    <Drawer
      anchor="right"
      open={!!probeKey}
      onClose={onClose}
      slotProps={{ paper: { sx: { width: 500, bgcolor: '#0d0f18', borderLeft: '1px solid #1e2130' } } }}
    >
      <Box sx={{ display: 'flex', alignItems: 'center', px: 2, py: 1.5, borderBottom: '1px solid #1e2130' }}>
        <History sx={{ color: 'text.secondary', mr: 1.5, fontSize: 20 }} />
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="subtitle2" noWrap>{displayName}</Typography>
          <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }}>
            {probeKey} · last 100 runs
          </Typography>
        </Box>
        <IconButton size="small" onClick={onClose} sx={{ color: 'text.secondary' }}>
          <Close fontSize="small" />
        </IconButton>
      </Box>

      <Box sx={{ overflowY: 'auto', flex: 1 }}>
        {isLoading ? (
          <LinearProgress />
        ) : runs.length === 0 ? (
          <Box sx={{ py: 8, textAlign: 'center' }}>
            <History sx={{ fontSize: 40, color: 'text.secondary', mb: 1 }} />
            <Typography variant="body2" color="text.secondary">No runs recorded yet.</Typography>
          </Box>
        ) : (
          runs.map(run => {
            const dur = runDuration(run);
            const ts = new Date(run.started_at).toLocaleString();
            return (
              <Box key={run.id}>
                <Box sx={{ px: 2, py: 1.5, display: 'flex', alignItems: 'flex-start', gap: 1.5 }}>
                  {runStatusIcon(run.status)}
                  <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                      <Typography variant="body2" sx={{ fontSize: '0.8rem', color: 'text.primary' }}>
                        {ts}
                      </Typography>
                      {dur && (
                        <Typography variant="caption" color="text.secondary">
                          {dur}
                        </Typography>
                      )}
                      {run.status === 'ok' && (
                        <Typography variant="caption" color="text.secondary">
                          · {run.rows_written} rows, {run.nodes_seen} nodes
                        </Typography>
                      )}
                    </Box>
                    {run.status === 'failed' && run.error_msg && (
                      <Box sx={{ mt: 0.75, p: 1, borderRadius: 1, bgcolor: 'rgba(239,68,68,0.08)', border: '1px solid rgba(239,68,68,0.25)' }}>
                        <Typography
                          variant="caption"
                          sx={{ color: '#ef4444', fontFamily: 'monospace', whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}
                        >
                          {run.error_msg}
                        </Typography>
                      </Box>
                    )}
                    {run.log_output && (
                      <Box sx={{ mt: 0.75, p: 1, borderRadius: 1, bgcolor: 'rgba(255,255,255,0.03)', border: '1px solid #1e2130' }}>
                        <Typography
                          variant="caption"
                          sx={{ color: '#94a3b8', fontFamily: 'monospace', whiteSpace: 'pre-wrap', wordBreak: 'break-all', fontSize: '0.7rem' }}
                        >
                          {run.log_output}
                        </Typography>
                      </Box>
                    )}
                  </Box>
                </Box>
                <Divider sx={{ borderColor: '#14161f' }} />
              </Box>
            );
          })
        )}
      </Box>
    </Drawer>
  );
}

// ── Main TasksPanel ────────────────────────────────────────────────────────────

const COLS = '1.6fr 0.9fr 1fr 1fr 1.1fr 1.1fr 0.9fr 130px';

function HeaderCell({ children }: { children: React.ReactNode }) {
  return (
    <Typography variant="caption" sx={{ color: 'text.secondary', fontWeight: 700, textTransform: 'uppercase', letterSpacing: 0.5 }}>
      {children}
    </Typography>
  );
}

interface Props { cluster?: string; }

export default function TasksPanel({ cluster }: Props) {
  const qc = useQueryClient();
  const [editing, setEditing] = useState<ScheduledTask | null>(null);
  const [historyTask, setHistoryTask] = useState<{ key: string; name: string } | null>(null);
  const [runNotice, setRunNotice] = useState('');
  const [runError, setRunError] = useState('');

  const { data: tasks = [], isLoading, isError, error, refetch } = useQuery({
    queryKey: ['scheduled-tasks'],
    queryFn: () => tasksAPI.list(),
    refetchInterval: 5000,
  });

  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ['scheduled-tasks'] });
    qc.invalidateQueries({ queryKey: ['scheduled-runs'] });
  };

  const updateMut = useMutation({
    mutationFn: ({ key, enabled, interval_seconds }: { key: string; enabled: boolean; interval_seconds: number }) =>
      tasksAPI.update(key, { enabled, interval_seconds }),
    onSuccess: () => { setEditing(null); invalidate(); },
  });

  const runMut = useMutation({
    mutationFn: (key: string) => tasksAPI.run(key),
    onMutate: () => {
      setRunNotice('');
      setRunError('');
    },
    onSuccess: (_data, key) => {
      setRunNotice(`Run requested for ${key}`);
      invalidate();
    },
    onError: (err: any) => {
      setRunError(err?.response?.data?.error || err?.message || 'Run request failed');
    },
  });

  const toggleEnabled = (t: ScheduledTask) =>
    updateMut.mutate({ key: t.probe_key, enabled: !t.enabled, interval_seconds: t.interval_seconds });

  // Group by task type for readability.
  const order: TaskType[] = ['collection', 'monitoring', 'cleanup', 'report'];
  const grouped = order
    .map(type => ({ type, items: tasks.filter(t => t.task_type === type) }))
    .filter(g => g.items.length > 0);

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
      <Card>
        <CardContent sx={{ p: '0 !important' }}>
          <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', px: 2, py: 1.5, borderBottom: '1px solid #1e2130' }}>
            <Box>
              <Typography variant="subtitle2" color="text.secondary">Scheduled Tasks</Typography>
              <Typography variant="caption" color="text.secondary">
                Background collection, monitoring, cleanup &amp; reports · auto-refreshes every 5s
              </Typography>
              {(runNotice || runError) && (
                <Typography variant="caption" sx={{ display: 'block', color: runError ? '#ef4444' : '#22c55e' }}>
                  {runError || runNotice}
                </Typography>
              )}
            </Box>
            <Tooltip title="Refresh">
              <IconButton size="small" onClick={() => refetch()} sx={{ color: 'text.secondary' }}>
                <Refresh fontSize="small" />
              </IconButton>
            </Tooltip>
          </Box>

          {isLoading ? (
            <LinearProgress />
          ) : isError ? (
            <Box sx={{ p: 3, textAlign: 'center' }}>
              <Typography variant="body2" sx={{ color: '#ef4444', mb: 1 }}>
                {String((error as any)?.message ?? 'Failed to load tasks')}
              </Typography>
              <Typography variant="caption" color="text.secondary">
                The collection scheduler may be disabled in config.
              </Typography>
            </Box>
          ) : tasks.length === 0 ? (
            <Box sx={{ py: 5, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">No scheduled tasks registered.</Typography>
            </Box>
          ) : (
            <>
              {/* Column header */}
              <Box sx={{ display: 'grid', gridTemplateColumns: COLS, gap: 1, px: 2, py: 1, borderBottom: '1px solid #1e2130', alignItems: 'center' }}>
                <HeaderCell>Name</HeaderCell>
                <HeaderCell>Type</HeaderCell>
                <HeaderCell>Status</HeaderCell>
                <HeaderCell>Schedule</HeaderCell>
                <HeaderCell>Next run</HeaderCell>
                <HeaderCell>Last run</HeaderCell>
                <HeaderCell>Last result</HeaderCell>
                <HeaderCell>Actions</HeaderCell>
              </Box>

              {grouped.map(group => (
                <Box key={group.type}>
                  {group.items.map(t => (
                    <Box
                      key={t.probe_key}
                      sx={{
                        display: 'grid', gridTemplateColumns: COLS, gap: 1, px: 2, py: 1.25,
                        borderBottom: '1px solid #14161f', alignItems: 'center',
                        opacity: t.enabled ? 1 : 0.55, '&:hover': { bgcolor: '#0f1117' },
                      }}
                    >
                      <Box sx={{ minWidth: 0 }}>
                        <Typography variant="body2" sx={{ fontWeight: 600, color: 'text.primary' }} noWrap>
                          {t.display_name}
                        </Typography>
                        <Tooltip title={t.description}>
                          <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }} noWrap>
                            {t.probe_key}
                          </Typography>
                        </Tooltip>
                      </Box>

                      <Chip
                        label={t.task_type}
                        size="small"
                        variant="outlined"
                        sx={{ fontSize: '0.65rem', height: 20, color: typeColor[t.task_type], borderColor: typeColor[t.task_type], width: 'fit-content' }}
                      />

                      <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, flexWrap: 'wrap' }}>
                        {statusChip(t.status)}
                        {t.trigger_requested_at && t.status !== 'running' && (
                          <Chip label="Queued" size="small" color="info" variant="outlined" />
                        )}
                      </Box>

                      <Typography variant="body2" sx={{ fontFamily: 'monospace', fontSize: '0.8rem' }}>
                        {scheduleLabel(t.interval_seconds)}
                      </Typography>

                      <Typography variant="caption" color="text.secondary">
                        {t.trigger_requested_at ? `queued ${relativeTime(t.trigger_requested_at)}` : t.enabled ? relativeTime(t.next_run_at) : '—'}
                      </Typography>

                      <Typography variant="caption" color="text.secondary">
                        {relativeTime(t.last_run?.started_at)}
                      </Typography>

                      {lastResult(t)}

                      <Box sx={{ display: 'flex', alignItems: 'center' }}>
                        <Tooltip title="Run now">
                          <span>
                            <IconButton
                              size="small"
                              onClick={() => runMut.mutate(t.probe_key)}
                              disabled={t.status === 'running' || !!t.trigger_requested_at || runMut.isPending}
                              sx={{ color: '#22c55e' }}
                            >
                              <PlayArrow fontSize="small" />
                            </IconButton>
                          </span>
                        </Tooltip>
                        <Tooltip title="Run history">
                          <IconButton
                            size="small"
                            onClick={() => setHistoryTask({ key: t.probe_key, name: t.display_name })}
                            sx={{ color: 'text.secondary' }}
                          >
                            <History fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title="Edit schedule">
                          <IconButton size="small" onClick={() => setEditing(t)} sx={{ color: 'text.secondary' }}>
                            <Edit fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title={t.enabled ? 'Disable' : 'Enable'}>
                          <Switch size="small" checked={t.enabled} onChange={() => toggleEnabled(t)} />
                        </Tooltip>
                      </Box>
                    </Box>
                  ))}
                </Box>
              ))}
            </>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardContent sx={{ p: '0 !important' }}>
          <OperationsList cluster={cluster} />
        </CardContent>
      </Card>

      <EditScheduleDialog
        task={editing}
        saving={updateMut.isPending}
        onClose={() => setEditing(null)}
        onSave={(key, enabled, interval_seconds) => updateMut.mutate({ key, enabled, interval_seconds })}
      />

      <TaskRunHistoryDrawer
        probeKey={historyTask?.key ?? null}
        displayName={historyTask?.name ?? ''}
        onClose={() => setHistoryTask(null)}
      />
    </Box>
  );
}
