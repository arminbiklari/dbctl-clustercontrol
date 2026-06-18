import { useState, useMemo } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import RefreshButton from './RefreshButton';
import { processlistAPI, clustersAPI } from '@/api/endpoints';
import type { ProcessEntry } from '@/types';
import { DataTable, type ColumnDef } from './ui/DataTable';
import { useConfirm } from './ui/ConfirmProvider';
import { useSuperuserPrompt, ensureSuperuser } from './ui/SuperuserModal';
import { useCapabilitiesStore } from '@/stores/capabilities';

interface ProcessListProps {
  cluster: string;
  initialHostname?: string;
}

export function ProcessList({ cluster, initialHostname }: ProcessListProps) {
  const confirmDialog = useConfirm();
  const promptSuperuser = useSuperuserPrompt();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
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

  const { data: processData, refetch, isLoading, isError, error } = useQuery({
    queryKey: ['processlist', cluster, selectedHostname],
    queryFn: () => processlistAPI.list(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
    refetchInterval: autoRefresh ? 2000 : false,
    retry: false,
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

  const processColumns: ColumnDef<ProcessEntry>[] = [
    { key: 'id', label: 'ID', render: (p) => <span className="font-mono text-gray-300">{p.id}</span> },
    { key: 'user', label: 'User', tdClassName: 'text-gray-300' },
    { key: 'host', label: 'Host', tdClassName: 'text-gray-400 text-xs' },
    { key: 'db', label: 'DB', render: (p) => <span className="text-gray-300">{p.db || '-'}</span> },
    { key: 'command', label: 'Command', tdClassName: 'text-gray-300' },
    { key: 'time_sec', label: 'Time (s)', render: (p) => <span className="font-mono text-gray-300">{p.time_sec}</span> },
    { key: 'state', label: 'State', tdClassName: 'text-gray-400 text-xs' },
    { key: 'rows', label: 'Rows', render: (p) => <span className="text-gray-400">S:{p.rows_sent} E:{p.rows_examined}</span> },
    {
      key: 'expand', label: 'Actions', align: 'center',
      render: (p) => (
        <button
          onClick={(e) => { e.stopPropagation(); setExpandedId(expandedId === p.id ? null : p.id); }}
          className="text-blue-400 hover:text-blue-300"
        >
          ⋯
        </button>
      ),
    },
  ];

  return (
    <div className="space-y-4 p-4">
      {isError && (
        <div className="p-4 rounded-lg bg-db-surface border border-db-danger text-sm">
          <strong className="text-db-danger">
            {(error as any)?.response?.status === 503 ? 'Connection Error' : 'Error'}
          </strong>
          <p className="mt-1 text-db-muted font-mono text-xs break-all">
            {(error as any)?.response?.data?.error ?? String(error)}
          </p>
        </div>
      )}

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

      <DataTable
        columns={processColumns}
        data={processes}
        rowKey={(p) => String(p.id)}
        isLoading={isLoading}
        emptyMessage="No processes found"
        expandedRowKey={expandedId !== null ? String(expandedId) : null}
        renderExpanded={(p) => (
          <div className="space-y-2">
            <div className="text-gray-200">
              <span className="font-semibold">Query:</span>
              <pre className="bg-gray-900 p-2 rounded mt-1 overflow-auto max-h-40 text-xs">{p.info || 'N/A'}</pre>
            </div>
            {writeMode && (
              <div className="flex gap-2">
                <button
                  onClick={async () => {
                    const ok = await confirmDialog({
                      title: `Kill connection ${p.id}`,
                      description: `Kills the connection for ${p.user}@${p.host}. The client will receive an error.`,
                      action: 'Kill Connection',
                      variant: 'standard',
                    });
                    if (!ok) return;
                    if (!await ensureSuperuser(promptSuperuser)) return;
                    killMutation.mutate({ id: p.id, killType: 'connection' });
                  }}
                  className="px-3 py-1 bg-red-600 hover:bg-red-700 text-white rounded text-xs"
                >
                  Kill Connection
                </button>
                <button
                  onClick={async () => {
                    const ok = await confirmDialog({
                      title: `Kill query ${p.id}`,
                      description: `Terminates the running query for ${p.user}@${p.host}. The connection stays open.`,
                      action: 'Kill Query',
                      variant: 'standard',
                    });
                    if (!ok) return;
                    if (!await ensureSuperuser(promptSuperuser)) return;
                    killMutation.mutate({ id: p.id, killType: 'query' });
                  }}
                  className="px-3 py-1 bg-orange-600 hover:bg-orange-700 text-white rounded text-xs"
                >
                  Kill Query
                </button>
              </div>
            )}
          </div>
        )}
        rowClassName={(p) => p.time_sec > 60 ? 'bg-red-900 bg-opacity-20' : ''}
        containerClassName="overflow-x-auto bg-gray-800 rounded border border-gray-700"
      />
    </div>
  );
}
