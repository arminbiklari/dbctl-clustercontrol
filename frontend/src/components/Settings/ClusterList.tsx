import { useState, useEffect, useCallback } from 'react';
import type { ClusterConfig, ClusterFull } from '../../types';
import apiClient from '../../api/client';
import ClusterForm from './ClusterForm';

export default function ClusterList() {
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
    if (!window.confirm(`Delete cluster "${name}" and all its nodes? This cannot be undone.`)) return;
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

  return (
    <div className="space-y-4">
      {/* Header */}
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

      {/* Add/Edit form */}
      {(addingNew || editingCluster) && (
        <ClusterForm
          cluster={editingCluster}
          onSaved={handleFormSaved}
          onCancel={() => { setAddingNew(false); setEditingCluster(null); }}
        />
      )}

      {/* Cluster table */}
      {loading ? (
        <p className="text-sm text-db-muted">Loading clusters…</p>
      ) : clusters.length === 0 && !addingNew ? (
        <div className="text-center py-12 text-db-muted">
          <p className="text-4xl mb-3">🗄️</p>
          <p className="text-sm">No clusters configured yet.</p>
          <p className="text-xs mt-1">Click "Add cluster" to get started.</p>
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead>
              <tr className="text-xs text-db-muted border-b border-db-border">
                <th className="pb-2 pr-4 font-medium">Cluster</th>
                <th className="pb-2 pr-4 font-medium">Instance</th>
                <th className="pb-2 pr-4 font-medium">Nodes</th>
                <th className="pb-2 pr-4 font-medium">Credentials</th>
                <th className="pb-2 font-medium">Actions</th>
              </tr>
            </thead>
            <tbody>
              {clusters.map((c) => (
                <tr key={c.name} className="border-b border-db-border border-opacity-40 hover:bg-db-surface">
                  <td className="py-2 pr-4 font-mono text-db-text">{c.name}</td>
                  <td className="py-2 pr-4 text-db-muted text-xs">{(c as any).instance_name || '—'}</td>
                  <td className="py-2 pr-4 text-db-muted">{c.node_count}</td>
                  <td className="py-2 pr-4">{backendBadge((c as any).cred_backend || 'store')}</td>
                  <td className="py-2">
                    <div className="flex gap-3">
                      <button
                        onClick={() => handleEdit(c.name)}
                        className="text-xs text-db-accent hover:underline"
                      >
                        Edit
                      </button>
                      <button
                        onClick={() => handleDelete(c.name)}
                        disabled={deletingName === c.name}
                        className="text-xs text-red-400 hover:underline disabled:opacity-50"
                      >
                        {deletingName === c.name ? '…' : 'Delete'}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
