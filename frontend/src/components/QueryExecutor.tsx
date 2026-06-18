import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { queryAPI, nodesAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import { useSuperuserPrompt, ensureSuperuser } from './ui/SuperuserModal';
import PlayArrow from '@mui/icons-material/PlayArrow';
import Warning from '@mui/icons-material/Warning';
import Download from '@mui/icons-material/Download';
import RefreshButton from './RefreshButton';

interface Props { cluster: string; initialHostname?: string; }

export default function QueryExecutor({ cluster, initialHostname }: Props) {
  const [query, setQuery] = useState('SHOW PROCESSLIST;');
  const [selectedNode, setSelectedNode] = useState(initialHostname ?? '');
  const [isWhitelistMode, setIsWhitelistMode] = useState(false);
  const [timeoutSec, setTimeoutSec] = useState(30);
  const { user } = useAuthStore();
  const prompt = useSuperuserPrompt();

  // Load nodes for the current cluster → dropdown
  const { data: nodes = [], isError: nodesError, error: nodesErrorObj } = useQuery({
    queryKey: ['cluster-nodes', cluster],
    queryFn: () => nodesAPI.list(cluster) as Promise<any[]>,
    retry: false,
  });

  // Whitelist queries
  const { data: whitelist = [] } = useQuery({
    queryKey: ['query-whitelist'],
    queryFn: () => queryAPI.getWhitelist(),
    enabled: isWhitelistMode,
  });

  const executeQuery = useMutation({
    mutationFn: () =>
      queryAPI.execute(cluster, selectedNode, {
        query,
        timeout: timeoutSec,
        is_whitelist: isWhitelistMode,
      }),
  });

  const handleExecute = async () => {
    if (!selectedNode) {
      alert('Please select a target node from the dropdown.');
      return;
    }
    if (!isWhitelistMode) {
      try {
        await ensureSuperuser(prompt);
      } catch {
        return;
      }
    }
    executeQuery.mutate();
  };

  const handleDownloadCSV = () => {
    if (!executeQuery.data?.rows?.length) return;
    const cols = executeQuery.data.columns;
    const csv = [
      cols.join(','),
      ...executeQuery.data.rows.map(row => cols.map(c => JSON.stringify(row[c] ?? '')).join(',')),
    ].join('\n');
    const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = `query-${cluster}-${Date.now()}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const canExecute = user?.role === 'dba' || user?.role === 'admin';

  if (!canExecute) {
    return (
      <div className="bg-db-surface border border-db-danger rounded-lg p-6 text-center">
        <Warning className="w-12 h-12 text-db-danger mx-auto mb-3" />
        <h3 className="text-lg font-semibold text-db-text mb-2">Access Denied</h3>
        <p className="text-db-muted">Only DBA and Admin roles can execute queries.</p>
      </div>
    );
  }

  return (
    <div className="space-y-4">

      {/* Cluster/node load error */}
      {nodesError && (
        <div className="p-4 rounded-lg bg-db-surface border border-db-danger text-sm">
          <strong className="text-db-danger">
            {(nodesErrorObj as any)?.response?.status === 503 ? 'Connection Error' : 'Error'}
          </strong>
          <p className="mt-1 text-db-muted font-mono text-xs break-all">
            {(nodesErrorObj as any)?.response?.data?.error ?? String(nodesErrorObj)}
          </p>
        </div>
      )}

      {/* Node selector */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <label className="block text-xs font-semibold uppercase text-db-muted mb-2">
          Target Node
        </label>
        {nodes.length > 0 ? (
          <select
            value={selectedNode}
            onChange={e => setSelectedNode(e.target.value)}
            className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent"
          >
            <option value="">— select a node —</option>
            {nodes.map((n: any) => (
              <option key={n.hostname ?? n.Hostname} value={n.hostname ?? n.Hostname}>
                {n.hostname ?? n.Hostname}  ({n.host ?? n.Host}:{n.port ?? n.Port})
              </option>
            ))}
          </select>
        ) : (
          <input
            type="text"
            placeholder="Enter node hostname (no nodes loaded)"
            value={selectedNode}
            onChange={e => setSelectedNode(e.target.value)}
            className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
          />
        )}
      </div>

      {/* Mode selector */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <div className="flex items-center gap-6 mb-3">
          <label className="flex items-center gap-2 cursor-pointer">
            <input type="radio" checked={!isWhitelistMode} onChange={() => setIsWhitelistMode(false)} className="accent-db-accent" />
            <span className="text-sm text-db-text">Free Form</span>
            <span className="text-xs text-db-muted">(SELECT / SHOW / EXPLAIN allowed)</span>
          </label>
          <label className="flex items-center gap-2 cursor-pointer">
            <input type="radio" checked={isWhitelistMode} onChange={() => setIsWhitelistMode(true)} className="accent-db-accent" />
            <span className="text-sm text-db-text">Whitelist Mode</span>
            <span className="text-xs text-db-muted">(predefined safe queries)</span>
          </label>
        </div>

        {isWhitelistMode && whitelist.length > 0 && (
          <select
            onChange={e => {
              const q = whitelist.find(w => w.name === e.target.value);
              if (q) setQuery(q.query);
            }}
            className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent"
          >
            <option value="">— select a predefined query —</option>
            {whitelist.map(q => (
              <option key={q.name} value={q.name}>
                {q.name}{q.description ? ` — ${q.description}` : ''}
              </option>
            ))}
          </select>
        )}
      </div>

      {/* Query editor */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <label className="block text-xs font-semibold uppercase text-db-muted mb-2">Query</label>
        <textarea
          value={query}
          onChange={e => setQuery(e.target.value)}
          rows={8}
          className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text font-mono text-sm focus:outline-none focus:border-db-accent resize-y"
          placeholder="SELECT * FROM information_schema.TABLES LIMIT 20;"
          spellCheck={false}
        />
      </div>

      {/* Controls */}
      <div className="flex items-end gap-4">
        <div>
          <label className="block text-xs font-semibold uppercase text-db-muted mb-1">Timeout (s)</label>
          <input
            type="number" min={1} max={300} value={timeoutSec}
            onChange={e => setTimeoutSec(Number(e.target.value))}
            className="w-20 px-3 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent"
          />
        </div>
        <div className="flex-1" />
        <button
          onClick={handleExecute}
          disabled={executeQuery.isPending || !selectedNode}
          className="flex items-center gap-2 px-5 py-2 rounded bg-db-accent text-white hover:opacity-90 disabled:opacity-50 font-medium"
        >
          <PlayArrow className="w-4 h-4" />
          {executeQuery.isPending ? 'Executing…' : 'Execute'}
        </button>
      </div>

      {/* Error */}
      {executeQuery.isError && (
        <div className="bg-red-950 border border-red-700 rounded-lg p-4 text-red-300">
          <p className="font-semibold text-sm">Query Error</p>
          <p className="text-sm mt-1 font-mono break-all">{String(executeQuery.error)}</p>
        </div>
      )}

      {/* Results */}
      {executeQuery.isSuccess && executeQuery.data && (
        <div className="bg-db-surface border border-db-border rounded-lg overflow-hidden">
          <div className="flex items-center justify-between px-4 py-3 border-b border-db-border">
            <div>
              <span className="text-xs font-semibold uppercase text-db-muted">Results</span>
              <span className="ml-3 text-xs text-db-muted">
                {executeQuery.data.rows.length} rows · {executeQuery.data.execution_time_ms}ms
              </span>
            </div>
            <div className="flex items-center gap-2">
              <RefreshButton
                onRefresh={() => executeQuery.mutate()}
                busy={executeQuery.isPending}
                title="Re-run query"
              />
              {executeQuery.data.rows.length > 0 && (
                <button
                  onClick={handleDownloadCSV}
                  className="flex items-center gap-1.5 px-3 py-1.5 rounded bg-db-border text-db-accent text-xs hover:opacity-80"
                >
                  <Download className="w-3.5 h-3.5" />
                  CSV
                </button>
              )}
            </div>
          </div>
          {executeQuery.data.rows.length === 0 ? (
            <p className="px-4 py-6 text-center text-sm text-db-muted">Query returned 0 rows.</p>
          ) : (
            <div className="overflow-x-auto max-h-96 overflow-y-auto">
              <table className="w-full text-xs">
                <thead className="sticky top-0 bg-db-bg">
                  <tr className="border-b border-db-border">
                    {executeQuery.data.columns.map(col => (
                      <th key={col} className="text-left py-2 px-3 text-db-muted font-semibold whitespace-nowrap">{col}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {executeQuery.data.rows.map((row, i) => (
                    <tr key={i} className="border-b border-db-border hover:bg-db-bg">
                      {executeQuery.data!.columns.map(col => (
                        <td key={col} className="py-2 px-3 font-mono text-db-text whitespace-nowrap max-w-xs truncate" title={String(row[col] ?? '')}>
                          {row[col] == null ? <span className="text-db-muted italic">NULL</span> : String(row[col])}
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
  );
}
