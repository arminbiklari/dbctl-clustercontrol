import React, { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { queryAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import { Play, AlertTriangle, Download } from 'lucide-react';

interface QueryExecutorProps {
  cluster: string;
}

function QueryExecutor({ cluster }: QueryExecutorProps) {
  const [query, setQuery] = useState('SELECT 1;');
  const [selectedNode, setSelectedNode] = useState('');
  const [isWhitelistMode, setIsWhitelistMode] = useState(true);
  const [timeout, setTimeout] = useState(30);
  const { user } = useAuthStore();

  // Fetch whitelist queries
  const { data: whitelist = [] } = useQuery({
    queryKey: ['query-whitelist'],
    queryFn: async () => {
      const response = await queryAPI.getWhitelist();
      return response.data || [];
    },
    enabled: isWhitelistMode,
  });

  // Execute query mutation
  const executeQuery = useMutation({
    mutationFn: async () => {
      return await queryAPI.execute(cluster, selectedNode, {
        query,
        timeout,
        is_whitelist: isWhitelistMode,
      });
    },
  });

  const handleExecute = () => {
    if (!selectedNode) {
      alert('Please select a node');
      return;
    }
    executeQuery.mutate();
  };

  const handleDownloadResults = () => {
    if (!executeQuery.data?.data.rows) return;

    const csv = [
      executeQuery.data.data.columns.join(','),
      ...executeQuery.data.data.rows.map((row) =>
        executeQuery.data.data.columns.map((col) => row[col]).join(',')
      ),
    ].join('\n');

    const blob = new Blob([csv], { type: 'text/csv' });
    const url = window.URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `query-results-${new Date().toISOString()}.csv`;
    a.click();
  };

  // Check permissions
  const canExecuteQueries = user?.role === 'dba' || user?.role === 'admin';

  if (!canExecuteQueries) {
    return (
      <div className="bg-db-surface border border-db-danger rounded-lg p-6 text-center">
        <AlertTriangle className="w-12 h-12 text-db-danger mx-auto mb-3" />
        <h3 className="text-lg font-semibold text-db-text mb-2">Access Denied</h3>
        <p className="text-db-muted">
          Only DBA and Admin roles can execute queries. Your role: <strong>{user?.role}</strong>
        </p>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Node Selection */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <label className="block text-db-muted text-xs font-semibold uppercase mb-3">
          Target Node
        </label>
        <input
          type="text"
          placeholder="Enter node hostname..."
          value={selectedNode}
          onChange={(e) => setSelectedNode(e.target.value)}
          className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
        />
      </div>

      {/* Query Mode */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <div className="flex items-center gap-4 mb-4">
          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="radio"
              checked={isWhitelistMode}
              onChange={() => setIsWhitelistMode(true)}
              className="w-4 h-4"
            />
            <span className="text-db-text text-sm">Whitelist Mode (Safe)</span>
          </label>
          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="radio"
              checked={!isWhitelistMode}
              onChange={() => setIsWhitelistMode(false)}
              className="w-4 h-4"
            />
            <span className="text-db-text text-sm">Free Form</span>
          </label>
        </div>

        {isWhitelistMode && whitelist.length > 0 && (
          <div className="mb-4">
            <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
              Predefined Queries
            </label>
            <select
              onChange={(e) => {
                const selected = whitelist.find((q) => q.name === e.target.value);
                if (selected) setQuery(selected.query);
              }}
              className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent"
            >
              <option value="">Select a query...</option>
              {whitelist.map((q) => (
                <option key={q.name} value={q.name}>
                  {q.name} {q.description ? `— ${q.description}` : ''}
                </option>
              ))}
            </select>
          </div>
        )}
      </div>

      {/* Query Editor */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <label className="block text-db-muted text-xs font-semibold uppercase mb-3">Query</label>
        <textarea
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="w-full h-48 px-3 py-2 rounded bg-db-bg border border-db-border text-db-text font-mono text-sm focus:outline-none focus:border-db-accent"
          placeholder="SELECT * FROM ...;"
        />
      </div>

      {/* Execution Controls */}
      <div className="flex items-center gap-4">
        <div>
          <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
            Timeout (seconds)
          </label>
          <input
            type="number"
            value={timeout}
            onChange={(e) => setTimeout(Number(e.target.value))}
            min="1"
            max="300"
            className="w-20 px-3 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent"
          />
        </div>
        <div className="flex-1" />
        <button
          onClick={handleExecute}
          disabled={executeQuery.isPending}
          className="flex items-center gap-2 px-4 py-2 rounded bg-db-accent text-white hover:opacity-90 disabled:opacity-50"
        >
          <Play className="w-4 h-4" />
          {executeQuery.isPending ? 'Executing...' : 'Execute'}
        </button>
      </div>

      {/* Results */}
      {executeQuery.isSuccess && executeQuery.data?.data && (
        <div className="bg-db-surface border border-db-border rounded-lg p-4">
          <div className="flex items-center justify-between mb-4">
            <div>
              <h3 className="text-db-muted text-xs font-semibold uppercase">Results</h3>
              <p className="text-xs text-db-muted mt-1">
                {executeQuery.data.data.rows.length} rows • {executeQuery.data.data.execution_time_ms}ms
              </p>
            </div>
            <button
              onClick={handleDownloadResults}
              className="flex items-center gap-2 px-3 py-2 rounded bg-db-border hover:bg-db-accent hover:bg-opacity-20 text-db-accent text-sm"
            >
              <Download className="w-4 h-4" />
              Download CSV
            </button>
          </div>

          <div className="overflow-x-auto max-h-96 overflow-y-auto">
            <table className="w-full text-xs">
              <thead className="sticky top-0 bg-db-bg">
                <tr className="border-b border-db-border">
                  {executeQuery.data.data.columns.map((col) => (
                    <th key={col} className="text-left py-2 px-3 text-db-muted font-semibold">
                      {col}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {executeQuery.data.data.rows.map((row, idx) => (
                  <tr key={idx} className="border-b border-db-border hover:bg-db-bg">
                    {executeQuery.data.data.columns.map((col) => (
                      <td key={col} className="py-2 px-3 text-db-text font-mono">
                        {String(row[col] ?? '—')}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {executeQuery.isError && (
        <div className="bg-db-danger bg-opacity-20 border border-db-danger rounded-lg p-4 text-db-danger">
          <p className="font-semibold">Query Error</p>
          <p className="text-sm mt-2">{String(executeQuery.error)}</p>
        </div>
      )}
    </div>
  );
}

export default QueryExecutor;
