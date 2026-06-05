import React, { useCallback, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { queryAnalyticsAPI } from '@/api/endpoints';
import type { QueryAnalyticsItem } from '@/types';

interface NodeRef {
  hostname: string;
  is_master: boolean;
}

interface QueryAnalyzerProps {
  cluster: string;
  hostname: string;
  nodes: NodeRef[];
  onHostnameChange: (h: string) => void;
}

type GroupBy = 'query' | 'db' | 'user';
type TimeRange = '1h' | '3h' | '12h' | '24h' | '7d';
type SortKey = keyof Pick<
  QueryAnalyticsItem,
  'query_count' | 'query_time_ms' | 'query_time_avg_ms' | 'lock_time_ms' | 'rows_examined' | 'rows_sent' | 'query_time_pct'
>;

function fmtMs(ms: number): string {
  if (ms >= 60000) return `${(ms / 60000).toFixed(1)}min`;
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`;
  return `${ms.toFixed(1)}ms`;
}

function fmtCount(n: number): string {
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(1)}B`;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

function LoadBar({ pct }: { pct: number }) {
  return (
    <div className="flex items-center gap-1.5 w-28">
      <div className="flex-1 h-1.5 bg-gray-700 rounded-full overflow-hidden">
        <div
          className="h-full bg-amber-500 rounded-full"
          style={{ width: `${Math.min(pct, 100)}%` }}
        />
      </div>
      <span className="text-xs text-gray-400 w-9 text-right">{pct.toFixed(1)}%</span>
    </div>
  );
}

function rowKey(item: QueryAnalyticsItem, groupBy: GroupBy): string {
  if (groupBy === 'user') return `u:${item.user_name ?? ''}`;
  if (groupBy === 'db') return `d:${item.schema_name ?? 'unknown'}`;
  return `q:${item.digest ?? ''}|${item.schema_name ?? ''}`;
}

function rowLabel(item: QueryAnalyticsItem, groupBy: GroupBy): string {
  if (groupBy === 'user') return item.user_name ?? '(unknown)';
  if (groupBy === 'db') return item.schema_name ?? '(no schema)';
  return item.schema_name ?? '(no schema)';
}

interface SortableThProps {
  label: string;
  sortK: SortKey;
  current: SortKey | null;
  dir: 'asc' | 'desc';
  onSort: (k: SortKey) => void;
  className?: string;
}

function SortableTh({ label, sortK, current, dir, onSort, className }: SortableThProps) {
  const active = current === sortK;
  return (
    <th
      className={`py-2 pr-3 font-medium select-none whitespace-nowrap align-middle ${className ?? ''}`}
      onClick={() => onSort(sortK)}
    >
      <span className="cursor-pointer hover:text-gray-300 flex items-center justify-end gap-1">
        {label}
        <span className="w-2.5 inline-block text-center">
          {active ? (dir === 'desc' ? '▼' : '▲') : ''}
        </span>
      </span>
    </th>
  );
}

export default function QueryAnalyzer({ cluster, hostname, nodes, onHostnameChange }: QueryAnalyzerProps) {
  const [timeRange, setTimeRange] = useState<TimeRange>('24h');
  const [groupBy, setGroupBy] = useState<GroupBy>('query');
  const [expanded, setExpanded] = useState<string | null>(null);
  const [sortKey, setSortKey] = useState<SortKey | null>(null);
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc');

  const { data, isLoading, error, dataUpdatedAt } = useQuery({
    queryKey: ['query-analytics', cluster, hostname, timeRange, groupBy],
    queryFn: () => queryAnalyticsAPI.get(cluster, hostname, { time_range: timeRange, group_by: groupBy }),
    staleTime: 60_000,
    refetchInterval: 60_000,
  });

  const items: QueryAnalyticsItem[] = data?.items ?? [];
  const lastUpdated = dataUpdatedAt ? new Date(dataUpdatedAt).toLocaleTimeString() : null;

  const handleSort = useCallback((k: SortKey) => {
    setSortKey(prev => {
      if (prev === k) {
        setSortDir(d => d === 'desc' ? 'asc' : 'desc');
        return k;
      }
      setSortDir('desc');
      return k;
    });
  }, []);

  const sorted = useMemo(() => {
    if (!sortKey) return items;
    return [...items].sort((a, b) => {
      const av = (a[sortKey] as number) ?? 0;
      const bv = (b[sortKey] as number) ?? 0;
      return sortDir === 'desc' ? bv - av : av - bv;
    });
  }, [items, sortKey, sortDir]);

  const handleRowClick = useCallback((key: string) => {
    setExpanded(prev => prev === key ? null : key);
  }, []);

  const isQueryMode = groupBy === 'query';

  return (
    <div className="flex flex-col h-full gap-2">
      {/* toolbar */}
      <div className="flex flex-wrap items-center gap-2 flex-shrink-0">
        {/* node selector */}
        {nodes.length > 0 && (
          <select
            value={hostname}
            onChange={e => onHostnameChange(e.target.value)}
            className="px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7"
          >
            {nodes.map(n => (
              <option key={n.hostname} value={n.hostname}>
                {n.hostname}{n.is_master ? ' (master)' : ''}
              </option>
            ))}
          </select>
        )}

        {/* time range */}
        <div className="flex items-center gap-0 bg-gray-800 rounded p-0.5 h-7">
          {(['1h', '3h', '12h', '24h', '7d'] as TimeRange[]).map(t => (
            <button
              key={t}
              onClick={() => setTimeRange(t)}
              className={`px-2.5 text-xs rounded h-full transition-colors ${
                timeRange === t ? 'bg-blue-600 text-white' : 'text-gray-400 hover:text-gray-200'
              }`}
            >
              {t}
            </button>
          ))}
        </div>

        {/* group by */}
        <div className="flex items-center gap-0 bg-gray-800 rounded p-0.5 h-7">
          {(['query', 'db', 'user'] as GroupBy[]).map(g => (
            <button
              key={g}
              onClick={() => { setGroupBy(g); setExpanded(null); setSortKey(null); }}
              className={`px-2.5 text-xs rounded min-w-[64px] text-center h-full transition-colors ${
                groupBy === g ? 'bg-blue-600 text-white' : 'text-gray-400 hover:text-gray-200'
              }`}
            >
              {g === 'db' ? 'Database' : g === 'user' ? 'User' : 'Query'}
            </button>
          ))}
        </div>

        {lastUpdated && (
          <span className="text-xs text-gray-500 ml-auto">Updated {lastUpdated}</span>
        )}
      </div>

      {/* states */}
      {isLoading && <div className="text-sm text-gray-400 py-8 text-center">Loading…</div>}
      {error && <div className="text-sm text-red-400 py-4 text-center">Failed to load query analytics</div>}
      {!isLoading && !error && items.length === 0 && (
        <div className="text-sm text-gray-400 py-8 text-center">
          No data collected yet — the query_analytics probe runs every 5 minutes.
        </div>
      )}

      {/* table */}
      {!isLoading && !error && sorted.length > 0 && (
        <div className="flex-1 overflow-auto">
          <table className="w-full text-xs text-gray-300">
            <thead className="sticky top-0 z-10 bg-gray-900">
              <tr className="border-b border-gray-700 text-gray-500 text-left">
                <th className="py-2 pr-3 font-medium w-6 align-middle">#</th>
                <th className="py-2 pr-3 font-medium align-middle">
                  {groupBy === 'query' ? 'Schema / Query' : groupBy === 'db' ? 'Database' : 'User'}
                </th>
                <SortableTh label="Count"      sortK="query_count"     current={sortKey} dir={sortDir} onSort={handleSort} className="text-right" />
                <SortableTh label="Total Time" sortK="query_time_ms"   current={sortKey} dir={sortDir} onSort={handleSort} className="text-right" />
                <SortableTh label="Avg Time"   sortK="query_time_avg_ms" current={sortKey} dir={sortDir} onSort={handleSort} className="text-right" />
                <SortableTh label="Lock Time"  sortK="lock_time_ms"    current={sortKey} dir={sortDir} onSort={handleSort} className="text-right" />
                <SortableTh label="Rows Exam"  sortK="rows_examined"   current={sortKey} dir={sortDir} onSort={handleSort} className="text-right" />
                <SortableTh label="Rows Sent"  sortK="rows_sent"       current={sortKey} dir={sortDir} onSort={handleSort} className="text-right" />
                <SortableTh label="Load"       sortK="query_time_pct"  current={sortKey} dir={sortDir} onSort={handleSort} className="" />
              </tr>
            </thead>
            <tbody>
              {sorted.map((item, idx) => {
                const key = rowKey(item, groupBy);
                const isExpanded = expanded === key;
                return (
                  <React.Fragment key={key}>
                    <tr
                      className={`border-b border-gray-800 ${isQueryMode ? 'cursor-pointer hover:bg-gray-800/50' : ''} ${isExpanded ? 'bg-gray-800/50' : ''}`}
                      onClick={isQueryMode ? () => handleRowClick(key) : undefined}
                    >
                      <td className="py-2 pr-3 text-gray-600 align-middle">{idx + 1}</td>
                      <td className="py-2 pr-3 max-w-xs align-middle">
                        {groupBy === 'query' ? (
                          <div className="space-y-0.5">
                            <div className="text-gray-400 text-xs">{rowLabel(item, groupBy)}</div>
                            <div
                              className="text-gray-200 truncate font-mono text-xs max-w-[36rem]"
                              title={item.query_sample}
                            >
                              {item.query_sample ?? item.digest ?? '—'}
                            </div>
                            {(item.no_index_used ?? 0) > 0 && (
                              <span className="inline-block text-xs bg-orange-900/40 text-orange-300 px-1.5 py-0.5 rounded">
                                No Index
                              </span>
                            )}
                          </div>
                        ) : (
                          <span className="font-mono">{rowLabel(item, groupBy)}</span>
                        )}
                      </td>
                      <td className="py-2 pr-3 text-right tabular-nums align-middle">{fmtCount(item.query_count)}</td>
                      <td className="py-2 pr-3 text-right tabular-nums text-amber-300 align-middle">{fmtMs(item.query_time_ms)}</td>
                      <td className="py-2 pr-3 text-right tabular-nums align-middle">
                        {item.query_time_avg_ms != null ? fmtMs(item.query_time_avg_ms) : <span className="text-gray-600">—</span>}
                      </td>
                      <td className="py-2 pr-3 text-right tabular-nums align-middle">
                        {item.lock_time_ms > 0 ? fmtMs(item.lock_time_ms) : <span className="text-gray-600">—</span>}
                      </td>
                      <td className="py-2 pr-3 text-right tabular-nums align-middle">{fmtCount(item.rows_examined)}</td>
                      <td className="py-2 pr-3 text-right tabular-nums align-middle">{fmtCount(item.rows_sent)}</td>
                      <td className="py-2 pr-3 align-middle">
                        <LoadBar pct={item.query_time_pct} />
                      </td>
                    </tr>
                    {isExpanded && isQueryMode && item.query_sample && (
                      <tr className="bg-gray-900/60">
                        <td colSpan={9} className="px-4 py-3">
                          <div className="space-y-2">
                            <div className="text-xs text-gray-500 font-medium uppercase tracking-wider">
                              Query Sample
                            </div>
                            <pre className="text-xs font-mono text-gray-300 bg-gray-950 rounded p-3 overflow-x-auto whitespace-pre-wrap break-all">
                              {item.query_sample}
                            </pre>
                            <div className="flex flex-wrap gap-4 text-xs text-gray-400 pt-1">
                              {item.query_time_max_ms != null && (
                                <span>Max: <span className="text-amber-300">{fmtMs(item.query_time_max_ms)}</span></span>
                              )}
                              <span>Rows Examined: <span className="text-gray-200">{fmtCount(item.rows_examined)}</span></span>
                              <span>Rows Sent: <span className="text-gray-200">{fmtCount(item.rows_sent)}</span></span>
                              {item.rows_affected > 0 && (
                                <span>Rows Affected: <span className="text-gray-200">{fmtCount(item.rows_affected)}</span></span>
                              )}
                              {(item.no_index_used ?? 0) > 0 && (
                                <span className="text-orange-300">No-index runs: {fmtCount(item.no_index_used!)}</span>
                              )}
                            </div>
                          </div>
                        </td>
                      </tr>
                    )}
                  </React.Fragment>
                );
              })}
            </tbody>
          </table>
          <div className="pt-2 text-xs text-gray-600 text-right">
            {sorted.length} {groupBy === 'query' ? 'patterns' : groupBy === 'db' ? 'databases' : 'users'} •{' '}
            Total query time: {fmtMs(data?.total_query_time_ms ?? 0)}
          </div>
        </div>
      )}
    </div>
  );
}
