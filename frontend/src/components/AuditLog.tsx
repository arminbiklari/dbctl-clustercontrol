import { useState, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { auditAPI } from '@/api/endpoints';
import type { AuditEntry } from '@/types';
import RefreshButton from './RefreshButton';
import { DataTable, type ColumnDef } from './ui/DataTable';

interface AuditLogProps {
  cluster?: string;
}

export function AuditLog({ cluster }: AuditLogProps) {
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

  function actionBadgeClass(action?: string) {
    if (!action) return 'bg-blue-900 text-blue-200';
    if (action.includes('change') || action.includes('set')) return 'bg-yellow-900 text-yellow-200';
    if (action.includes('kill') || action.includes('drop')) return 'bg-red-900 text-red-200';
    return 'bg-blue-900 text-blue-200';
  }

  const auditColumns: ColumnDef<AuditEntry>[] = [
    {
      key: 'timestamp', label: 'Timestamp',
      render: (e) => <span className="text-xs whitespace-nowrap text-gray-400">{new Date(e.timestamp).toLocaleString()}</span>,
    },
    { key: 'user', label: 'User', render: (e) => <span className="text-gray-300">{e.user || '-'}</span> },
    {
      key: 'action', label: 'Action',
      render: (e) => <span className={`px-2 py-1 rounded text-xs font-semibold ${actionBadgeClass(e.action)}`}>{e.action}</span>,
    },
    { key: 'cluster', label: 'Cluster', render: (e) => <span className="text-gray-300">{e.cluster || '-'}</span> },
    { key: 'node', label: 'Node', render: (e) => <span className="text-gray-400">{e.node || '-'}</span> },
    {
      key: 'details', label: 'Details', align: 'center',
      render: (e) => (
        <button
          onClick={(ev) => { ev.stopPropagation(); setExpandedId(expandedId === e.id ? null : e.id); }}
          className="text-blue-400 hover:text-blue-300"
        >
          {expandedId === e.id ? '▼' : '▶'}
        </button>
      ),
    },
  ];

  return (
    <div className="space-y-4 p-4">
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-100">Audit Log</h2>
        <RefreshButton onRefresh={() => refetch()} busy={isFetching} />
      </div>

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
            <option key={action} value={action}>{action}</option>
          ))}
        </select>
      </div>

      <DataTable
        columns={auditColumns}
        data={filteredEntries}
        rowKey={(e) => e.id}
        expandedRowKey={expandedId}
        renderExpanded={(e) => (
          <div className="space-y-2 text-sm">
            {e.details && (
              <div>
                <span className="font-semibold text-gray-200">Details:</span>
                <pre className="bg-gray-900 p-2 rounded mt-1 text-xs overflow-auto max-h-40">
                  {typeof e.details === 'string' ? e.details : JSON.stringify(e.details, null, 2)}
                </pre>
              </div>
            )}
            {e.result && (
              <div>
                <span className="font-semibold text-gray-200">Result:</span>
                <div className="text-gray-300 mt-1">{e.result}</div>
              </div>
            )}
          </div>
        )}
        emptyMessage="No audit entries found"
        containerClassName="overflow-x-auto bg-gray-800 rounded border border-gray-700"
        footer={`Showing ${filteredEntries.length} of ${auditEntries?.length ?? 0} entries`}
      />
    </div>
  );
}
