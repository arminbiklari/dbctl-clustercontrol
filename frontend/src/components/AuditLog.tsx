import React, { useState, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { auditAPI } from '@/api/endpoints';
import RefreshButton from './RefreshButton';

interface AuditLogProps {
  cluster?: string;
}

export const AuditLog: React.FC<AuditLogProps> = ({ cluster }) => {
  const [actionFilter, setActionFilter] = useState('');
  const [searchFilter, setSearchFilter] = useState('');
  const [expandedId, setExpandedId] = useState<string | null>(null);

  const { data: auditEntries, refetch, isFetching } = useQuery({
    queryKey: ['auditLog', cluster],
    queryFn: () => auditAPI.list({ cluster, limit: 500 }),
    enabled: true,
  });

  const filteredEntries = useMemo(() => {
    if (!auditEntries) return [];

    let filtered = [...auditEntries];

    if (actionFilter) {
      filtered = filtered.filter(e => e.action?.includes(actionFilter));
    }

    if (searchFilter) {
      const lower = searchFilter.toLowerCase();
      filtered = filtered.filter(
        e =>
          e.user?.toLowerCase().includes(lower) ||
          e.action?.toLowerCase().includes(lower) ||
          e.node?.toLowerCase().includes(lower)
      );
    }

    return filtered.sort(
      (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime()
    );
  }, [auditEntries, actionFilter, searchFilter]);

  const actions = useMemo(() => {
    if (!auditEntries) return [];
    return [...new Set(auditEntries.map(e => e.action).filter(Boolean))];
  }, [auditEntries]);

  return (
    <div className="space-y-4 p-4">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-100">Audit Log</h2>
        <RefreshButton onRefresh={() => refetch()} busy={isFetching} />
      </div>

      {/* Filters */}
      <div className="flex gap-4">
        <input
          type="text"
          placeholder="Search (user, action, node)..."
          value={searchFilter}
          onChange={(e) => setSearchFilter(e.target.value)}
          className="flex-1 px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
        />
        <select
          value={actionFilter}
          onChange={(e) => setActionFilter(e.target.value)}
          className="px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
        >
          <option value="">All Actions</option>
          {actions.map(action => (
            <option key={action} value={action}>
              {action}
            </option>
          ))}
        </select>
      </div>

      {/* Audit Table */}
      <div className="overflow-x-auto bg-gray-800 rounded border border-gray-700">
        <table className="w-full text-sm">
          <thead className="bg-gray-900 border-b border-gray-700 sticky top-0">
            <tr>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Timestamp</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">User</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Action</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Cluster</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Node</th>
              <th className="px-4 py-2 text-center font-semibold text-gray-200">Details</th>
            </tr>
          </thead>
          <tbody>
            {filteredEntries.map(entry => (
              <React.Fragment key={entry.id}>
                <tr className="border-b border-gray-700 hover:bg-gray-750">
                  <td className="px-4 py-2 text-gray-400 text-xs whitespace-nowrap">
                    {new Date(entry.timestamp).toLocaleString()}
                  </td>
                  <td className="px-4 py-2 text-gray-300">{entry.user || '-'}</td>
                  <td className="px-4 py-2">
                    <span
                      className={`px-2 py-1 rounded text-xs font-semibold ${
                        entry.action?.includes('change') || entry.action?.includes('set')
                          ? 'bg-yellow-900 text-yellow-200'
                          : entry.action?.includes('kill') || entry.action?.includes('drop')
                            ? 'bg-red-900 text-red-200'
                            : 'bg-blue-900 text-blue-200'
                      }`}
                    >
                      {entry.action}
                    </span>
                  </td>
                  <td className="px-4 py-2 text-gray-300">{entry.cluster || '-'}</td>
                  <td className="px-4 py-2 text-gray-400">{entry.node || '-'}</td>
                  <td className="px-4 py-2 text-center">
                    <button
                      onClick={() =>
                        setExpandedId(expandedId === entry.id ? null : entry.id)
                      }
                      className="text-blue-400 hover:text-blue-300"
                    >
                      {expandedId === entry.id ? '▼' : '▶'}
                    </button>
                  </td>
                </tr>

                {expandedId === entry.id && (
                  <tr className="bg-gray-700 bg-opacity-50 border-b border-gray-700">
                    <td colSpan={6} className="px-4 py-3">
                      <div className="space-y-2 text-sm">
                        {entry.details && (
                          <div>
                            <span className="font-semibold text-gray-200">Details:</span>
                            <pre className="bg-gray-900 p-2 rounded mt-1 text-xs overflow-auto max-h-40">
                              {typeof entry.details === 'string'
                                ? entry.details
                                : JSON.stringify(entry.details, null, 2)}
                            </pre>
                          </div>
                        )}
                        {entry.result && (
                          <div>
                            <span className="font-semibold text-gray-200">Result:</span>
                            <div className="text-gray-300 mt-1">{entry.result}</div>
                          </div>
                        )}
                      </div>
                    </td>
                  </tr>
                )}
              </React.Fragment>
            ))}
          </tbody>
        </table>
      </div>

      {filteredEntries.length === 0 && (
        <div className="text-gray-400 text-center py-8">No audit entries found</div>
      )}

      {/* Entry Count */}
      <div className="text-gray-400 text-sm">
        Showing {filteredEntries.length} of {auditEntries?.length || 0} entries
      </div>
    </div>
  );
};
