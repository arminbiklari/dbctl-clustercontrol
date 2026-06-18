import { useState, useCallback, useEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import { auditAPI } from '@/api/endpoints';
import type { AuditEntry } from '@/types';
import RefreshButton from './RefreshButton';

interface AuditLogProps {
  cluster?: string;
}

const PER_PAGE_OPTIONS = [25, 50, 100];

function resultBadge(result: string) {
  switch (result) {
    case 'success': return 'bg-green-900 text-green-200';
    case 'error':   return 'bg-red-900 text-red-200';
    default:        return 'bg-yellow-900 text-yellow-200';
  }
}

function actionBadge(action: string) {
  if (action.includes('delete') || action.includes('drop') || action.includes('kill')) return 'bg-red-900 text-red-200';
  if (action.includes('create') || action.includes('add') || action.includes('grant')) return 'bg-green-900 text-green-200';
  if (action.includes('update') || action.includes('change') || action.includes('set') || action.includes('reset')) return 'bg-yellow-900 text-yellow-200';
  if (action.includes('auth')) return 'bg-purple-900 text-purple-200';
  return 'bg-blue-900 text-blue-200';
}

function methodBadge(method: string) {
  switch (method.toUpperCase()) {
    case 'GET':    return 'bg-gray-700 text-gray-300';
    case 'POST':   return 'bg-blue-900 text-blue-200';
    case 'PUT':    return 'bg-yellow-900 text-yellow-200';
    case 'DELETE': return 'bg-red-900 text-red-200';
    default:       return 'bg-gray-700 text-gray-300';
  }
}

export function AuditLog({ cluster }: AuditLogProps) {
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(50);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [autoRefresh, setAutoRefresh] = useState(false);
  const [countdown, setCountdown] = useState(30);

  // Filters
  const [actionFilter, setActionFilter] = useState('');
  const [usernameFilter, setUsernameFilter] = useState('');
  const [resultFilter, setResultFilter] = useState('');
  const [ipFilter, setIpFilter] = useState('');
  const [sinceFilter, setSinceFilter] = useState('');
  const [untilFilter, setUntilFilter] = useState('');

  const filters = {
    cluster,
    action_type: actionFilter || undefined,
    username: usernameFilter || undefined,
    result: resultFilter || undefined,
    ip: ipFilter || undefined,
    since: sinceFilter ? new Date(sinceFilter).toISOString() : undefined,
    until: untilFilter ? new Date(untilFilter).toISOString() : undefined,
    page,
    per_page: perPage,
  };

  const { data, refetch, isFetching } = useQuery({
    queryKey: ['auditLog', filters],
    queryFn: () => auditAPI.list(filters),
    refetchInterval: autoRefresh ? 30000 : false,
  });

  const entries: AuditEntry[] = data?.entries ?? [];
  const total = data?.total ?? 0;
  const totalPages = Math.ceil(total / perPage) || 1;

  // Auto-refresh countdown.
  useEffect(() => {
    if (!autoRefresh) { setCountdown(30); return; }
    const interval = setInterval(() => {
      setCountdown(c => {
        if (c <= 1) { setCountdown(30); return 30; }
        return c - 1;
      });
    }, 1000);
    return () => clearInterval(interval);
  }, [autoRefresh]);

  const resetFilters = useCallback(() => {
    setActionFilter('');
    setUsernameFilter('');
    setResultFilter('');
    setIpFilter('');
    setSinceFilter('');
    setUntilFilter('');
    setPage(1);
  }, []);

  const handleExport = useCallback(async () => {
    try {
      const blob = await auditAPI.exportCSV({
        cluster,
        action_type: actionFilter || undefined,
        username: usernameFilter || undefined,
        result: resultFilter || undefined,
        since: sinceFilter ? new Date(sinceFilter).toISOString() : undefined,
        until: untilFilter ? new Date(untilFilter).toISOString() : undefined,
      });
      if (!blob) return;
      const url = URL.createObjectURL(blob as unknown as Blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `audit-${new Date().toISOString().slice(0, 10)}.csv`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      console.error('Audit CSV export failed', err);
    }
  }, [cluster, actionFilter, usernameFilter, resultFilter, sinceFilter, untilFilter]);

  const hasFilters = !!(actionFilter || usernameFilter || resultFilter || ipFilter || sinceFilter || untilFilter);

  return (
    <div className="space-y-4 p-4">
      {/* Header */}
      <div className="flex items-center justify-between flex-wrap gap-2">
        <h2 className="text-xl font-bold text-gray-100">Audit Log</h2>
        <div className="flex items-center gap-2">
          <button
            onClick={handleExport}
            className="px-3 py-1.5 text-sm bg-gray-700 hover:bg-gray-600 text-gray-200 rounded border border-gray-600"
          >
            Export CSV
          </button>
          <button
            onClick={() => setAutoRefresh(r => !r)}
            className={`px-3 py-1.5 text-sm rounded border ${autoRefresh ? 'bg-green-900 border-green-700 text-green-200' : 'bg-gray-700 border-gray-600 text-gray-200 hover:bg-gray-600'}`}
          >
            {autoRefresh ? `Auto-refresh (${countdown}s)` : 'Auto-refresh'}
          </button>
          <RefreshButton onRefresh={() => refetch()} busy={isFetching} />
        </div>
      </div>

      {/* Stats bar */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <StatCard label="Total entries" value={total.toLocaleString()} color="text-gray-100" />
        <StatCard
          label="Errors"
          value={entries.filter(e => e.result === 'error').length.toString()}
          color="text-red-300"
        />
        <StatCard
          label="Unique users"
          value={new Set(entries.map(e => e.user).filter(Boolean)).size.toString()}
          color="text-blue-300"
        />
        <StatCard
          label="Write ops"
          value={entries.filter(e => e.http_method !== 'GET').length.toString()}
          color="text-yellow-300"
        />
      </div>

      {/* Filters */}
      <div className="bg-gray-800 rounded border border-gray-700 p-3 space-y-3">
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
          <input
            type="text"
            placeholder="Filter by user..."
            value={usernameFilter}
            onChange={e => { setUsernameFilter(e.target.value); setPage(1); }}
            className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
          />
          <input
            type="text"
            placeholder="Filter by action..."
            value={actionFilter}
            onChange={e => { setActionFilter(e.target.value); setPage(1); }}
            className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
          />
          <input
            type="text"
            placeholder="Filter by IP..."
            value={ipFilter}
            onChange={e => { setIpFilter(e.target.value); setPage(1); }}
            className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
          />
          <select
            value={resultFilter}
            onChange={e => { setResultFilter(e.target.value); setPage(1); }}
            className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
          >
            <option value="">All results</option>
            <option value="success">Success</option>
            <option value="error">Error</option>
            <option value="pending">Pending</option>
          </select>
          <input
            type="datetime-local"
            value={sinceFilter}
            onChange={e => { setSinceFilter(e.target.value); setPage(1); }}
            className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
            title="From date"
          />
          <input
            type="datetime-local"
            value={untilFilter}
            onChange={e => { setUntilFilter(e.target.value); setPage(1); }}
            className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
            title="Until date"
          />
        </div>
        {hasFilters && (
          <button
            onClick={resetFilters}
            className="text-sm text-gray-400 hover:text-gray-200 underline"
          >
            Clear all filters
          </button>
        )}
      </div>

      {/* Table */}
      <div className="overflow-x-auto bg-gray-800 rounded border border-gray-700">
        {isFetching && (
          <div className="text-center py-2 text-xs text-gray-500">Refreshing…</div>
        )}
        <table className="min-w-full text-sm">
          <thead>
            <tr className="border-b border-gray-700 text-left text-gray-400">
              <th className="px-3 py-2 whitespace-nowrap">Timestamp</th>
              <th className="px-3 py-2">User</th>
              <th className="px-3 py-2">IP</th>
              <th className="px-3 py-2">Method</th>
              <th className="px-3 py-2">Action</th>
              <th className="px-3 py-2">Cluster</th>
              <th className="px-3 py-2">Node</th>
              <th className="px-3 py-2">Status</th>
              <th className="px-3 py-2">Duration</th>
              <th className="px-3 py-2">Result</th>
              <th className="px-3 py-2 text-center">Details</th>
            </tr>
          </thead>
          <tbody>
            {entries.length === 0 && !isFetching && (
              <tr>
                <td colSpan={11} className="px-3 py-8 text-center text-gray-500">
                  No audit entries found
                </td>
              </tr>
            )}
            {entries.map(e => (
              <>
                <tr
                  key={e.id}
                  className={`border-b border-gray-700 hover:bg-gray-750 ${expandedId === e.id ? 'bg-gray-750' : ''}`}
                >
                  <td className="px-3 py-2 whitespace-nowrap text-xs text-gray-400">
                    {new Date(e.timestamp).toLocaleString()}
                  </td>
                  <td className="px-3 py-2 text-gray-300 max-w-[120px] truncate">{e.user || '—'}</td>
                  <td className="px-3 py-2 text-gray-400 text-xs font-mono">{e.ip_address || '—'}</td>
                  <td className="px-3 py-2">
                    {e.http_method && (
                      <span className={`px-1.5 py-0.5 rounded text-xs font-mono font-bold ${methodBadge(e.http_method)}`}>
                        {e.http_method}
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-2">
                    <span className={`px-2 py-0.5 rounded text-xs font-semibold ${actionBadge(e.action)}`}>
                      {e.action}
                    </span>
                  </td>
                  <td className="px-3 py-2 text-gray-300 text-xs">{e.cluster || '—'}</td>
                  <td className="px-3 py-2 text-gray-400 text-xs">{e.node || '—'}</td>
                  <td className="px-3 py-2 text-xs font-mono text-gray-400">{e.status_code || '—'}</td>
                  <td className="px-3 py-2 text-xs text-gray-400">{e.duration_ms ? `${e.duration_ms}ms` : '—'}</td>
                  <td className="px-3 py-2">
                    <span className={`px-2 py-0.5 rounded text-xs font-semibold ${resultBadge(e.result)}`}>
                      {e.result}
                    </span>
                  </td>
                  <td className="px-3 py-2 text-center">
                    <button
                      onClick={() => setExpandedId(expandedId === e.id ? null : e.id)}
                      className="text-blue-400 hover:text-blue-300 text-xs"
                    >
                      {expandedId === e.id ? '▼' : '▶'}
                    </button>
                  </td>
                </tr>
                {expandedId === e.id && (
                  <tr key={`${e.id}-expanded`} className="bg-gray-900">
                    <td colSpan={11} className="px-4 py-3">
                      <div className="space-y-2 text-sm">
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                          <div>
                            <span className="text-gray-400 text-xs uppercase tracking-wide">API Path</span>
                            <div className="font-mono text-xs text-gray-300 mt-0.5 break-all">{e.api_path || '—'}</div>
                          </div>
                          <div>
                            <span className="text-gray-400 text-xs uppercase tracking-wide">Request ID</span>
                            <div className="font-mono text-xs text-gray-300 mt-0.5">{e.request_id || '—'}</div>
                          </div>
                        </div>
                        {e.details && Object.keys(e.details).length > 0 && (
                          <div>
                            <span className="text-gray-400 text-xs uppercase tracking-wide">Details</span>
                            <pre className="bg-gray-800 border border-gray-700 p-2 rounded mt-1 text-xs text-gray-300 overflow-auto max-h-48">
                              {JSON.stringify(e.details, null, 2)}
                            </pre>
                          </div>
                        )}
                        {e.error && (
                          <div>
                            <span className="text-gray-400 text-xs uppercase tracking-wide">Error</span>
                            <div className="text-red-300 text-xs mt-0.5 font-mono break-all">{e.error}</div>
                          </div>
                        )}
                      </div>
                    </td>
                  </tr>
                )}
              </>
            ))}
          </tbody>
        </table>
      </div>

      {/* Pagination footer */}
      <div className="flex items-center justify-between flex-wrap gap-3 text-sm text-gray-400">
        <div className="flex items-center gap-2">
          <span>Rows per page:</span>
          <select
            value={perPage}
            onChange={e => { setPerPage(Number(e.target.value)); setPage(1); }}
            className="bg-gray-700 border border-gray-600 rounded px-2 py-1 text-gray-200 text-sm"
          >
            {PER_PAGE_OPTIONS.map(n => (
              <option key={n} value={n}>{n}</option>
            ))}
          </select>
          <span>
            {total === 0 ? 'No entries' : `${(page - 1) * perPage + 1}–${Math.min(page * perPage, total)} of ${total.toLocaleString()}`}
          </span>
        </div>
        <div className="flex items-center gap-1">
          <PaginationButton label="«" disabled={page <= 1} onClick={() => setPage(1)} />
          <PaginationButton label="‹" disabled={page <= 1} onClick={() => setPage(p => p - 1)} />
          {paginationRange(page, totalPages).map((p, i) =>
            p === '…' ? (
              <span key={`ellipsis-${i}`} className="px-2 text-gray-500">…</span>
            ) : (
              <PaginationButton
                key={p}
                label={String(p)}
                active={p === page}
                onClick={() => setPage(Number(p))}
              />
            )
          )}
          <PaginationButton label="›" disabled={page >= totalPages} onClick={() => setPage(p => p + 1)} />
          <PaginationButton label="»" disabled={page >= totalPages} onClick={() => setPage(totalPages)} />
        </div>
      </div>
    </div>
  );
}

function StatCard({ label, value, color }: { label: string; value: string; color: string }) {
  return (
    <div className="bg-gray-800 border border-gray-700 rounded p-3">
      <div className={`text-xl font-bold ${color}`}>{value}</div>
      <div className="text-xs text-gray-500 mt-0.5">{label}</div>
    </div>
  );
}

function PaginationButton({
  label, disabled, active, onClick,
}: {
  label: string; disabled?: boolean; active?: boolean; onClick: () => void;
}) {
  return (
    <button
      onClick={onClick}
      disabled={disabled}
      className={`px-2 py-1 rounded text-sm ${
        active
          ? 'bg-blue-700 text-white'
          : disabled
          ? 'text-gray-600 cursor-not-allowed'
          : 'bg-gray-700 text-gray-200 hover:bg-gray-600'
      }`}
    >
      {label}
    </button>
  );
}

function paginationRange(current: number, total: number): (number | '…')[] {
  if (total <= 7) return Array.from({ length: total }, (_, i) => i + 1);
  const pages: (number | '…')[] = [1];
  if (current > 3) pages.push('…');
  for (let p = Math.max(2, current - 1); p <= Math.min(total - 1, current + 1); p++) {
    pages.push(p);
  }
  if (current < total - 2) pages.push('…');
  pages.push(total);
  return pages;
}
