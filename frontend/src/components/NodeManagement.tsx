import { useState, useRef, useEffect } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { clustersAPI, nodesAPI, semiSyncAPI } from '@/api/endpoints';
import type { InstanceStatus } from '@/types';
import Search from '@mui/icons-material/Search';
import MoreVert from '@mui/icons-material/MoreVert';
import RefreshButton from './RefreshButton';
import { DataTable, type ColumnDef } from './ui/DataTable';
import { useAuthStore } from '@/stores/auth';
import { hasRole } from '@/utils/roles';
import { useSuperuserPrompt, ensureSuperuser } from '@/components/ui/SuperuserModal';
import { useCapabilitiesStore } from '@/stores/capabilities';

interface NodeManagementProps {
  cluster: string;
}

type MenuAction = 'processlist' | 'query' | 'variables' | 'maintenance' | 'unmaintenance' | 'drain';

function NodeManagement({ cluster }: NodeManagementProps) {
  const navigate = useNavigate();
  const { user } = useAuthStore();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  const canAct = hasRole(user?.role, 'operator');
  const promptSuperuser = useSuperuserPrompt();
  const [searchTerm, setSearchTerm] = useState('');
  const [roleFilter, setRoleFilter] = useState<'all' | 'master' | 'replica'>('all');
  const [openMenuHostname, setOpenMenuHostname] = useState<string | null>(null);
  const [menuPos, setMenuPos] = useState<{ top: number; right: number } | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);

  const { data: semiSyncNodes } = useQuery({
    queryKey: ['semi-sync-status', cluster],
    queryFn: () => semiSyncAPI.status(cluster),
    refetchInterval: 60_000,
    retry: false,
  });
  const semiSyncMap = Object.fromEntries(
    (semiSyncNodes ?? []).map((n) => [n.hostname, n.status])
  );

  const { data: status, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: async () => {
      const response = await clustersAPI.status(cluster);
      return response;
    },
    retry: false,
  });

  const actionMutation = useMutation({
    mutationFn: ({ hostname, action }: { hostname: string; action: 'maintenance' | 'unmaintenance' | 'drain' }) =>
      nodesAPI.action(cluster, hostname, action),
    onSuccess: () => refetch(),
  });

  // Close menu when clicking outside
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setOpenMenuHostname(null);
        setMenuPos(null);
      }
    };
    document.addEventListener('mousedown', handler);
    return () => document.removeEventListener('mousedown', handler);
  }, []);

  const handleMenuAction = async (hostname: string, action: MenuAction) => {
    setOpenMenuHostname(null);
    setMenuPos(null);
    if (action === 'processlist' || action === 'query' || action === 'variables') {
      navigate(`/${cluster}/${action}?hostname=${encodeURIComponent(hostname)}`);
    } else {
      if (!await ensureSuperuser(promptSuperuser)) return;
      actionMutation.mutate({ hostname, action });
    }
  };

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

  const nodeColumns: ColumnDef<InstanceStatus>[] = [
    {
      key: 'hostname', label: 'Hostname',
      render: (n) => <span className="font-mono text-db-text">{n.hostname}</span>,
    },
    {
      key: 'address', label: 'Address',
      render: (n) => <span className="font-mono text-db-muted text-xs">{n.host}:{n.port}</span>,
    },
    {
      key: 'role', label: 'Role',
      render: (n) => {
        const ss = semiSyncMap[n.hostname];
        const semiSyncActive = ss && (ss.master_clients > 0 || ss.slave_enabled);
        return (
          <div className="flex items-center gap-1.5">
            <span className={`px-2 py-1 rounded text-xs font-semibold ${n.is_master ? 'bg-db-accent bg-opacity-20 text-db-accent' : 'bg-db-muted bg-opacity-20 text-db-muted'}`}>
              {n.is_master ? 'Master' : 'Replica'}
            </span>
            {semiSyncActive && (
              <span className="px-1.5 py-0.5 rounded text-xs font-semibold bg-green-900 text-green-300" title="Semi-sync replication active">
                SEMI-SYNC
              </span>
            )}
          </div>
        );
      },
    },
    {
      key: 'status', label: 'Status',
      render: (n) => (
        <div className="flex items-center gap-2">
          <span className={`inline-block w-2 h-2 rounded-full ${n.reachable ? 'bg-db-success' : 'bg-db-danger'}`} />
          <span className={n.reachable ? 'text-db-success' : 'text-db-danger'}>{n.reachable ? 'Up' : 'Down'}</span>
        </div>
      ),
    },
    {
      key: 'io_thread', label: 'IO Thread',
      render: (n) => n.replica_status?.io_running === 'Yes'
        ? <span className="text-db-success">Yes</span>
        : <span className="text-db-warning">No</span>,
    },
    {
      key: 'sql_thread', label: 'SQL Thread',
      render: (n) => n.replica_status?.sql_running === 'Yes'
        ? <span className="text-db-success">Yes</span>
        : <span className="text-db-warning">No</span>,
    },
    {
      key: 'lag', label: 'Lag',
      render: (n) => (
        <span className="text-db-muted">
          {n.replica_status?.seconds_behind_source !== undefined ? `${n.replica_status.seconds_behind_source}s` : '—'}
        </span>
      ),
    },
    ...(canAct ? [{
      key: 'actions', label: 'Actions',
      render: (node: InstanceStatus) => (
        <div ref={openMenuHostname === node.hostname ? menuRef : null}>
          <button
            onClick={(e) => {
              if (openMenuHostname === node.hostname) {
                setOpenMenuHostname(null);
                setMenuPos(null);
              } else {
                const rect = (e.currentTarget as HTMLButtonElement).getBoundingClientRect();
                setMenuPos({ top: rect.bottom + 4, right: window.innerWidth - rect.right });
                setOpenMenuHostname(node.hostname);
              }
            }}
            className="p-1 hover:bg-db-border rounded transition-colors"
            title="More actions"
          >
            <MoreVert className="w-4 h-4 text-db-muted" />
          </button>
          {openMenuHostname === node.hostname && menuPos && (
            <div
              style={{ position: 'fixed', top: menuPos.top, right: menuPos.right, zIndex: 9999 }}
              className="w-52 bg-gray-800 border border-gray-600 rounded-lg shadow-xl py-1"
            >
              <div className="px-3 py-1.5 text-xs font-semibold text-gray-400 uppercase tracking-wide border-b border-gray-700 mb-1">
                Navigate to node
              </div>
              {hasRole(user?.role, 'operator') && <button onClick={() => handleMenuAction(node.hostname, 'processlist')} className="w-full text-left px-3 py-2 text-sm text-gray-200 hover:bg-gray-700">Processlist</button>}
              {writeMode && hasRole(user?.role, 'dba') && <button onClick={() => handleMenuAction(node.hostname, 'query')} className="w-full text-left px-3 py-2 text-sm text-gray-200 hover:bg-gray-700">Execute Query</button>}
              {writeMode && hasRole(user?.role, 'dba') && <button onClick={() => handleMenuAction(node.hostname, 'variables')} className="w-full text-left px-3 py-2 text-sm text-gray-200 hover:bg-gray-700">Variables</button>}
              {writeMode && (
                <>
                  <div className="border-t border-gray-700 my-1" />
                  <div className="px-3 py-1.5 text-xs font-semibold text-gray-400 uppercase tracking-wide">Node operations</div>
                  <button onClick={() => handleMenuAction(node.hostname, 'maintenance')} disabled={actionMutation.isPending} className="w-full text-left px-3 py-2 text-sm text-yellow-300 hover:bg-gray-700 disabled:opacity-50">Maintenance Mode</button>
                  <button onClick={() => handleMenuAction(node.hostname, 'unmaintenance')} disabled={actionMutation.isPending} className="w-full text-left px-3 py-2 text-sm text-green-300 hover:bg-gray-700 disabled:opacity-50">Remove Maintenance</button>
                  <button onClick={() => handleMenuAction(node.hostname, 'drain')} disabled={actionMutation.isPending} className="w-full text-left px-3 py-2 text-sm text-red-300 hover:bg-gray-700 disabled:opacity-50">Drain Connections</button>
                </>
              )}
            </div>
          )}
        </div>
      ),
    } satisfies ColumnDef<InstanceStatus>] : []),
  ];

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

      <DataTable
        columns={nodeColumns}
        data={filteredNodes}
        rowKey={(n) => n.hostname}
        emptyMessage="No nodes match your filters"
        containerClassName="bg-db-surface border border-db-border rounded-lg overflow-x-auto"
      />
    </div>
  );
}

export default NodeManagement;
