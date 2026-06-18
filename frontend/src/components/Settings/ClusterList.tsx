import { useState, useEffect, useCallback } from 'react';
import type { ClusterConfig, ClusterFull } from '../../types';
import apiClient from '../../api/client';
import ClusterForm from './ClusterForm';
import { DataTable, type ColumnDef } from '../ui/DataTable';
import { useConfirm } from '../ui/ConfirmProvider';

export default function ClusterList() {
  const confirmDialog = useConfirm();
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [addingNew, setAddingNew] = useState(false);
  const [editingCluster, setEditingCluster] = useState<ClusterFull | null>(null);
  const [deletingName, setDeletingName] = useState<string | null>(null);

  const fetchClusters = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const data = await apiClient.get<ClusterConfig[]>('/clusters');
      setClusters(data || []);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to load clusters');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchClusters();
  }, [fetchClusters]);

  const handleEdit = async (name: string) => {
    try {
      const full = await apiClient.get<ClusterFull>(`/clusters/${name}`);
      setEditingCluster(full);
      setAddingNew(false);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to load cluster');
    }
  };

  const handleDelete = async (name: string) => {
    const ok = await confirmDialog({
      title: `Delete cluster "${name}"`,
      description: `All nodes and configuration for "${name}" will be permanently removed. This cannot be undone.`,
      action: 'Delete Cluster',
      variant: 'destructive',
      confirmPhrase: name,
    });
    if (!ok) return;
    setDeletingName(name);
    try {
      await apiClient.deleteCluster(name);
      await fetchClusters();
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to delete cluster');
    } finally {
      setDeletingName(null);
    }
  };

  const handleFormSaved = (cluster: ClusterFull) => {
    fetchClusters();
    setEditingCluster(cluster);
    setAddingNew(false);
  };

  const backendBadge = (backend: string) => {
    if (backend === 'vault_db_engine') {
      return <span className="px-1.5 py-0.5 text-xs rounded bg-green-900 text-green-300">Vault DB</span>;
    }
    return <span className="px-1.5 py-0.5 text-xs rounded bg-db-border text-db-muted">Store</span>;
  };

  const clusterColumns: ColumnDef<ClusterConfig>[] = [
    { key: 'name', label: 'Cluster', render: (c) => <span className="font-mono text-db-text">{c.name}</span> },
    { key: 'instance_name', label: 'Instance', render: (c) => <span className="text-db-muted text-xs">{(c as any).instance_name || '—'}</span> },
    { key: 'node_count', label: 'Nodes', tdClassName: 'text-db-muted' },
    { key: 'cred_backend', label: 'Credentials', render: (c) => backendBadge((c as any).cred_backend || 'store') },
    {
      key: 'actions', label: 'Actions',
      render: (c) => (
        <div className="flex gap-3">
          <button onClick={() => handleEdit(c.name)} className="text-xs text-db-accent hover:underline">Edit</button>
          <button onClick={() => handleDelete(c.name)} disabled={deletingName === c.name} className="text-xs text-red-400 hover:underline disabled:opacity-50">
            {deletingName === c.name ? '…' : 'Delete'}
          </button>
        </div>
      ),
    },
  ];

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-semibold text-db-text">MySQL Clusters</h2>
        {!addingNew && !editingCluster && (
          <button
            onClick={() => { setAddingNew(true); setEditingCluster(null); }}
            className="px-3 py-1.5 text-sm font-medium bg-db-accent text-white rounded hover:opacity-90"
          >
            + Add cluster
          </button>
        )}
      </div>

      {error && <p className="text-xs text-red-400">{error}</p>}

      {(addingNew || editingCluster) && (
        <ClusterForm
          cluster={editingCluster}
          onSaved={handleFormSaved}
          onCancel={() => { setAddingNew(false); setEditingCluster(null); }}
        />
      )}

      {!loading && clusters.length === 0 && !addingNew ? (
        <div className="text-center py-12 text-db-muted">
          <p className="text-4xl mb-3">🗄️</p>
          <p className="text-sm">No clusters configured yet.</p>
          <p className="text-xs mt-1">Click "Add cluster" to get started.</p>
        </div>
      ) : (
        <DataTable
          columns={clusterColumns}
          data={clusters}
          rowKey={(c) => c.name}
          isLoading={loading}
          emptyMessage="No clusters configured."
          stickyHeader={false}
          containerClassName="overflow-x-auto"
        />
      )}
    </div>
  );
}
