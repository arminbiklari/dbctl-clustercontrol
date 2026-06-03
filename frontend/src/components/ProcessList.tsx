import React, { useState, useMemo } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import RefreshButton from './RefreshButton';
import { processlistAPI, clustersAPI } from '@/api/endpoints';

interface ProcessListProps {
  cluster: string;
  initialHostname?: string;
}

export const ProcessList: React.FC<ProcessListProps> = ({ cluster, initialHostname }) => {
  const [hostname, setHostname] = useState<string>(initialHostname ?? '');
  const [autoRefresh, setAutoRefresh] = useState(false);
  const [userFilter, setUserFilter] = useState('');
  const [dbFilter, setDbFilter] = useState('');
  const [expandedId, setExpandedId] = useState<number | null>(null);

  const { data: clusterStatus } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: () => clustersAPI.status(cluster),
    enabled: !!cluster,
  });

  const nodes = clusterStatus?.nodes || [];
  const selectedHostname = hostname || nodes[0]?.hostname || '';

  const { data: processData, refetch, isLoading } = useQuery({
    queryKey: ['processlist', cluster, selectedHostname],
    queryFn: () => processlistAPI.list(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
    refetchInterval: autoRefresh ? 2000 : false,
  });

  const killMutation = useMutation({
    mutationFn: (data: { id: number; killType: 'connection' | 'query' }) =>
      processlistAPI.kill(cluster, selectedHostname, data.id, data.killType),
    onSuccess: () => {
      refetch();
    },
  });

  const processes = useMemo(() => {
    if (!processData?.processes) return [];
    let filtered = [...processData.processes];

    if (userFilter) {
      filtered = filtered.filter(p => p.user.includes(userFilter));
    }
    if (dbFilter) {
      filtered = filtered.filter(p => p.db.includes(dbFilter));
    }

    return filtered;
  }, [processData, userFilter, dbFilter]);

  const stats = useMemo(() => {
    if (!processes) return { active: 0, sleeping: 0, total: 0 };
    return {
      total: processes.length,
      active: processes.filter(p => p.state !== 'Sleep').length,
      sleeping: processes.filter(p => p.state === 'Sleep').length,
    };
  }, [processes]);

  if (!selectedHostname) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="space-y-4 p-4">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-100">Process List</h2>
        <div className="flex gap-2">
          <select
            value={hostname}
            onChange={(e) => setHostname(e.target.value)}
            className="px-3 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
          >
            {nodes.map((n) => (
              <option key={n.hostname} value={n.hostname}>
                {n.hostname}
              </option>
            ))}
          </select>
          <button
            onClick={() => setAutoRefresh(!autoRefresh)}
            className={`px-3 py-1 rounded text-sm ${
              autoRefresh
                ? 'bg-green-600 hover:bg-green-700 text-white'
                : 'bg-gray-600 hover:bg-gray-700 text-gray-200'
            }`}
          >
            {autoRefresh ? '⏸ Auto-refresh' : '▶ Auto-refresh'}
          </button>
          <RefreshButton onRefresh={refetch} busy={isLoading} />
        </div>
      </div>

      {/* Filters */}
      <div className="flex gap-4">
        <input
          type="text"
          placeholder="Filter by user..."
          value={userFilter}
          onChange={(e) => setUserFilter(e.target.value)}
          className="flex-1 px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
        />
        <input
          type="text"
          placeholder="Filter by database..."
          value={dbFilter}
          onChange={(e) => setDbFilter(e.target.value)}
          className="flex-1 px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
        />
      </div>

      {/* Stats */}
      <div className="grid grid-cols-3 gap-4">
        <div className="bg-gray-800 border border-gray-700 rounded p-3">
          <div className="text-gray-400 text-sm">Total Processes</div>
          <div className="text-2xl font-bold text-gray-100">{stats.total}</div>
        </div>
        <div className="bg-gray-800 border border-gray-700 rounded p-3">
          <div className="text-gray-400 text-sm">Active</div>
          <div className="text-2xl font-bold text-yellow-400">{stats.active}</div>
        </div>
        <div className="bg-gray-800 border border-gray-700 rounded p-3">
          <div className="text-gray-400 text-sm">Sleeping</div>
          <div className="text-2xl font-bold text-gray-300">{stats.sleeping}</div>
        </div>
      </div>

      {/* Process Table */}
      <div className="overflow-x-auto bg-gray-800 rounded border border-gray-700">
        <table className="w-full text-xs">
          <thead className="bg-gray-900 border-b border-gray-700 sticky top-0">
            <tr>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">ID</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">User</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">Host</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">DB</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">Command</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">Time (s)</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">State</th>
              <th className="px-3 py-2 text-left font-semibold text-gray-200">Rows</th>
              <th className="px-3 py-2 text-center font-semibold text-gray-200">Actions</th>
            </tr>
          </thead>
          <tbody>
            {processes.map(p => (
              <React.Fragment key={p.id}>
                <tr className={`border-b border-gray-700 hover:bg-gray-750 ${
                  p.time_sec > 60 ? 'bg-red-900 bg-opacity-20' : ''
                }`}>
                  <td className="px-3 py-1 text-gray-300 font-mono">{p.id}</td>
                  <td className="px-3 py-1 text-gray-300">{p.user}</td>
                  <td className="px-3 py-1 text-gray-400 text-xs">{p.host}</td>
                  <td className="px-3 py-1 text-gray-300">{p.db || '-'}</td>
                  <td className="px-3 py-1 text-gray-300">{p.command}</td>
                  <td className="px-3 py-1 text-gray-300 font-mono">{p.time_sec}</td>
                  <td className="px-3 py-1 text-gray-400 text-xs">{p.state}</td>
                  <td className="px-3 py-1 text-gray-400">
                    S:{p.rows_sent} E:{p.rows_examined}
                  </td>
                  <td className="px-3 py-1 text-center">
                    <button
                      onClick={() => setExpandedId(expandedId === p.id ? null : p.id)}
                      className="text-blue-400 hover:text-blue-300 mr-2"
                    >
                      ⋯
                    </button>
                  </td>
                </tr>
                {expandedId === p.id && (
                  <tr className="bg-gray-700 bg-opacity-50">
                    <td colSpan={9} className="px-3 py-3">
                      <div className="space-y-2">
                        <div className="text-gray-200">
                          <span className="font-semibold">Query:</span>
                          <pre className="bg-gray-900 p-2 rounded mt-1 overflow-auto max-h-40 text-xs">
                            {p.info || 'N/A'}
                          </pre>
                        </div>
                        <div className="flex gap-2">
                          <button
                            onClick={() => killMutation.mutate({ id: p.id, killType: 'connection' })}
                            className="px-3 py-1 bg-red-600 hover:bg-red-700 text-white rounded text-xs"
                          >
                            Kill Connection
                          </button>
                          <button
                            onClick={() => killMutation.mutate({ id: p.id, killType: 'query' })}
                            className="px-3 py-1 bg-orange-600 hover:bg-orange-700 text-white rounded text-xs"
                          >
                            Kill Query
                          </button>
                        </div>
                      </div>
                    </td>
                  </tr>
                )}
              </React.Fragment>
            ))}
          </tbody>
        </table>
      </div>

      {isLoading && <div className="text-gray-400 text-center py-4">Loading...</div>}
      {!isLoading && processes.length === 0 && (
        <div className="text-gray-400 text-center py-4">No processes found</div>
      )}
    </div>
  );
};
