import React, { useState, useMemo } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import RefreshButton from './RefreshButton';
import { slowQueryAPI, clustersAPI, queryAPI } from '@/api/endpoints';
import ExpandMore from '@mui/icons-material/ExpandMore';
import ExpandLess from '@mui/icons-material/ExpandLess';

interface SlowQueryAnalyzerProps {
  cluster: string;
}

type SortBy = 'total' | 'avg' | 'count' | 'max';

export const SlowQueryAnalyzer: React.FC<SlowQueryAnalyzerProps> = ({ cluster }) => {
  const [hostname, setHostname] = useState<string>('');
  const [sortBy, setSortBy] = useState<SortBy>('total');
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [analyzeKey, setAnalyzeKey] = useState<string | null>(null);
  const [analyzeResults, setAnalyzeResults] = useState<Record<string, any>>({});

  const { data: clusterStatus } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: () => clustersAPI.status(cluster),
    enabled: !!cluster,
  });

  const nodes = clusterStatus?.nodes || [];
  const selectedHostname = hostname || nodes[0]?.hostname || '';

  const { data: digests, refetch: refetchDigests } = useQuery({
    queryKey: ['slowQueries', cluster, selectedHostname],
    queryFn: () => slowQueryAPI.list(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
    refetchInterval: autoRefresh ? 5000 : false,
  });

  const { data: history } = useQuery({
    queryKey: ['slowQueryHistory', cluster],
    queryFn: () => slowQueryAPI.history(cluster, 24),
    enabled: !!cluster,
  });

  const takeSnapshotMutation = useMutation({
    mutationFn: () => slowQueryAPI.takeSnapshot(cluster, selectedHostname),
    onSuccess: () => refetchDigests(),
  });

  const analyzeMutation = useMutation({
    mutationFn: ({ key, querySample }: { key: string; querySample: string }) =>
      queryAPI.execute(cluster, selectedHostname, {
        query: `EXPLAIN ${querySample}`,
        timeout: 30,
        is_whitelist: false,
      }).then(result => ({ key, result })),
    onSuccess: ({ key, result }) => {
      setAnalyzeResults(prev => ({ ...prev, [key]: result }));
      setAnalyzeKey(key);
    },
  });

  const sortedDigests = useMemo(() => {
    if (!digests) return [];
    const arr = [...digests];

    switch (sortBy) {
      case 'total':
        arr.sort((a, b) => b.total_latency_ms - a.total_latency_ms);
        break;
      case 'avg':
        arr.sort((a, b) => b.avg_latency_ms - a.avg_latency_ms);
        break;
      case 'count':
        arr.sort((a, b) => b.exec_count - a.exec_count);
        break;
      case 'max':
        arr.sort((a, b) => b.max_latency_ms - a.max_latency_ms);
        break;
    }

    return arr.slice(0, 50);
  }, [digests, sortBy]);

  // For history trend visualization
  const topDigests = useMemo(() => {
    if (!history) return [];
    const digests = new Map<string, { total: number; count: number }>();
    history.forEach(snap => {
      if (!digests.has(snap.digest)) {
        digests.set(snap.digest, { total: 0, count: 0 });
      }
      const d = digests.get(snap.digest)!;
      d.total += snap.total_latency_ms || 0;
      d.count += 1;
    });
    return Array.from(digests.entries())
      .map(([digest, data]) => ({
        digest,
        avgLatency: data.total / data.count,
      }))
      .sort((a, b) => b.avgLatency - a.avgLatency)
      .slice(0, 10);
  }, [history]);

  if (!selectedHostname) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="space-y-4 p-4">
      {/* Header with controls */}
      <div className="flex items-center justify-between bg-gray-800 rounded border border-gray-700 p-4">
        <div>
          <h2 className="text-lg font-bold text-gray-100">Slow Queries</h2>
          <p className="text-xs text-gray-400 mt-1">Performance Schema analysis - Top {sortedDigests.length} queries</p>
        </div>
        <div className="flex gap-3 items-center">
          <div className="flex items-center gap-2">
            <label className="text-xs text-gray-300">Node:</label>
            <select
              value={hostname}
              onChange={(e) => setHostname(e.target.value)}
              className="px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs"
            >
              <option value="">-- Primary --</option>
              {nodes.map((n) => (
                <option key={n.hostname} value={n.hostname}>
                  {n.hostname}
                </option>
              ))}
            </select>
          </div>
          <button
            onClick={() => setAutoRefresh(!autoRefresh)}
            className={`px-2 py-1 rounded text-xs font-medium transition ${
              autoRefresh
                ? 'bg-green-900/30 text-green-300 border border-green-600'
                : 'bg-gray-700 text-gray-300 border border-gray-600'
            }`}
          >
            {autoRefresh ? '⟳ Auto' : '⏸ Manual'}
          </button>
          <button
            onClick={() => takeSnapshotMutation.mutate()}
            disabled={takeSnapshotMutation.isPending}
            className="px-2 py-1 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white rounded text-xs font-medium"
          >
            {takeSnapshotMutation.isPending ? '…' : '📸 Snapshot'}
          </button>
          <RefreshButton onRefresh={() => refetchDigests()} />
        </div>
      </div>

      {/* Metrics */}
      {sortedDigests.length > 0 && (
        <div className="grid grid-cols-4 gap-3">
          <div className="bg-gray-800 rounded border border-gray-700 p-3">
            <div className="text-xs text-gray-400">Total Queries</div>
            <div className="text-xl font-bold text-gray-100">{sortedDigests.length}</div>
          </div>
          <div className="bg-gray-800 rounded border border-gray-700 p-3">
            <div className="text-xs text-gray-400">Avg Latency</div>
            <div className="text-xl font-bold text-gray-100">
              {(sortedDigests.reduce((a, b) => a + b.avg_latency_ms, 0) / sortedDigests.length).toFixed(1)}ms
            </div>
          </div>
          <div className="bg-gray-800 rounded border border-gray-700 p-3">
            <div className="text-xs text-gray-400">Max Latency</div>
            <div className="text-xl font-bold text-red-400">
              {Math.max(...sortedDigests.map(d => d.max_latency_ms)).toFixed(1)}ms
            </div>
          </div>
          <div className="bg-gray-800 rounded border border-gray-700 p-3">
            <div className="text-xs text-gray-400">Total Executions</div>
            <div className="text-xl font-bold text-gray-100">
              {sortedDigests.reduce((a, b) => a + b.exec_count, 0).toLocaleString()}
            </div>
          </div>
        </div>
      )}

      {/* Sort Controls */}
      <div className="flex gap-2">
        {(['total', 'avg', 'count', 'max'] as SortBy[]).map(sort => (
          <button
            key={sort}
            onClick={() => setSortBy(sort)}
            className={`px-3 py-1.5 rounded text-xs font-medium transition ${
              sortBy === sort
                ? 'bg-blue-600 text-white'
                : 'bg-gray-700 text-gray-300 hover:bg-gray-600'
            }`}
          >
            {sort === 'total' && '↓ Total Time'}
            {sort === 'avg' && '↓ Avg Time'}
            {sort === 'count' && '↓ Exec Count'}
            {sort === 'max' && '↓ Max Time'}
          </button>
        ))}
      </div>

      {/* Queries List - ClusterControl style */}
      <div className="space-y-2">
        {sortedDigests.length === 0 ? (
          <div className="bg-gray-800 rounded border border-gray-700 p-6 text-center text-gray-400">
            No slow queries found
          </div>
        ) : (
          sortedDigests.map((d, idx) => {
            // Use digest+schema+position as key because two entries can share
            // the same digest hash when their normalized SQL is identical but
            // their SCHEMA_NAME differs (e.g. ROLLBACK from two schemas).
            const rowKey = `${d.digest ?? ''}|${d.schema_name ?? ''}|${idx}`;
            return (
            <div key={rowKey} className="bg-gray-800 rounded border border-gray-700 overflow-hidden">
              <button
                onClick={() => setExpandedKey(expandedKey === rowKey ? null : rowKey)}
                className="w-full p-3 hover:bg-gray-750 transition flex items-center justify-between"
              >
                <div className="flex items-center gap-3 flex-1 min-w-0">
                  <div className="text-xs font-bold text-gray-400 min-w-12">#{idx + 1}</div>
                  <div className="flex-1 min-w-0">
                    <div className="text-xs text-gray-300 font-mono truncate">{d.query_sample || 'Query'}</div>
                    <div className="text-xs text-gray-500 mt-1">{d.schema_name || 'unknown'}</div>
                  </div>
                  <div className="flex gap-4 min-w-fit text-right ml-4">
                    <div>
                      <div className="text-xs text-gray-400">Total</div>
                      <div className="text-sm font-bold text-yellow-400">{d.total_latency_ms.toFixed(0)}ms</div>
                    </div>
                    <div>
                      <div className="text-xs text-gray-400">Avg</div>
                      <div className="text-sm font-bold text-gray-200">{d.avg_latency_ms.toFixed(1)}ms</div>
                    </div>
                    <div>
                      <div className="text-xs text-gray-400">Count</div>
                      <div className="text-sm font-bold text-gray-200">{d.exec_count.toLocaleString()}</div>
                    </div>
                  </div>
                </div>
                {expandedKey === rowKey ? (
                  <ExpandLess className="w-4 h-4 text-gray-400 ml-2" />
                ) : (
                  <ExpandMore className="w-4 h-4 text-gray-400 ml-2" />
                )}
              </button>

              {/* Expanded details */}
              {expandedKey === rowKey && (
                <div className="border-t border-gray-700 p-4 space-y-3 bg-gray-750">
                  <div>
                    <div className="text-xs font-semibold text-gray-300 mb-2">Query</div>
                    <pre className="bg-gray-900 p-2 rounded text-xs overflow-auto max-h-40 border border-gray-600 text-gray-300">
                      {d.query_sample || 'N/A'}
                    </pre>
                  </div>
                  <div className="grid grid-cols-3 gap-3 text-xs">
                    <div>
                      <div className="text-gray-400">Max Latency</div>
                      <div className="font-bold text-red-400">{d.max_latency_ms.toFixed(1)}ms</div>
                    </div>
                    <div>
                      <div className="text-gray-400">Avg Rows Examined</div>
                      <div className="font-bold text-gray-300">{d.avg_rows_examined.toFixed(0)}</div>
                    </div>
                    <div>
                      <div className="text-gray-400">Avg Rows Sent</div>
                      <div className="font-bold text-gray-300">{d.avg_rows_sent.toFixed(0)}</div>
                    </div>
                  </div>
                  <div className="flex gap-2">
                    <button
                      onClick={() => {
                        if (d.query_sample) {
                          analyzeMutation.mutate({ key: rowKey, querySample: d.query_sample });
                        }
                      }}
                      disabled={analyzeMutation.isPending && analyzeMutation.variables?.key === rowKey}
                      className="px-2 py-1 text-xs bg-blue-900/30 text-blue-300 border border-blue-600 rounded hover:bg-blue-900/50 disabled:opacity-50"
                    >
                      {analyzeMutation.isPending && analyzeMutation.variables?.key === rowKey ? '...' : '📊 Analyze (EXPLAIN)'}
                    </button>
                    <span
                      title="MySQL profiling is deprecated; use EXPLAIN ANALYZE or performance_schema for profiling"
                      className="px-2 py-1 text-xs bg-gray-900/30 text-gray-500 border border-gray-700 rounded cursor-not-allowed"
                    >
                      ⚡ Profile (unavailable)
                    </span>
                  </div>

                  {/* EXPLAIN results */}
                  {analyzeKey === rowKey && analyzeResults[rowKey] && (
                    <div className="mt-2">
                      <div className="text-xs font-semibold text-gray-300 mb-1">EXPLAIN result</div>
                      {analyzeResults[rowKey].error ? (
                        <div className="text-xs text-red-400 bg-red-900/20 p-2 rounded">{analyzeResults[rowKey].error}</div>
                      ) : (
                        <div className="overflow-x-auto">
                          <table className="w-full text-xs border-collapse">
                            <thead>
                              <tr className="bg-gray-900">
                                {analyzeResults[rowKey].columns?.map((col: string) => (
                                  <th key={col} className="px-2 py-1 text-left text-gray-400 border border-gray-700 whitespace-nowrap">{col}</th>
                                ))}
                              </tr>
                            </thead>
                            <tbody>
                              {analyzeResults[rowKey].rows?.map((row: any[], ri: number) => (
                                <tr key={ri} className="hover:bg-gray-700/30">
                                  {row.map((cell, ci) => (
                                    <td key={ci} className="px-2 py-1 text-gray-300 border border-gray-700 whitespace-nowrap max-w-xs truncate" title={String(cell ?? '')}>
                                      {cell ?? 'NULL'}
                                    </td>
                                  ))}
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>
          );})
        )}
      </div>

      {/* History trend */}
      {topDigests.length > 0 && (
        <div className="bg-gray-800 rounded border border-gray-700 p-4">
          <h3 className="text-sm font-bold text-gray-100 mb-4">Top 10 Queries - 24h Trend</h3>
          <div className="space-y-2">
            {topDigests.map((d, i) => (
              <div key={i} className="flex items-center gap-3">
                <span className="text-xs font-bold text-gray-500 min-w-6">#{i + 1}</span>
                <div className="flex-1">
                  <div className="flex items-end h-6 gap-0.5 bg-gray-900/50 rounded p-1">
                    <div
                      className="bg-gradient-to-t from-blue-600 to-blue-400 rounded-sm"
                      style={{
                        height: `${(d.avgLatency / (topDigests[0]?.avgLatency || 1)) * 100}%`,
                        minWidth: '2px',
                      }}
                    />
                  </div>
                </div>
                <span className="text-xs text-gray-400 min-w-16 text-right">{d.avgLatency.toFixed(1)}ms avg</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
};
