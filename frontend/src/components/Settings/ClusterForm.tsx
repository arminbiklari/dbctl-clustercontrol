import { useState, useEffect } from 'react';
import type { ClusterFull, ClusterCreateInput, ClusterUpdateInput, CredBackend } from '../../types';
import apiClient from '../../api/client';
import NodeEditor from './NodeEditor';
import CredentialConfig from './CredentialConfig';

interface Props {
  cluster?: ClusterFull | null;
  onSaved: (cluster: ClusterFull) => void;
  onCancel: () => void;
}

export default function ClusterForm({ cluster, onSaved, onCancel }: Props) {
  const isEdit = !!cluster;

  const [name, setName] = useState(cluster?.name || '');
  const [instanceName, setInstanceName] = useState(cluster?.instance_name || '');
  const [mysqlPort, setMysqlPort] = useState(cluster?.mysql_port || 3306);
  const [replUser, setReplUser] = useState(cluster?.replication_user || 'infra-replication-user');
  const [mgmtUser, setMgmtUser] = useState(cluster?.management_user || '');
  const [credBackend] = useState<CredBackend>(cluster?.cred_backend || 'store');
  const [vaultReplRole] = useState(cluster?.vault_db_repl_role || '');
  const [vaultMgmtRole] = useState(cluster?.vault_db_mgmt_role || '');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [savedCluster, setSavedCluster] = useState<ClusterFull | null>(cluster || null);
  const [activeTab, setActiveTab] = useState<'metadata' | 'nodes' | 'credentials'>('metadata');

  useEffect(() => {
    if (cluster) {
      setSavedCluster(cluster);
    }
  }, [cluster]);

  const handleSaveMetadata = async () => {
    if (!name.trim()) {
      setError('Name is required');
      return;
    }
    setSaving(true);
    setError('');
    try {
      let result: ClusterFull;
      if (isEdit) {
        const update: ClusterUpdateInput = {
          instance_name: instanceName,
          mysql_port: mysqlPort,
          replication_user: replUser,
          management_user: mgmtUser,
          cred_backend: credBackend,
          vault_db_repl_role: vaultReplRole,
          vault_db_mgmt_role: vaultMgmtRole,
        };
        result = await apiClient.updateCluster(name, update);
      } else {
        const create: ClusterCreateInput = {
          name: name.trim(),
          instance_name: instanceName,
          mysql_port: mysqlPort,
          replication_user: replUser,
          management_user: mgmtUser,
          cred_backend: credBackend,
          vault_db_repl_role: vaultReplRole,
          vault_db_mgmt_role: vaultMgmtRole,
        };
        result = await apiClient.createCluster(create);
      }
      setSavedCluster(result);
      onSaved(result);
      if (!isEdit) setActiveTab('nodes');
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Save failed');
    } finally {
      setSaving(false);
    }
  };

  const refreshCluster = async () => {
    if (!savedCluster) return;
    try {
      const updated = await apiClient.get<ClusterFull>(`/clusters/${savedCluster.name}`);
      setSavedCluster(updated);
    } catch { /* ignore */ }
  };

  const tabs = [
    { id: 'metadata' as const, label: 'Details' },
    { id: 'nodes' as const, label: `Nodes ${savedCluster?.nodes ? `(${savedCluster.nodes.length})` : ''}` },
    { id: 'credentials' as const, label: 'Credentials' },
  ];

  return (
    <div className="bg-db-surface border border-db-border rounded-lg p-4 space-y-4">
      <div className="flex items-center justify-between">
        <h3 className="font-semibold text-db-text">
          {isEdit ? `Edit cluster: ${cluster.name}` : 'Add cluster'}
        </h3>
        <button onClick={onCancel} className="text-db-muted hover:text-db-text text-lg leading-none">✕</button>
      </div>

      {/* Tabs */}
      {savedCluster && (
        <div className="flex gap-1 border-b border-db-border">
          {tabs.map((tab) => (
            <button
              key={tab.id}
              onClick={() => setActiveTab(tab.id)}
              className={`px-3 py-1.5 text-sm -mb-px border-b-2 transition-colors ${
                activeTab === tab.id
                  ? 'border-db-accent text-db-accent'
                  : 'border-transparent text-db-muted hover:text-db-text'
              }`}
            >
              {tab.label}
            </button>
          ))}
        </div>
      )}

      {/* Metadata tab */}
      {(!savedCluster || activeTab === 'metadata') && (
        <div className="space-y-3">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-db-muted mb-1">Cluster Name *</label>
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                disabled={isEdit}
                placeholder="production_db"
                className="w-full px-2 py-1.5 text-sm bg-db-bg border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent disabled:opacity-60"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">Instance Name</label>
              <input
                type="text"
                value={instanceName}
                onChange={(e) => setInstanceName(e.target.value)}
                placeholder="my-mysql-instance"
                className="w-full px-2 py-1.5 text-sm bg-db-bg border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">MySQL Port</label>
              <input
                type="number"
                value={mysqlPort}
                onChange={(e) => setMysqlPort(Number(e.target.value))}
                className="w-full px-2 py-1.5 text-sm bg-db-bg border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">Replication User</label>
              <input
                type="text"
                value={replUser}
                onChange={(e) => setReplUser(e.target.value)}
                placeholder="replication"
                className="w-full px-2 py-1.5 text-sm bg-db-bg border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
            <div>
              <label className="block text-xs text-db-muted mb-1">Management User</label>
              <input
                type="text"
                value={mgmtUser}
                onChange={(e) => setMgmtUser(e.target.value)}
                placeholder="admin_user"
                className="w-full px-2 py-1.5 text-sm bg-db-bg border border-db-border rounded text-db-text focus:outline-none focus:border-db-accent"
              />
            </div>
          </div>

          {error && <p className="text-xs text-red-400">{error}</p>}

          <div className="flex gap-2 pt-1">
            <button
              onClick={handleSaveMetadata}
              disabled={saving}
              className="px-4 py-1.5 text-sm font-medium bg-db-accent text-white rounded hover:opacity-90 disabled:opacity-50"
            >
              {saving ? 'Saving…' : isEdit ? 'Update' : 'Create cluster'}
            </button>
            <button
              onClick={onCancel}
              className="px-4 py-1.5 text-sm font-medium bg-db-border text-db-text rounded hover:opacity-80"
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      {/* Nodes tab */}
      {savedCluster && activeTab === 'nodes' && (
        <NodeEditor
          clusterName={savedCluster.name}
          nodes={savedCluster.nodes || []}
          onChanged={refreshCluster}
        />
      )}

      {/* Credentials tab */}
      {savedCluster && activeTab === 'credentials' && (
        <CredentialConfig
          cluster={savedCluster}
          onSaved={refreshCluster}
        />
      )}
    </div>
  );
}
