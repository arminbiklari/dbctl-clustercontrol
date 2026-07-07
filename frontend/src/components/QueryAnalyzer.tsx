import { useCallback, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ResponsiveContainer, LineChart, Line, XAxis, YAxis, Tooltip, CartesianGrid } from 'recharts';
import { queryAnalyticsAPI } from '@/api/endpoints';
import type { QueryAnalyticsItem } from '@/types';
import { DataTable, type ColumnDef } from './ui/DataTable';
import { LoadBar } from './ui/LoadBar';
import { Badge } from './ui/Badge';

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

type GroupBy = 'query' | 'db';
type TimeRange = '1h' | '3h' | '12h' | '24h' | '7d' | '30d';
type SortKey = keyof Pick<
  QueryAnalyticsItem,
  'query_count' | 'query_time_ms' | 'query_time_avg_ms' | 'lock_time_ms' | 'rows_examined' | 'rows_sent' | 'query_time_pct'
>;

const PAGE_SIZE = 25;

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

function rowKey(item: QueryAnalyticsItem, groupBy: GroupBy): string {
  if (groupBy === 'db') return `d:${item.schema_name ?? 'unknown'}`;
  return `q:${item.digest ?? ''}|${item.schema_name ?? ''}`;
}

function rowLabel(item: QueryAnalyticsItem, groupBy: GroupBy): string {
  if (groupBy === 'db') return item.schema_name ?? '(no schema)';
  return item.schema_name ?? '(no schema)';
}

// rowDimKey is the filter value passed to the timeseries endpoint for a row:
// the digest (query) or schema (db). Matches the server's dimension filter columns.
function rowDimKey(item: QueryAnalyticsItem, groupBy: GroupBy): string {
  if (groupBy === 'db') return item.schema_name ?? '(no schema)';
  return item.digest ?? '';
}

// typeBadgeClass colours the statement-type chip.
function typeBadgeClass(t: string): string {
  switch (t) {
    case 'select': return 'bg-sky-900/60 text-sky-300';
    case 'insert': return 'bg-emerald-900/60 text-emerald-300';
    case 'update': return 'bg-amber-900/60 text-amber-300';
    case 'delete': return 'bg-red-900/60 text-red-300';
    case 'replace': return 'bg-violet-900/60 text-violet-300';
    case 'ddl': return 'bg-fuchsia-900/60 text-fuchsia-300';
    default: return 'bg-gray-700 text-gray-300';
  }
}

// QueryTrendChart plots how one digest/schema/user's load changed over the selected
// window — the timeline behind a QAN row, sourced from the timeseries endpoint.
// Left axis = execution count, right axis = average latency.
function QueryTrendChart({ cluster, hostname, dimension, dimKey, timeRange }: {
  cluster: string; hostname: string; dimension: GroupBy; dimKey: string; timeRange: TimeRange;
}) {
  const { data, isLoading, error } = useQuery({
    queryKey: ['qan-timeseries', cluster, hostname, dimension, dimKey, timeRange],
    queryFn: () => queryAnalyticsAPI.timeseries(cluster, hostname, { dimension, key: dimKey, time_range: timeRange }),
    staleTime: 60_000,
  });

  const points = useMemo(
    () => (data?.points ?? []).map(p => ({
      t: new Date(p.bucket).getTime(),
      count: p.query_count,
      avg: p.query_time_avg_ms,
    })),
    [data],
  );

  if (isLoading) return <div className="text-xs text-gray-500">Loading trend…</div>;
  if (error) return <div className="text-xs text-red-400">Failed to load trend</div>;
  if (points.length === 0) return <div className="text-xs text-gray-500">No trend data in this range.</div>;

  const coarse = timeRange === '7d' || timeRange === '24h' || timeRange === '12h';
  const fmtTick = (t: number) => {
    const d = new Date(t);
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    return timeRange === '7d' ? `${d.getMonth() + 1}/${d.getDate()}`
      : coarse ? `${hh}:${mm}` : `${hh}:${mm}`;
  };

  return (
    <div>
      <div className="text-xs text-gray-500 font-medium uppercase tracking-wider mb-1">Load over time</div>
      <ResponsiveContainer width="100%" height={180}>
        <LineChart data={points} margin={{ top: 5, right: 8, left: 0, bottom: 0 }}>
          <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
          <XAxis dataKey="t" tickFormatter={fmtTick} stroke="#6b7280" fontSize={10} minTickGap={32} />
          <YAxis yAxisId="count" stroke="#60a5fa" fontSize={10} width={48} tickFormatter={fmtCount} />
          <YAxis yAxisId="avg" orientation="right" stroke="#fbbf24" fontSize={10} width={52} tickFormatter={fmtMs} />
          <Tooltip
            contentStyle={{ background: '#111827', border: '1px solid #374151', fontSize: 11 }}
            labelFormatter={(t) => new Date(t as number).toLocaleString()}
            formatter={(val: number, name) => name === 'count' ? [fmtCount(val), 'Count'] : [fmtMs(val), 'Avg time']}
          />
          <Line yAxisId="count" type="monotone" dataKey="count" stroke="#60a5fa" dot={false} strokeWidth={1.5} name="count" />
          <Line yAxisId="avg" type="monotone" dataKey="avg" stroke="#fbbf24" dot={false} strokeWidth={1.5} name="avg" />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}


export default function QueryAnalyzer({ cluster, hostname, nodes, onHostnameChange }: QueryAnalyzerProps) {
  const [timeRange, setTimeRange] = useState<TimeRange>('24h');
  const [groupBy, setGroupBy] = useState<GroupBy>('query');
  const [expanded, setExpanded] = useState<string | null>(null);
  const [sortKey, setSortKey] = useState<SortKey | null>(null);
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc');
  const [schemaFilter, setSchemaFilter] = useState('');
  const [minAvgTimeMs, setMinAvgTimeMs] = useState<number | ''>('');
  const [minMaxTimeMs, setMinMaxTimeMs] = useState<number | ''>('');
  const [page, setPage] = useState(0);

  const { data, isLoading, error, dataUpdatedAt } = useQuery({
    queryKey: ['query-analytics', cluster, hostname, timeRange, groupBy],
    queryFn: () => queryAnalyticsAPI.get(cluster, hostname, { time_range: timeRange, group_by: groupBy }),
    staleTime: 60_000,
    refetchInterval: 60_000,
  });

  const items: QueryAnalyticsItem[] = data?.items ?? [];
  const lastUpdated = dataUpdatedAt ? new Date(dataUpdatedAt).toLocaleTimeString() : null;

  const schemas = useMemo(() => {
    const set = new Set<string>();
    items.forEach(i => { if (i.schema_name) set.add(i.schema_name); });
    return [...set].sort((a, b) => a.localeCompare(b));
  }, [items]);

  const handleSort = useCallback((k: string) => {
    const key = k as SortKey;
    if (key === sortKey) {
      // same column: toggle direction (high→low ⇄ low→high)
      setSortDir(d => (d === 'desc' ? 'asc' : 'desc'));
    } else {
      // new column: start high→low
      setSortKey(key);
      setSortDir('desc');
    }
  }, [sortKey]);

  const sorted = useMemo(() => {
    if (!sortKey) return items;
    return [...items].sort((a, b) => {
      const av = (a[sortKey] as number) ?? 0;
      const bv = (b[sortKey] as number) ?? 0;
      return sortDir === 'desc' ? bv - av : av - bv;
    });
  }, [items, sortKey, sortDir]);

  const filtered = useMemo(() => {
    let r = sorted;
    if (schemaFilter && groupBy === 'query') {
      r = r.filter(i => i.schema_name === schemaFilter);
    }
    if (minAvgTimeMs !== '') {
      r = r.filter(i => (i.query_time_avg_ms ?? 0) >= (minAvgTimeMs as number));
    }
    if (minMaxTimeMs !== '') {
      r = r.filter(i => (i.query_time_max_ms ?? 0) >= (minMaxTimeMs as number));
    }
    return r;
  }, [sorted, schemaFilter, minAvgTimeMs, minMaxTimeMs, groupBy]);

  // Per-statement-type breakdown over the current (filtered) query rows — the
  // "60 select / 30 insert / 10 update" view for the selected schema.
  const typeBreakdown = useMemo(() => {
    if (groupBy !== 'query') return [];
    const m = new Map<string, number>();
    for (const i of filtered) {
      const t = i.stmt_type || 'other';
      m.set(t, (m.get(t) ?? 0) + (i.query_count ?? 0));
    }
    return [...m.entries()].sort((a, b) => b[1] - a[1]);
  }, [filtered, groupBy]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  const paged = filtered.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE);

  const handleRowClick = useCallback((key: string) => {
    setExpanded(prev => prev === key ? null : key);
  }, []);

  const isQueryMode = groupBy === 'query';

  const qaColumns: ColumnDef<QueryAnalyticsItem>[] = [
    {
      key: '#', label: '#',
      render: (_, idx) => <span className="text-gray-600">{page * PAGE_SIZE + idx + 1}</span>,
    },
    {
      key: 'query',
      label: groupBy === 'query' ? 'Schema / Query' : groupBy === 'db' ? 'Database' : 'User',
      render: (item) => groupBy === 'query' ? (
        <div className="space-y-0.5">
          <div className="text-gray-400 text-xs">{rowLabel(item, groupBy)}</div>
          <div className="text-gray-200 truncate font-mono text-xs max-w-[36rem]" title={item.query_sample}>
            {item.query_sample ?? item.digest ?? '—'}
          </div>
          {(item.no_index_used ?? 0) > 0 && <Badge variant="warning">No Index</Badge>}
        </div>
      ) : (
        <span className="font-mono">{rowLabel(item, groupBy)}</span>
      ),
    },
    ...(isQueryMode ? [{
      key: 'stmt_type', label: 'Type',
      render: (item: QueryAnalyticsItem) => (
        <span className={`px-1.5 py-0.5 rounded text-[10px] font-medium uppercase ${typeBadgeClass(item.stmt_type || 'other')}`}>
          {item.stmt_type || 'other'}
        </span>
      ),
    } as ColumnDef<QueryAnalyticsItem>] : []),
    { key: 'query_count',       label: 'Count',      align: 'right', sortable: true, render: (item) => <span className="tabular-nums">{fmtCount(item.query_count)}</span> },
    { key: 'query_time_ms',     label: 'Total Time', align: 'right', sortable: true, render: (item) => <span className="tabular-nums text-amber-300">{fmtMs(item.query_time_ms)}</span> },
    { key: 'query_time_avg_ms', label: 'Avg Time',   align: 'right', sortable: true, render: (item) => item.query_time_avg_ms != null ? <span className="tabular-nums">{fmtMs(item.query_time_avg_ms)}</span> : <span className="text-gray-600">—</span> },
    { key: 'query_time_max_ms', label: 'Max Time',   align: 'right', sortable: true, render: (item) => item.query_time_max_ms != null ? <span className="tabular-nums">{fmtMs(item.query_time_max_ms)}</span> : <span className="text-gray-600">—</span> },
    { key: 'lock_time_ms',      label: 'Lock Time',  align: 'right', sortable: true, render: (item) => item.lock_time_ms > 0 ? <span className="tabular-nums">{fmtMs(item.lock_time_ms)}</span> : <span className="text-gray-600">—</span> },
    { key: 'rows_examined',     label: 'Rows Exam',  align: 'right', sortable: true, render: (item) => <span className="tabular-nums">{fmtCount(item.rows_examined)}</span> },
    { key: 'rows_sent',         label: 'Rows Sent',  align: 'right', sortable: true, render: (item) => <span className="tabular-nums">{fmtCount(item.rows_sent)}</span> },
    { key: 'query_time_pct',    label: 'Load',       sortable: true, render: (item) => <LoadBar pct={item.query_time_pct} /> },
  ];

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

        {/* schema filter — only relevant in query mode */}
        {groupBy === 'query' && schemas.length > 0 && (
          <select
            value={schemaFilter}
            onChange={e => { setSchemaFilter(e.target.value); setPage(0); }}
            className="px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7"
          >
            <option value="">All databases</option>
            {schemas.map(s => <option key={s} value={s}>{s}</option>)}
          </select>
        )}

        {/* min avg time filter */}
        <input
          type="number"
          min={0}
          placeholder="Min avg ms"
          value={minAvgTimeMs}
          onChange={e => { setMinAvgTimeMs(e.target.value === '' ? '' : Number(e.target.value)); setPage(0); }}
          className="w-28 px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7 placeholder-gray-500"
        />
        <input
          type="number"
          min={0}
          placeholder="Min max ms"
          value={minMaxTimeMs}
          onChange={e => { setMinMaxTimeMs(e.target.value === '' ? '' : Number(e.target.value)); setPage(0); }}
          className="w-28 px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7 placeholder-gray-500"
        />

        {/* time range */}
        <div className="flex items-center gap-0 bg-gray-800 rounded p-0.5 h-7">
          {(['1h', '3h', '12h', '24h', '7d', '30d'] as TimeRange[]).map(t => (
            <button
              key={t}
              onClick={() => { setTimeRange(t); setPage(0); }}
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
          {(['query', 'db'] as GroupBy[]).map(g => (
            <button
              key={g}
              onClick={() => { setGroupBy(g); setExpanded(null); setSortKey(null); setSchemaFilter(''); setMinAvgTimeMs(''); setMinMaxTimeMs(''); setPage(0); }}
              className={`px-2.5 text-xs rounded min-w-[64px] text-center h-full transition-colors ${
                groupBy === g ? 'bg-blue-600 text-white' : 'text-gray-400 hover:text-gray-200'
              }`}
            >
              {g === 'db' ? 'Database' : 'Query'}
            </button>
          ))}
        </div>

        {lastUpdated && (
          <span className="text-xs text-gray-500 ml-auto">Updated {lastUpdated}</span>
        )}
      </div>

      {/* per-statement-type breakdown (query mode) */}
      {typeBreakdown.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 flex-shrink-0 text-xs">
          <span className="text-gray-500 uppercase tracking-wider">Mix:</span>
          {typeBreakdown.map(([t, n]) => (
            <span key={t} className={`px-1.5 py-0.5 rounded font-medium ${typeBadgeClass(t)}`}>
              {fmtCount(n)} {t}
            </span>
          ))}
        </div>
      )}

      <div className="flex-1 overflow-auto">
        <DataTable
          columns={qaColumns}
          data={paged}
          rowKey={(item) => rowKey(item, groupBy)}
          isLoading={isLoading}
          error={error ? 'Failed to load query analytics' : null}
          emptyMessage="No data collected yet — the query_analytics probe runs every 5 minutes."
          sortKey={sortKey}
          sortDir={sortDir}
          onSort={handleSort}
          onRowClick={(item) => handleRowClick(rowKey(item, groupBy))}
          expandedRowKey={expanded}
          renderExpanded={(item) => (
            <div className="space-y-3">
              <QueryTrendChart
                cluster={cluster}
                hostname={hostname}
                dimension={groupBy}
                dimKey={rowDimKey(item, groupBy)}
                timeRange={timeRange}
              />
              {isQueryMode && item.query_sample && (
                <div className="space-y-2">
                  <div className="text-xs text-gray-500 font-medium uppercase tracking-wider">Query Sample</div>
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
              )}
            </div>
          )}
          containerClassName="text-xs text-gray-300"
          footer={
            <span>
              {filtered.length !== items.length
                ? `${filtered.length} of ${items.length}`
                : filtered.length}{' '}
              {groupBy === 'query' ? 'patterns' : 'databases'} •{' '}
              Total query time: {fmtMs(data?.total_query_time_ms ?? 0)}
            </span>
          }
        />
      </div>

      {totalPages > 1 && (
        <div className="flex items-center gap-2 justify-end flex-shrink-0 text-xs text-gray-400 pb-1">
          <button
            disabled={page === 0}
            onClick={() => setPage(p => p - 1)}
            className="px-2 py-0.5 bg-gray-700 rounded disabled:opacity-40 hover:bg-gray-600 transition-colors"
          >
            ← Prev
          </button>
          <span>Page {page + 1} of {totalPages}</span>
          <button
            disabled={page >= totalPages - 1}
            onClick={() => setPage(p => p + 1)}
            className="px-2 py-0.5 bg-gray-700 rounded disabled:opacity-40 hover:bg-gray-600 transition-colors"
          >
            Next →
          </button>
        </div>
      )}
    </div>
  );
}
