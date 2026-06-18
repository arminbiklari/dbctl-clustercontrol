import { useState } from 'react';
import type { NodeRecord, NodeInput } from '../../types';
import apiClient from '../../api/client';
import { nodesAPI } from '../../api/endpoints';
import { DataTable, type ColumnDef } from '../ui/DataTable';
import { useConfirm } from '../ui/ConfirmProvider';

interface Props {
  clusterName: string;
  nodes: NodeRecord[];
  onChanged: () => void;
}

interface NodeForm {
  hostname: string;
  host: string;
  port: number;
  ssh_port: number;
  proxysql_reader_weight: number;
  is_backup_node: boolean;
  is_data_node: boolean;
}

interface PingResult {
  ok: boolean;
  latency_ms?: number;
  error?: string;
}

const defaultForm = (): NodeForm => ({
  hostname: '',
  host: '',
  port: 3306,
  ssh_port: 22,
  proxysql_reader_weight: 50,
  is_backup_node: false,
  is_data_node: false,
});

export default function NodeEditor({ clusterName, nodes, onChanged }: Props) {
  const confirmDialog = useConfirm();
  const [adding, setAdding] = useState(false);
  const [form, setForm] = useState<NodeForm>(defaultForm());
  const [saving, setSaving] = useState(false);
  const [deletingHostname, setDeletingHostname] = useState<string | null>(null);
  const [error, setError] = useState('');
  const [pingState, setPingState] = useState<Record<string, { loading: boolean; result?: PingResult }>>({});

  const handleAdd = async () => {
    if (!form.hostname || !form.host) {
      setError('Hostname and host (IP) are required');
      return;
    }
    setSaving(true);
    setError('');
    const input: NodeInput = {
      hostname: form.hostname,
      host: form.host,
      port: form.port,
      ssh_port: form.ssh_port,
      proxysql_reader_weight: form.proxysql_reader_weight,
      is_backup_node: form.is_backup_node,
      is_data_node: form.is_data_node,
    };
    try {
      await apiClient.addNode(clusterName, input);
      setForm(defaultForm());
      setAdding(false);
      onChanged();
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to add node');
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (hostname: string) => {
    const ok = await confirmDialog({
      title: `Remove node "${hostname}"`,
      description: `This node will be removed from cluster "${clusterName}". The MySQL server itself is not affected.`,
      action: 'Remove Node',
      variant: 'standard',
    });
    if (!ok) return;
    setDeletingHostname(hostname);
    try {
      await apiClient.deleteNode(clusterName, hostname);
      onChanged();
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to delete node');
    } finally {
      setDeletingHostname(null);
    }
  };

  const handlePing = async (hostname: string) => {
    setPingState(prev => ({ ...prev, [hostname]: { loading: true } }));
    try {
      const result = await nodesAPI.ping(clusterName, hostname) as PingResult;
      setPingState(prev => ({ ...prev, [hostname]: { loading: false, result } }));
    } catch (e: any) {
      setPingState(prev => ({
        ...prev,
        [hostname]: {
          loading: false,
          result: { ok: false, error: e?.response?.data?.error || e.message || 'ping failed' },
        },
      }));
    }
  };

  const nodeColumns: ColumnDef<NodeRecord>[] = [
    { key: 'hostname', label: 'Hostname', render: (n) => <span className="font-mono text-db-text">{n.hostname}</span> },
    { key: 'host', label: 'Host', tdClassName: 'text-db-muted' },
    { key: 'port', label: 'Port', tdClassName: 'text-db-muted' },
    { key: 'proxysql_reader_weight', label: 'Weight', tdClassName: 'text-db-muted' },
    { key: 'is_backup_node', label: 'Backup', render: (n) => <span className="text-db-muted">{n.is_backup_node ? '✓' : ''}</span> },
    {
      key: 'ping', label: 'Connection',
      render: (n) => {
        const ps = pingState[n.hostname];
        return (
          <div className="flex items-center gap-2">
            <button
              onClick={() => handlePing(n.hostname)}
              disabled={ps?.loading}
              className="text-xs text-db-accent hover:underline disabled:opacity-50"
            >
              {ps?.loading ? '…' : 'Test'}
            </button>
            {ps?.result && (
              ps.result.ok
                ? <span className="text-xs text-green-400 font-mono">{ps.result.latency_ms}ms</span>
                : <span className="text-xs text-red-400 font-mono truncate max-w-[200px]" title={ps.result.error}>{ps.result.error}</span>
            )}
          </div>
        );
      },
    },
    {
      key: 'remove', label: '',
      render: (n) => (
        <button onClick={() => handleDelete(n.hostname)} disabled={deletingHostname === n.hostname} className="text-red-400 hover:text-red-300 disabled:opacity-50 text-xs">
          {deletingHostname === n.hostname ? '…' : 'Remove'}
        </button>
      ),
    },
  ];

  return (
    <div className="space-y-2">
      {nodes.length > 0 && (
        <DataTable
          columns={nodeColumns}
          data={nodes}
          rowKey={(n) => n.hostname}
          stickyHeader={false}
        />
      )}
      {nodes.length === 0 && !adding && (
        <p className="text-xs text-db-muted italic">No nodes yet.</p>
      )}

      {/* Add node form */}
      {adding && (
        <div className="p-3 bg-db-bg rounded border border-db-border space-y-2">
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="block text-xs text-db-muted mb-1">Hostname *</label>
              <input
                type="text"
                value={form.hostname}
                onChange={(e) => setForm({ ...form, hostname: e.target.value })}
                placeholder="db-primary"
                className="w-full px-2 py-1 text-xs bg-db-surface border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">Host (IP) *</label>
              <input
                type="text"
                value={form.host}
                onChange={(e) => setForm({ ...form, host: e.target.value })}
                placeholder="192.168.1.10"
                className="w-full px-2 py-1 text-xs bg-db-surface border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">MySQL Port</label>
              <input
                type="number"
                value={form.port}
                onChange={(e) => setForm({ ...form, port: Number(e.target.value) })}
                className="w-full px-2 py-1 text-xs bg-db-surface border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">ProxySQL Reader Weight</label>
              <input
                type="number"
                value={form.proxysql_reader_weight}
                onChange={(e) => setForm({ ...form, proxysql_reader_weight: Number(e.target.value) })}
                className="w-full px-2 py-1 text-xs bg-db-surface border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
              <p className="text-xs text-db-muted mt-0.5">Lower = preferred writer (10 = primary)</p>
            </div>
          </div>
          <div className="flex gap-4">
            <label className="flex items-center gap-1.5 cursor-pointer text-xs text-db-text">
              <input type="checkbox" checked={form.is_backup_node} onChange={(e) => setForm({ ...form, is_backup_node: e.target.checked })} />
              Backup node
            </label>
            <label className="flex items-center gap-1.5 cursor-pointer text-xs text-db-text">
              <input type="checkbox" checked={form.is_data_node} onChange={(e) => setForm({ ...form, is_data_node: e.target.checked })} />
              Data node (exclude from ProxySQL readers)
            </label>
          </div>
          {error && <p className="text-xs text-red-400">{error}</p>}
          <div className="flex gap-2">
            <button
              onClick={handleAdd}
              disabled={saving}
              className="px-3 py-1 text-xs font-medium bg-db-accent text-white rounded hover:opacity-90 disabled:opacity-50"
            >
              {saving ? 'Adding…' : 'Add Node'}
            </button>
            <button
              onClick={() => { setAdding(false); setForm(defaultForm()); setError(''); }}
              className="px-3 py-1 text-xs font-medium bg-db-border text-db-text rounded hover:opacity-80"
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      {!adding && (
        <button
          onClick={() => setAdding(true)}
          className="text-xs text-db-accent hover:underline"
        >
          + Add node
        </button>
      )}
    </div>
  );
}
