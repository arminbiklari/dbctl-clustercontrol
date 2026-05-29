import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { binlogAPI } from '@/api/endpoints';
import { RefreshCw } from 'lucide-react';

interface BinlogViewerProps {
  cluster: string;
}

function BinlogViewer({ cluster }: BinlogViewerProps) {
  const [limit, setLimit] = useState(50);
  const [offset, setOffset] = useState(0);

  const { data: status, isLoading: statusLoading, refetch: refetchStatus } = useQuery({
    queryKey: ['binlog-status', cluster],
    queryFn: async () => {
      const response = await binlogAPI.status(cluster);
      return response.data;
    },
  });

  const { data: events, isLoading: eventsLoading, refetch: refetchEvents } = useQuery({
    queryKey: ['binlog-events', cluster, limit, offset],
    queryFn: async () => {
      const response = await binlogAPI.events(cluster, limit, offset);
      return response.data;
    },
  });

  const handleRefresh = () => {
    refetchStatus();
    refetchEvents();
  };

  if (statusLoading || eventsLoading) {
    return <div className="text-center py-8 text-db-muted">Loading binlog data...</div>;
  }

  return (
    <div className="space-y-6">
      {/* Binlog Status Card */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-db-muted text-xs font-semibold uppercase">Binlog Status</h3>
          <button
            onClick={handleRefresh}
            className="p-2 hover:bg-db-border rounded transition-colors"
            title="Refresh"
          >
            <RefreshCw className="w-4 h-4 text-db-accent" />
          </button>
        </div>

        <div className="grid grid-cols-3 gap-4">
          <div>
            <div className="text-db-muted text-xs mb-1">Binlog File</div>
            <div className="font-mono text-db-text">{status?.master_binlog_file || '—'}</div>
          </div>
          <div>
            <div className="text-db-muted text-xs mb-1">Binlog Position</div>
            <div className="font-mono text-db-text">{status?.master_binlog_pos || '—'}</div>
          </div>
          <div>
            <div className="text-db-muted text-xs mb-1">GTID</div>
            <div className="font-mono text-xs text-db-text">{status?.master_gtid || '—'}</div>
          </div>
        </div>
      </div>

      {/* Replica Lag Per Node */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <h3 className="text-db-muted text-xs font-semibold uppercase mb-4">Replica Lag by Node</h3>
        <div className="space-y-2">
          {status?.replica_lag_per_node &&
            Object.entries(status.replica_lag_per_node).map(([node, lag]) => (
              <div key={node} className="flex items-center justify-between">
                <span className="font-mono text-sm text-db-text">{node}</span>
                <div className="flex items-center gap-2">
                  <div className="w-48 bg-db-border rounded-full h-2">
                    <div
                      className={`h-2 rounded-full ${
                        lag < 5 ? 'bg-db-success' : lag < 10 ? 'bg-db-warning' : 'bg-db-danger'
                      }`}
                      style={{ width: `${Math.min(lag * 10, 100)}%` }}
                    />
                  </div>
                  <span className="text-sm text-db-muted w-12 text-right">{lag}s</span>
                </div>
              </div>
            ))}
        </div>
      </div>

      {/* Binlog Events */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4 overflow-x-auto">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-db-muted text-xs font-semibold uppercase">Recent Events</h3>
          <div className="flex gap-2 items-center text-xs">
            <select
              value={limit}
              onChange={(e) => setLimit(Number(e.target.value))}
              className="bg-db-bg border border-db-border rounded px-2 py-1 text-db-text"
            >
              <option value={10}>10</option>
              <option value={50}>50</option>
              <option value={100}>100</option>
            </select>
          </div>
        </div>

        {events && events.events && events.events.length > 0 ? (
          <>
            <table className="w-full text-xs">
              <thead>
                <tr className="border-b border-db-border">
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Timestamp</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">File</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Position</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Type</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">User</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold">Database</th>
                </tr>
              </thead>
              <tbody>
                {events.events.map((event, idx) => (
                  <tr key={idx} className="border-b border-db-border hover:bg-db-bg">
                    <td className="py-2 px-3 text-db-muted">{event.timestamp}</td>
                    <td className="py-2 px-3 font-mono">{event.log_file}</td>
                    <td className="py-2 px-3 font-mono">{event.log_pos}</td>
                    <td className="py-2 px-3">
                      <span className="px-2 py-1 rounded bg-db-accent bg-opacity-20 text-db-accent">
                        {event.event_type}
                      </span>
                    </td>
                    <td className="py-2 px-3 text-db-muted">{event.user || '—'}</td>
                    <td className="py-2 px-3 text-db-muted">{event.database || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </>
        ) : (
          <div className="text-center py-8 text-db-muted">No events found</div>
        )}
      </div>
    </div>
  );
}

export default BinlogViewer;
