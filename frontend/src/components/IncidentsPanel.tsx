import { useMemo, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { incidentsAPI } from '@/api/endpoints';
import type { IncidentEvent } from '@/types';

import Box from '@mui/material/Box';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Chip from '@mui/material/Chip';
import Divider from '@mui/material/Divider';
import FormControlLabel from '@mui/material/FormControlLabel';
import LinearProgress from '@mui/material/LinearProgress';
import MenuItem from '@mui/material/MenuItem';
import Select from '@mui/material/Select';
import Switch from '@mui/material/Switch';
import Typography from '@mui/material/Typography';
import WarningAmber from '@mui/icons-material/WarningAmber';
import Markdown from './ui/Markdown';

interface Props {
  cluster: string;
}

const severityColor: Record<string, 'error' | 'warning' | 'info'> = {
  critical: 'error',
  warning: 'warning',
  info: 'info',
};

function fmtDate(iso: string) {
  return new Date(iso).toLocaleString();
}

function fmtDuration(startISO: string, endISO?: string) {
  const start = new Date(startISO).getTime();
  const end = endISO ? new Date(endISO).getTime() : Date.now();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) return '-';
  const minutes = Math.floor((end - start) / 60000);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return `${hours}h ${minutes % 60}m`;
  const days = Math.floor(hours / 24);
  return `${days}d ${hours % 24}h`;
}

function fmtNum(n?: number) {
  if (n == null) return '-';
  if (Math.abs(n) >= 1000) return n.toLocaleString(undefined, { maximumFractionDigits: 0 });
  if (Math.abs(n) >= 1) return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
  return n.toPrecision(2);
}

function SummaryCard({ label, value, tone }: { label: string; value: number; tone?: string }) {
  return (
    <Card>
      <CardContent sx={{ py: 2 }}>
        <Typography variant="caption" color="text.secondary">{label}</Typography>
        <Typography variant="h5" sx={{ color: tone ?? 'text.primary', mt: 0.5 }}>{value}</Typography>
      </CardContent>
    </Card>
  );
}

function IncidentRow({ incident, cluster }: { incident: IncidentEvent; cluster: string }) {
  return (
    <Box sx={{ px: 2, py: 1.5 }}>
      <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 1.5 }}>
        <WarningAmber sx={{ fontSize: 18, color: incident.severity === 'critical' ? '#ef4444' : incident.severity === 'warning' ? '#f59e0b' : '#38bdf8', mt: 0.25 }} />
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
            <Chip size="small" label={incident.severity} color={severityColor[incident.severity]} variant="outlined" />
            <Typography variant="body2" sx={{ fontWeight: 700 }}>{incident.metric}</Typography>
            <Typography variant="caption" color="text.secondary">{incident.kind}</Typography>
            <Chip size="small" label={incident.active ? 'active' : 'resolved'} variant="outlined" />
          </Box>
          <Typography variant="body2" sx={{ mt: 0.75 }}>{incident.description}</Typography>
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>
            Node{' '}
            <RouterLink to={`/${cluster}/advisor?hostname=${encodeURIComponent(incident.node_hostname)}`} style={{ color: '#4f8ef7' }}>
              {incident.node_hostname}
            </RouterLink>
            {' '}· observed {fmtNum(incident.observed)}{incident.unit ? ` ${incident.unit}` : ''} · baseline {fmtNum(incident.baseline)}
          </Typography>
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.25 }}>
            Started {fmtDate(incident.started_at)} · last seen {fmtDate(incident.last_seen_at)} · duration {fmtDuration(incident.started_at, incident.resolved_at)}
            {incident.resolved_at ? ` · resolved ${fmtDate(incident.resolved_at)}` : ''}
          </Typography>
          {incident.assessment && (
            <Box sx={{ mt: 1, p: 1.25, border: '1px solid rgba(168,85,247,0.35)', bgcolor: 'rgba(168,85,247,0.08)', borderRadius: 1 }}>
              <Typography variant="caption" sx={{ color: '#c4b5fd', display: 'block', mb: 0.5 }}>
                AI assessment{incident.assessment_model ? ` · ${incident.assessment_model}` : ''}
              </Typography>
              <Markdown text={incident.assessment} />
            </Box>
          )}
        </Box>
      </Box>
    </Box>
  );
}

export default function IncidentsPanel({ cluster }: Props) {
  const [since, setSince] = useState('168h');
  const [severity, setSeverity] = useState('');
  const [activeOnly, setActiveOnly] = useState(false);

  const { data, isLoading, isError } = useQuery({
    queryKey: ['cluster-incidents', cluster, since, severity, activeOnly],
    queryFn: () => incidentsAPI.list(cluster, { since, severity, active: activeOnly, limit: 200 }),
    refetchInterval: 30_000,
  });
  const incidents = useMemo(() => data?.incidents ?? [], [data]);

  const summary = useMemo(() => ({
    active: incidents.filter(i => i.active).length,
    critical: incidents.filter(i => i.severity === 'critical').length,
    warning: incidents.filter(i => i.severity === 'warning').length,
    resolved: incidents.filter(i => !i.active).length,
  }), [incidents]);

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
      <Card>
        <CardContent sx={{ display: 'flex', alignItems: 'center', gap: 2, flexWrap: 'wrap' }}>
          <WarningAmber sx={{ color: 'text.secondary' }} />
          <Box sx={{ flex: 1, minWidth: 220 }}>
            <Typography variant="subtitle2" color="text.secondary">Incidents</Typography>
            <Typography variant="caption" color="text.secondary">
              Cluster anomaly timeline from Incident Radar events.
            </Typography>
          </Box>
          <Select size="small" value={since} onChange={(e) => setSince(e.target.value)} sx={{ minWidth: 120 }}>
            <MenuItem value="24h">24h</MenuItem>
            <MenuItem value="168h">7d</MenuItem>
            <MenuItem value="720h">30d</MenuItem>
          </Select>
          <Select size="small" value={severity} onChange={(e) => setSeverity(e.target.value)} displayEmpty sx={{ minWidth: 130 }}>
            <MenuItem value="">All severity</MenuItem>
            <MenuItem value="critical">Critical</MenuItem>
            <MenuItem value="warning">Warning</MenuItem>
            <MenuItem value="info">Info</MenuItem>
          </Select>
          <FormControlLabel
            control={<Switch checked={activeOnly} onChange={(e) => setActiveOnly(e.target.checked)} />}
            label={<Typography variant="caption">Active only</Typography>}
          />
        </CardContent>
      </Card>

      {isLoading ? (
        <LinearProgress />
      ) : isError ? (
        <Card><CardContent><Typography color="error">Failed to load incidents.</Typography></CardContent></Card>
      ) : (
        <>
          <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: 2 }}>
            <SummaryCard label="Active" value={summary.active} tone={summary.active ? '#ef4444' : '#22c55e'} />
            <SummaryCard label="Critical" value={summary.critical} tone={summary.critical ? '#ef4444' : '#22c55e'} />
            <SummaryCard label="Warning" value={summary.warning} tone={summary.warning ? '#f59e0b' : '#22c55e'} />
            <SummaryCard label="Resolved" value={summary.resolved} />
          </Box>

          <Card>
            <CardContent sx={{ p: '0 !important' }}>
              {incidents.length === 0 ? (
                <Box sx={{ py: 6, textAlign: 'center' }}>
                  <WarningAmber sx={{ color: 'text.secondary', fontSize: 42, mb: 1 }} />
                  <Typography variant="body2" color="text.secondary">
                    No incident events in selected window.
                  </Typography>
                </Box>
              ) : (
                incidents.map((incident, i) => (
                  <Box key={incident.id}>
                    <IncidentRow incident={incident} cluster={cluster} />
                    {i < incidents.length - 1 && <Divider sx={{ borderColor: '#14161f' }} />}
                  </Box>
                ))
              )}
            </CardContent>
          </Card>
        </>
      )}
    </Box>
  );
}
