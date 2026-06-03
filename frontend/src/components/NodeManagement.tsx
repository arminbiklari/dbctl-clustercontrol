import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { clustersAPI } from '@/api/endpoints';
import Search from '@mui/icons-material/Search';
import MoreVert from '@mui/icons-material/MoreVert';
import RefreshButton from './RefreshButton';

interface NodeManagementProps {
  cluster: string;
}

function NodeManagement({ cluster }: NodeManagementProps) {
  const [searchTerm, setSearchTerm] = useState('');
  const [roleFilter, setRoleFilter] = useState<'all' | 'master' | 'replica'>('all');

  const { data: status, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: async () => {
      const response = await clustersAPI.status(cluster);
      return response;
    },
    retry: false,
  });

  if (isLoading) {
    return <div className="text-center py-8 text-db-muted">Loading nodes...</div>;
  }

  if (error) {
    const axiosErr = error as any;
    const apiMsg: string = axiosErr?.response?.data?.error ?? String(error);
    const isCredential = apiMsg.toLowerCase().includes('credential') ||
      apiMsg.toLowerCase().includes('decrypt') ||
      axiosErr?.response?.status === 503;
    return (
      <div className="p-6 rounded-lg bg-db-surface border border-db-danger text-db-danger text-sm">
        <strong>{isCredential ? 'Credential Error' : 'Connection Error'}</strong>
        <p className="mt-1 text-db-muted">{isCredential
          ? 'Cannot load nodes — cluster credentials are not configured. Go to Settings to configure them.'
          : apiMsg}
        </p>
      </div>
    );
  }

  if (!status || !status.nodes) {
    return <div className="text-center py-8 text-db-muted">No nodes found</div>;
  }

  const filteredNodes = status.nodes.filter((node) => {
    const matchesSearch = node.hostname.toLowerCase().includes(searchTerm.toLowerCase());
    const matchesRole =
      roleFilter === 'all' ||
      (roleFilter === 'master' && node.is_master) ||
      (roleFilter === 'replica' && !node.is_master);
    return matchesSearch && matchesRole;
  });

  return (
    <div className="space-y-6">
      {/* Filters */}
      <div className="flex gap-4 items-center">
        <div className="relative flex-1">
          <Search className="absolute left-3 top-2.5 w-4 h-4 text-db-muted" />
          <input
            type="text"
            placeholder="Search nodes..."
            value={searchTerm}
            onChange={(e) => setSearchTerm(e.target.value)}
            className="w-full pl-10 pr-4 py-2 rounded bg-db-surface border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
          />
        </div>
        <div className="flex gap-2">
          {(['all', 'master', 'replica'] as const).map((role) => (
            <button
              key={role}
              onClick={() => setRoleFilter(role)}
              className={`px-3 py-2 rounded text-sm font-medium transition-colors ${
                roleFilter === role
                  ? 'bg-db-accent text-white'
                  : 'bg-db-surface border border-db-border text-db-muted hover:text-db-text'
              }`}
            >
              {role.charAt(0).toUpperCase() + role.slice(1)}
            </button>
          ))}
        </div>
        <RefreshButton onRefresh={() => refetch()} busy={isFetching} />
      </div>

      {/* Nodes Table */}
      <div className="bg-db-surface border border-db-border rounded-lg overflow-x-auto">
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-db-border bg-db-bg">
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                Hostname
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                Address
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                Role
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                Status
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                IO Thread
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                SQL Thread
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                Lag
              </th>
              <th className="text-left py-3 px-4 text-db-muted font-semibold text-xs uppercase">
                Actions
              </th>
            </tr>
          </thead>
          <tbody>
            {filteredNodes.map((node) => (
              <tr key={node.hostname} className="border-b border-db-border hover:bg-db-bg">
                <td className="py-3 px-4 font-mono text-db-text">{node.hostname}</td>
                <td className="py-3 px-4 font-mono text-db-muted text-xs">
                  {node.host}:{node.port}
                </td>
                <td className="py-3 px-4">
                  <span
                    className={`px-2 py-1 rounded text-xs font-semibold ${
                      node.is_master
                        ? 'bg-db-accent bg-opacity-20 text-db-accent'
                        : 'bg-db-muted bg-opacity-20 text-db-muted'
                    }`}
                  >
                    {node.is_master ? 'Master' : 'Replica'}
                  </span>
                </td>
                <td className="py-3 px-4">
                  <div className="flex items-center gap-2">
                    <span
                      className={`inline-block w-2 h-2 rounded-full ${
                        node.reachable ? 'bg-db-success' : 'bg-db-danger'
                      }`}
                    />
                    <span className={node.reachable ? 'text-db-success' : 'text-db-danger'}>
                      {node.reachable ? 'Up' : 'Down'}
                    </span>
                  </div>
                </td>
                <td className="py-3 px-4">
                  {node.replica_status?.io_running === 'Yes' ? (
                    <span className="text-db-success">Yes</span>
                  ) : (
                    <span className="text-db-warning">No</span>
                  )}
                </td>
                <td className="py-3 px-4">
                  {node.replica_status?.sql_running === 'Yes' ? (
                    <span className="text-db-success">Yes</span>
                  ) : (
                    <span className="text-db-warning">No</span>
                  )}
                </td>
                <td className="py-3 px-4 text-db-muted">
                  {node.replica_status?.seconds_behind_source !== undefined
                    ? `${node.replica_status.seconds_behind_source}s`
                    : '—'}
                </td>
                <td className="py-3 px-4">
                  <button
                    className="p-1 hover:bg-db-border rounded transition-colors"
                    title="More actions"
                  >
                    <MoreVert className="w-4 h-4 text-db-muted" />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {filteredNodes.length === 0 && (
        <div className="text-center py-8 text-db-muted">No nodes match your filters</div>
      )}
    </div>
  );
}

export default NodeManagement;
