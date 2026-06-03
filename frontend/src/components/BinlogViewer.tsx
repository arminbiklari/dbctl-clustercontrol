import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { binlogAPI } from '@/api/endpoints';
import Refresh from '@mui/icons-material/Refresh';
import InfoIcon from '@mui/icons-material/Info';

interface Props { cluster: string; }

export default function BinlogViewer({ cluster }: Props) {
  const [limit, setLimit] = useState(50);

  const { data: status, isLoading: statusLoading, error: statusError, refetch: refetchStatus } = useQuery({
    queryKey: ['binlog-status', cluster],
    queryFn: () => binlogAPI.status(cluster),
    refetchInterval: (query) => (query.state.error ? false : 30_000),
    retry: false,
  });

  const { data: events, isLoading: eventsLoading, refetch: refetchEvents } = useQuery({
    queryKey: ['binlog-events', cluster, limit],
    queryFn: () => binlogAPI.events(cluster, limit),
    retry: false,
  });

  const handleRefresh = () => { refetchStatus(); refetchEvents(); };

  if (statusLoading) {
    return <div className="text-center py-10 text-db-muted">Loading binlog data…</div>;
  }

  if (statusError) {
    const axiosErr = statusError as any;
    const apiMsg: string = axiosErr?.response?.data?.error ?? String(statusError);
    const isCredential = apiMsg.toLowerCase().includes('credential') ||
      apiMsg.toLowerCase().includes('decrypt') ||
      axiosErr?.response?.status === 503;
    return (
      <div className="flex items-start gap-3 p-4 rounded-lg bg-db-surface border border-db-danger text-sm">
        <InfoIcon className="w-5 h-5 text-db-danger mt-0.5 shrink-0" />
        <div>
          <strong className="text-db-danger">{isCredential ? 'Credential Error' : 'Binlog Unavailable'}</strong>
          <p className="text-db-muted mt-1">{isCredential
            ? 'Cluster credentials are not configured — go to Settings to set them up.'
            : apiMsg}
          </p>
          <button onClick={handleRefresh} className="mt-2 text-xs text-db-accent underline">Retry</button>
        </div>
      </div>
    );
  }

  const lagEntries = Object.entries(status?.replica_lag_per_node ?? {});

  return (
    <div className="space-y-4">

      {/* ── Master binlog status ────────────────────────────────────────── */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-xs font-semibold uppercase text-db-muted">Master Binlog</h3>
          <button onClick={handleRefresh} className="p-1.5 hover:bg-db-border rounded">
            <Refresh className="w-4 h-4 text-db-accent" />
          </button>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
          <div>
            <div className="text-xs text-db-muted mb-1">File</div>
            <div className="font-mono text-sm text-db-text">{status?.master_binlog_file || '—'}</div>
          </div>
          <div>
            <div className="text-xs text-db-muted mb-1">Position</div>
            <div className="font-mono text-sm text-db-text">
              {status?.master_binlog_pos != null ? status.master_binlog_pos.toLocaleString() : '—'}
            </div>
          </div>
          <div>
            <div className="text-xs text-db-muted mb-1">GTID Set</div>
            <div className="font-mono text-xs text-db-text break-all leading-relaxed">
              {status?.master_gtid || '—'}
            </div>
          </div>
        </div>
      </div>

      {/* ── Replica lag ─────────────────────────────────────────────────── */}
      {lagEntries.length > 0 && (
        <div className="bg-db-surface border border-db-border rounded-lg p-4">
          <h3 className="text-xs font-semibold uppercase text-db-muted mb-3">Replica Lag</h3>
          <div className="space-y-3">
            {lagEntries.map(([node, lag]) => (
              <div key={node} className="flex items-center gap-3">
                <span className="font-mono text-sm text-db-text w-48 shrink-0 truncate" title={node}>{node}</span>
                <div className="flex-1 bg-db-border rounded-full h-2">
                  <div
                    className={`h-2 rounded-full transition-all ${
                      lag < 5 ? 'bg-green-500' : lag < 30 ? 'bg-amber-500' : 'bg-red-500'
                    }`}
                    style={{ width: `${Math.min(lag / 60 * 100, 100)}%` }}
                  />
                </div>
                <span className={`text-sm w-12 text-right font-mono ${
                  lag < 5 ? 'text-green-400' : lag < 30 ? 'text-amber-400' : 'text-red-400'
                }`}>{lag}s</span>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* ── Recent binlog events ─────────────────────────────────────────── */}
      <div className="bg-db-surface border border-db-border rounded-lg overflow-hidden">
        <div className="flex items-center justify-between px-4 py-3 border-b border-db-border">
          <h3 className="text-xs font-semibold uppercase text-db-muted">Recent Binlog Events</h3>
          <select
            value={limit}
            onChange={e => setLimit(Number(e.target.value))}
            className="bg-db-bg border border-db-border rounded px-2 py-1 text-xs text-db-text"
          >
            <option value={20}>20</option>
            <option value={50}>50</option>
            <option value={100}>100</option>
          </select>
        </div>

        {eventsLoading ? (
          <div className="px-4 py-6 text-center text-sm text-db-muted">Loading…</div>
        ) : events?.events?.length ? (
          <div className="overflow-x-auto max-h-96 overflow-y-auto">
            <table className="w-full text-xs">
              <thead className="sticky top-0 bg-db-bg">
                <tr className="border-b border-db-border">
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">File</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Pos</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Type</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Info</th>
                </tr>
              </thead>
              <tbody>
                {events.events.map((ev, i) => (
                  <tr key={i} className="border-b border-db-border last:border-0 hover:bg-db-bg">
                    <td className="py-1.5 px-3 font-mono text-db-muted">{ev.log_file}</td>
                    <td className="py-1.5 px-3 font-mono text-db-muted">{ev.log_pos}</td>
                    <td className="py-1.5 px-3">
                      <span className="px-1.5 py-0.5 rounded text-xs bg-blue-900 text-blue-300">{ev.event_type}</span>
                    </td>
                    <td className="py-1.5 px-3 text-db-muted max-w-md truncate" title={ev.query ?? ''}>
                      {ev.query || '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="px-4 py-6 flex items-start gap-3 text-sm text-db-muted">
            <InfoIcon className="w-4 h-4 mt-0.5 shrink-0 text-db-accent" />
            <span>
              No events available. This can happen when binary logging is disabled,
              the current log is empty, or the replication user lacks{' '}
              <code className="text-db-accent">REPLICATION CLIENT</code> privilege.
              Check that <code className="text-db-accent">log_bin = ON</code> on the master node.
            </span>
          </div>
        )}
      </div>
    </div>
  );
}
