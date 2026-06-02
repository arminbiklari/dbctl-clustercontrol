import { useState } from 'react';
import Dialog from '@mui/material/Dialog';
import DialogTitle from '@mui/material/DialogTitle';
import DialogContent from '@mui/material/DialogContent';
import DialogActions from '@mui/material/DialogActions';
import Button from '@mui/material/Button';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import TextField from '@mui/material/TextField';
import MenuItem from '@mui/material/MenuItem';
import FormControlLabel from '@mui/material/FormControlLabel';
import Switch from '@mui/material/Switch';
import type { ScheduledTask } from '@/types';

// Interval presets (seconds). 0 == manual (run-now only).
const PRESETS: { label: string; seconds: number }[] = [
  { label: 'Manual (run-now only)', seconds: 0 },
  { label: 'Every 5 seconds', seconds: 5 },
  { label: 'Every 10 seconds', seconds: 10 },
  { label: 'Every 15 seconds', seconds: 15 },
  { label: 'Every 30 seconds', seconds: 30 },
  { label: 'Every minute', seconds: 60 },
  { label: 'Every 5 minutes', seconds: 300 },
  { label: 'Every 15 minutes', seconds: 900 },
  { label: 'Hourly', seconds: 3600 },
  { label: 'Every 6 hours', seconds: 21600 },
  { label: 'Daily', seconds: 86400 },
  { label: 'Weekly', seconds: 604800 },
  { label: 'Monthly', seconds: 2592000 },
  { label: 'Custom…', seconds: -1 },
];

interface Props {
  task: ScheduledTask | null;
  onClose: () => void;
  onSave: (key: string, enabled: boolean, intervalSeconds: number) => void;
  saving?: boolean;
}

export default function EditScheduleDialog({ task, onClose, onSave, saving }: Props) {
  const matchPreset = (sec: number) =>
    PRESETS.some(p => p.seconds === sec) ? sec : -1;

  const [enabled, setEnabled] = useState(task?.enabled ?? true);
  const [preset, setPreset] = useState<number>(matchPreset(task?.interval_seconds ?? 0));
  const [custom, setCustom] = useState<number>(task?.interval_seconds ?? 60);

  if (!task) return null;

  const intervalSeconds = preset === -1 ? Math.max(0, Math.floor(custom)) : preset;

  return (
    <Dialog open={!!task} onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>
        Edit schedule
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
          {task.display_name} · <span style={{ fontFamily: 'monospace' }}>{task.probe_key}</span>
        </Typography>
      </DialogTitle>
      <DialogContent>
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2, mt: 1 }}>
          <FormControlLabel
            control={<Switch checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />}
            label={enabled ? 'Enabled' : 'Disabled'}
          />
          <TextField
            select
            label="Schedule"
            value={preset}
            onChange={(e) => setPreset(Number(e.target.value))}
            size="small"
            fullWidth
          >
            {PRESETS.map(p => (
              <MenuItem key={p.seconds} value={p.seconds}>{p.label}</MenuItem>
            ))}
          </TextField>
          {preset === -1 && (
            <TextField
              label="Interval (seconds)"
              type="number"
              value={custom}
              onChange={(e) => setCustom(Number(e.target.value))}
              size="small"
              fullWidth
              helperText="0 = manual (run-now only)"
            />
          )}
        </Box>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving}>Cancel</Button>
        <Button
          variant="contained"
          onClick={() => onSave(task.probe_key, enabled, intervalSeconds)}
          disabled={saving}
        >
          Save
        </Button>
      </DialogActions>
    </Dialog>
  );
}
