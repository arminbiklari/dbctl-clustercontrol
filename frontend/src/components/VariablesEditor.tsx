import React, { useState, useMemo } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import { nodesAPI, clustersAPI } from '@/api/endpoints';
import RefreshButton from './RefreshButton';
import { useSuperuserPrompt, ensureSuperuser } from '@/components/ui/SuperuserModal';
import { useCapabilitiesStore } from '@/stores/capabilities';

interface VariablesEditorProps {
  cluster: string;
  initialHostname?: string;
}

const variableCategories: Record<string, string[]> = {
  'InnoDB': ['innodb'],
  'Connections': ['max_connections', 'max_allowed_packet', 'thread'],
  'Replication': ['binlog', 'relay', 'gtid', 'slave', 'replica'],
  'Logging': ['slow_query', 'long_query', 'log_'],
  'Security': ['secure_', 'require_', 'ssl_'],
};

const getCategoryForVariable = (varName: string): string => {
  const lower = varName.toLowerCase();
  for (const [cat, patterns] of Object.entries(variableCategories)) {
    if (patterns.some(p => lower.includes(p))) return cat;
  }
  return 'Other';
};

export const VariablesEditor: React.FC<VariablesEditorProps> = ({ cluster, initialHostname }) => {
  const [hostname, setHostname] = useState<string>(initialHostname ?? '');
  const [category, setCategory] = useState<string>('All');
  const [search, setSearch] = useState('');
  const [editingVar, setEditingVar] = useState<string | null>(null);
  const [newValue, setNewValue] = useState('');
  const [showHistory, setShowHistory] = useState(false);

  const { data: clusterStatus } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: () => clustersAPI.status(cluster),
    enabled: !!cluster,
  });

  const nodes = clusterStatus?.nodes || [];
  const selectedHostname = hostname || nodes[0]?.hostname || '';

  const { data: variablesData, refetch: refetchVariables, isFetching: variablesFetching, isError: varsError, error: varsErrorObj } = useQuery({
    queryKey: ['variables', cluster, selectedHostname],
    queryFn: () => nodesAPI.getVariables(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
    retry: false,
  });

  const { data: historyData } = useQuery({
    queryKey: ['variableHistory', cluster, selectedHostname],
    queryFn: () => nodesAPI.getVariableHistory(cluster, selectedHostname, 100),
    enabled: !!cluster && !!selectedHostname && showHistory,
  });

  const promptSuperuser = useSuperuserPrompt();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  const setVariableMutation = useMutation({
    mutationFn: (data: { varName: string; val: string }) =>
      nodesAPI.setVariable(cluster, selectedHostname, data.varName, data.val),
  });

  const variables = useMemo(() => {
    if (!variablesData?.variables) return [];
    const vars = Object.entries(variablesData.variables).map(([name, value]) => ({
      name,
      value,
      category: getCategoryForVariable(name),
    }));

    let filtered = vars;
    if (category !== 'All') {
      filtered = filtered.filter(v => v.category === category);
    }
    if (search) {
      filtered = filtered.filter(v => v.name.toLowerCase().includes(search.toLowerCase()));
    }
    return filtered;
  }, [variablesData, category, search]);

  const handleSaveVariable = async (varName: string) => {
    if (!newValue) return;
    if (!await ensureSuperuser(promptSuperuser)) return;
    await setVariableMutation.mutateAsync({ varName, val: newValue });
    setEditingVar(null);
    setNewValue('');
  };

  const categories = ['All', ...new Set(variables.map(v => v.category))];

  if (!selectedHostname) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="space-y-4 p-4">
      {varsError && (
        <div className="p-4 rounded-lg bg-db-surface border border-db-danger text-sm">
          <strong className="text-db-danger">
            {(varsErrorObj as any)?.response?.status === 503 ? 'Connection Error' : 'Error'}
          </strong>
          <p className="mt-1 text-db-muted font-mono text-xs break-all">
            {(varsErrorObj as any)?.response?.data?.error ?? String(varsErrorObj)}
          </p>
        </div>
      )}

      {/* Header */}
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-100">MySQL Global Variables</h2>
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
            onClick={() => setShowHistory(!showHistory)}
            className="px-3 py-1 bg-blue-600 hover:bg-blue-700 text-white rounded text-sm"
          >
            {showHistory ? 'Hide' : 'Show'} History
          </button>
          <RefreshButton onRefresh={() => refetchVariables()} busy={variablesFetching} />
        </div>
      </div>

      {/* Filters */}
      <div className="flex gap-4">
        <input
          type="text"
          placeholder="Search variables..."
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="flex-1 px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100 placeholder-gray-400"
        />
      </div>

      {/* Category Tabs */}
      <div className="flex gap-2 overflow-x-auto pb-2">
        {categories.map(cat => (
          <button
            key={cat}
            onClick={() => setCategory(cat)}
            className={`px-3 py-1 rounded text-sm whitespace-nowrap ${
              category === cat
                ? 'bg-blue-600 text-white'
                : 'bg-gray-700 text-gray-200 hover:bg-gray-600'
            }`}
          >
            {cat}
          </button>
        ))}
      </div>

      {/* Variables Table */}
      <div className="overflow-x-auto bg-gray-800 rounded border border-gray-700">
        <table className="w-full text-sm">
          <thead className="bg-gray-900 border-b border-gray-700">
            <tr>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Variable</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Current Value</th>
              {writeMode && <th className="px-4 py-2 text-center font-semibold text-gray-200">Action</th>}
            </tr>
          </thead>
          <tbody>
            {variables.map(v => (
              <tr key={v.name} className="border-b border-gray-700 hover:bg-gray-750">
                <td className="px-4 py-2 text-gray-300 font-mono">{v.name}</td>
                <td className="px-4 py-2 text-gray-400">
                  {editingVar === v.name ? (
                    <input
                      type="text"
                      value={newValue}
                      onChange={(e) => setNewValue(e.target.value)}
                      className="px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100"
                      placeholder={v.value}
                    />
                  ) : (
                    v.value
                  )}
                </td>
                {writeMode && (
                  <td className="px-4 py-2 text-center">
                    {editingVar === v.name ? (
                      <div className="flex gap-2 justify-center">
                        <button
                          onClick={() => handleSaveVariable(v.name)}
                          className="px-2 py-1 bg-green-600 hover:bg-green-700 text-white rounded text-xs"
                        >
                          Save
                        </button>
                        <button
                          onClick={() => setEditingVar(null)}
                          className="px-2 py-1 bg-gray-600 hover:bg-gray-700 text-white rounded text-xs"
                        >
                          Cancel
                        </button>
                      </div>
                    ) : (
                      <button
                        onClick={() => {
                          setEditingVar(v.name);
                          setNewValue('');
                        }}
                        className="px-2 py-1 bg-blue-600 hover:bg-blue-700 text-white rounded text-xs"
                      >
                        Edit
                      </button>
                    )}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* History Panel */}
      {showHistory && (
        <div className="bg-gray-800 rounded border border-gray-700 p-4">
          <h3 className="text-lg font-bold text-gray-100 mb-4">Recent Changes</h3>
          <div className="space-y-2 max-h-64 overflow-y-auto">
            {historyData?.map(change => (
              <div key={change.id} className="text-sm bg-gray-700 p-2 rounded">
                <div className="text-gray-300">
                  <span className="font-semibold">{change.variable_name}</span>
                  {' '}changed by <span className="text-blue-400">{change.changed_by}</span>
                </div>
                <div className="text-gray-400 text-xs">
                  {change.old_value} → {change.new_value}
                </div>
                <div className="text-gray-500 text-xs">
                  {new Date(change.changed_at).toLocaleString()}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
};
