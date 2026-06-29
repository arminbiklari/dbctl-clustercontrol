import { useState } from 'react';
import type { CredBackend, CredentialInput, CredentialTestResult, ClusterFull } from '../../types';
import apiClient from '../../api/client';

interface Props {
  cluster: ClusterFull;
  onSaved: () => void;
}

export default function CredentialConfig({ cluster, onSaved }: Props) {
  const [backend, setBackend] = useState<CredBackend>(cluster.cred_backend);
  const [replPwd, setReplPwd] = useState('');
  const [mgmtPwd, setMgmtPwd] = useState('');
  const [monitorUser, setMonitorUser] = useState(cluster.monitor_user || '');
  const [monitorPwd, setMonitorPwd] = useState('');
  const [vaultReplRole, setVaultReplRole] = useState(cluster.vault_db_repl_role || '');
  const [vaultMgmtRole, setVaultMgmtRole] = useState(cluster.vault_db_mgmt_role || '');
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<CredentialTestResult | null>(null);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');

  const handleSave = async () => {
    setSaving(true);
    setError('');
    setSuccess('');
    setTestResult(null);

    const payload: CredentialInput = { cred_backend: backend };
    if (backend === 'store') {
      // Always send passwords (even empty string = passwordless MySQL).
      // The backend distinguishes null (don't change) from "" (set to empty).
      payload.replication_password = replPwd;
      payload.management_password = mgmtPwd;
      if (monitorUser !== '') payload.monitor_user = monitorUser;
      if (monitorPwd !== '') payload.monitor_password = monitorPwd;
    } else {
      payload.vault_db_repl_role = vaultReplRole;
      payload.vault_db_mgmt_role = vaultMgmtRole;
    }

    try {
      await apiClient.setCredentials(cluster.name, payload);
      setSuccess('Credentials saved successfully.');
      setReplPwd('');
      setMgmtPwd('');
      setMonitorPwd('');
      onSaved();
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to save credentials');
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setTestResult(null);
    setError('');
    try {
      const result = await apiClient.testCredentials(cluster.name);
      setTestResult(result);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Test request failed');
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Backend selector */}
      <div>
        <p className="text-sm font-medium text-db-text mb-2">Credential Backend</p>
        <div className="flex gap-4">
          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="radio"
              name={`backend-${cluster.name}`}
              value="store"
              checked={backend === 'store'}
              onChange={() => setBackend('store')}
              className="accent-db-accent"
            />
            <span className="text-sm text-db-text">
              Store (PostgreSQL)
              <span className="ml-1 text-xs text-db-muted">— dev / simple</span>
            </span>
          </label>
          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="radio"
              name={`backend-${cluster.name}`}
              value="vault_db_engine"
              checked={backend === 'vault_db_engine'}
              onChange={() => setBackend('vault_db_engine')}
              className="accent-db-accent"
            />
            <span className="text-sm text-db-text">
              Vault DB Engine
              <span className="ml-1 text-xs text-green-400">— recommended</span>
            </span>
          </label>
        </div>
      </div>

      {/* Store backend fields */}
      {backend === 'store' && (
        <div className="space-y-3 p-3 bg-db-bg rounded border border-db-border">
          <p className="text-xs text-db-muted">
            Passwords are encrypted with AES-256-GCM and stored in PostgreSQL.
            Leave blank = empty password (passwordless MySQL for local dev).
          </p>
          <div>
            <label className="block text-xs text-db-muted mb-1">Replication Password</label>
            <input
              type="password"
              value={replPwd}
              onChange={(e) => setReplPwd(e.target.value)}
              placeholder="Leave blank to keep existing"
              className="w-full px-2 py-1.5 text-sm bg-db-surface border border-db-border rounded text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
            />
          </div>
          <div>
            <label className="block text-xs text-db-muted mb-1">Management Password</label>
            <input
              type="password"
              value={mgmtPwd}
              onChange={(e) => setMgmtPwd(e.target.value)}
              placeholder="Leave blank to keep existing"
              className="w-full px-2 py-1.5 text-sm bg-db-surface border border-db-border rounded text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
            />
          </div>
          <div className="pt-1 border-t border-db-border">
            <p className="text-xs text-db-muted mb-2">
              Monitor User — read-only MySQL account for monitoring probes and dashboards.
              Leave username blank to fall back to management user.
            </p>
            <div className="flex gap-2">
              <div className="flex-1">
                <label className="block text-xs text-db-muted mb-1">Monitor Username</label>
                <input
                  type="text"
                  value={monitorUser}
                  onChange={(e) => setMonitorUser(e.target.value)}
                  placeholder={cluster.monitor_user || 'dbctl_monitor'}
                  className="w-full px-2 py-1.5 text-sm bg-db-surface border border-db-border rounded text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
                  spellCheck={false}
                />
              </div>
              <div className="flex-1">
                <label className="block text-xs text-db-muted mb-1">Monitor Password</label>
                <input
                  type="password"
                  value={monitorPwd}
                  onChange={(e) => setMonitorPwd(e.target.value)}
                  placeholder="Leave blank to keep existing"
                  className="w-full px-2 py-1.5 text-sm bg-db-surface border border-db-border rounded text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
                />
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Vault DB Engine fields */}
      {backend === 'vault_db_engine' && (
        <div className="space-y-3 p-3 bg-db-bg rounded border border-db-border">
          <p className="text-xs text-db-muted">
            Vault Database Secret Engine will generate short-lived dynamic MySQL credentials
            for each operation. The role must be configured in Vault beforehand.
          </p>
          <div>
            <label className="block text-xs text-db-muted mb-1">
              Vault DB Role (Replication) <span className="text-red-400">*</span>
            </label>
            <input
              type="text"
              value={vaultReplRole}
              onChange={(e) => setVaultReplRole(e.target.value)}
              placeholder="e.g. dbctl-wallex-staging"
              className="w-full px-2 py-1.5 text-sm bg-db-surface border border-db-border rounded text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
            />
            <p className="text-xs text-db-muted mt-1">
              Maps to: <code className="text-db-accent">vault read database/creds/{'{role}'}</code>
            </p>
          </div>
          <div>
            <label className="block text-xs text-db-muted mb-1">
              Vault DB Role (Management)
              <span className="ml-1 text-xs text-db-muted">(optional — uses replication role if empty)</span>
            </label>
            <input
              type="text"
              value={vaultMgmtRole}
              onChange={(e) => setVaultMgmtRole(e.target.value)}
              placeholder="e.g. dbctl-wallex-staging-mgmt"
              className="w-full px-2 py-1.5 text-sm bg-db-surface border border-db-border rounded text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
            />
          </div>

          {/* Vault setup help */}
          <details className="mt-2">
            <summary className="text-xs text-db-accent cursor-pointer hover:underline">
              How to set up Vault Database Secret Engine
            </summary>
            <div className="mt-2 p-3 bg-db-surface rounded text-xs font-mono text-db-muted space-y-1 overflow-x-auto">
              <p className="text-db-text font-sans mb-2">Run once per cluster in Vault:</p>
              <p>vault secrets enable database</p>
              <p className="mt-2">vault write database/config/{cluster.name}-db \</p>
              <p>&nbsp;&nbsp;plugin_name=mysql-database-plugin \</p>
              <p>&nbsp;&nbsp;connection_url="{'{{username}}'}:{'{{password}}'}@tcp(HOST:PORT)/" \</p>
              <p>&nbsp;&nbsp;allowed_roles="dbctl-{cluster.name}" \</p>
              <p>&nbsp;&nbsp;username="vault-admin" password="ADMIN_PWD"</p>
              <p className="mt-2">vault write database/roles/dbctl-{cluster.name} \</p>
              <p>&nbsp;&nbsp;db_name={cluster.name}-db \</p>
              <p>&nbsp;&nbsp;creation_statements="CREATE USER '{'{{name}}'}'@'%' IDENTIFIED BY '{'{{password}}'}'; GRANT REPLICATION SLAVE, REPLICATION CLIENT, PROCESS, SELECT ON *.* TO '{'{{name}}'}'@'%';" \</p>
              <p>&nbsp;&nbsp;revocation_statements="DROP USER IF EXISTS '{'{{name}}'}'@'%';" \</p>
              <p>&nbsp;&nbsp;default_ttl=1h max_ttl=24h</p>
            </div>
          </details>
        </div>
      )}

      {/* Feedback */}
      {error && <p className="text-xs text-red-400">{error}</p>}
      {success && <p className="text-xs text-green-400">{success}</p>}
      {testResult && (
        <div className={`text-xs p-2 rounded border ${testResult.status === 'ok' ? 'border-green-600 text-green-400' : 'border-red-600 text-red-400'}`}>
          {testResult.status === 'ok'
            ? `Connected to ${testResult.node} as "${testResult.user}"`
            : `${testResult.status}: ${testResult.error}`}
        </div>
      )}

      {/* Actions */}
      <div className="flex gap-2">
        <button
          onClick={handleSave}
          disabled={saving}
          className="px-3 py-1.5 text-sm font-medium bg-db-accent text-white rounded hover:opacity-90 disabled:opacity-50"
        >
          {saving ? 'Saving…' : 'Save Credentials'}
        </button>
        <button
          onClick={handleTest}
          disabled={testing || !cluster.nodes?.length}
          title={!cluster.nodes?.length ? 'Add at least one node first' : 'Test credential resolution and MySQL connectivity'}
          className="px-3 py-1.5 text-sm font-medium bg-db-border text-db-text rounded hover:bg-opacity-80 disabled:opacity-50"
        >
          {testing ? 'Testing…' : 'Test Connection'}
        </button>
      </div>
    </div>
  );
}
