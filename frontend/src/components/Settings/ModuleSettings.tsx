import { useCallback, useEffect, useState } from 'react';
import { settingsAPI } from '../../api/endpoints';
import apiClient from '../../api/client';
import { useCapabilitiesStore } from '../../stores/capabilities';
import type { ModuleSettings as ModuleSettingsType } from '../../types';

const MODULES: Array<{
  key: keyof ModuleSettingsType;
  label: string;
  description: string;
}> = [
  { key: 'observability', label: 'Observability', description: 'Dashboards, advisory views, QAN and anomaly surfaces.' },
  { key: 'alerting', label: 'Alerting beta', description: 'Contact points, threshold rules, report delivery and notification history.' },
  { key: 'incidents', label: 'Incidents', description: 'Incident timelines for alerts, jobs and audit events.' },
  { key: 'proxy', label: 'Proxy', description: 'ProxySQL or HAProxy inventory, health and sync workflows.' },
  { key: 'backups', label: 'Backups', description: 'Backup catalog, restore drills and PITR readiness checks.' },
  { key: 'node_lifecycle', label: 'Node lifecycle', description: 'Agent-based add, bootstrap and rejoin workflows.' },
  { key: 'agent', label: 'Agent', description: 'Remote action control plane for deploy, backup, restore and checks.' },
  { key: 'governance', label: 'Governance', description: 'Approvals, scoped API keys and access-review workflows.' },
];

const defaults: ModuleSettingsType = {
  observability: { enabled: true },
  alerting: { enabled: false, mode: 'reports' },
  incidents: { enabled: false },
  proxy: { enabled: false, kind: 'proxysql' },
  backups: { enabled: false },
  node_lifecycle: { enabled: false },
  agent: { enabled: false },
  governance: { enabled: false },
};

export default function ModuleSettings() {
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [savedMsg, setSavedMsg] = useState('');
  const [settings, setSettings] = useState<ModuleSettingsType>(defaults);
  const setCapabilities = useCapabilitiesStore((s) => s.setCapabilities);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const s = await settingsAPI.getModules();
      setSettings({ ...defaults, ...s, proxy: { ...defaults.proxy, ...s.proxy }, alerting: { ...defaults.alerting, ...s.alerting } });
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to load module settings');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const setEnabled = (key: keyof ModuleSettingsType, enabled: boolean) => {
    setSettings((prev) => ({ ...prev, [key]: { ...prev[key], enabled } }));
  };

  const handleSave = async () => {
    setSaving(true);
    setError('');
    setSavedMsg('');
    try {
      const updated = await settingsAPI.updateModules(settings);
      setSettings({ ...defaults, ...updated, proxy: { ...defaults.proxy, ...updated.proxy }, alerting: { ...defaults.alerting, ...updated.alerting } });
      const caps = await apiClient.get<{ write_mode: boolean; features?: Record<string, boolean> }>('/server/capabilities');
      setCapabilities(caps);
      setSavedMsg('Saved');
      setTimeout(() => setSavedMsg(''), 2000);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to save module settings');
    } finally {
      setSaving(false);
    }
  };

  if (loading) {
    return <div className="text-db-muted text-sm">Loading module settings...</div>;
  }

  return (
    <div className="max-w-3xl min-h-full flex flex-col gap-5">
      <div>
        <h2 className="text-base font-semibold text-db-text">Module rollout</h2>
        <p className="text-xs text-db-muted mt-1">
          Enable production-ready modules from the panel. Config file values remain bootstrap defaults; saved panel settings drive runtime capabilities.
        </p>
      </div>

      {error && (
        <div className="text-red-400 text-sm bg-red-900/20 border border-red-800 rounded px-3 py-2">{error}</div>
      )}

      <div className="grid gap-3 pb-4">
        {MODULES.map((module) => (
          <label
            key={module.key}
            className="flex items-start gap-3 px-3 py-3 rounded border border-db-border bg-db-surface cursor-pointer"
          >
            <input
              type="checkbox"
              checked={settings[module.key].enabled}
              onChange={(e) => setEnabled(module.key, e.target.checked)}
              className="mt-1"
            />
            <div className="min-w-0 flex-1">
              <div className="text-sm font-medium text-db-text">{module.label}</div>
              <div className="text-xs text-db-muted">{module.description}</div>
              {module.key === 'proxy' && (
                <div className="mt-2">
                  <label className="block text-xs text-db-muted">Proxy engine</label>
                  <select
                    value={settings.proxy.kind}
                    onChange={(e) => setSettings((prev) => ({
                      ...prev,
                      proxy: { ...prev.proxy, kind: e.target.value as ModuleSettingsType['proxy']['kind'] },
                    }))}
                    className="mt-1 px-3 py-2 bg-db-bg border border-db-border rounded text-db-text text-sm"
                  >
                    <option value="proxysql">ProxySQL</option>
                    <option value="haproxy">HAProxy</option>
                    <option value="mixed">Mixed</option>
                  </select>
                </div>
              )}
              {module.key === 'alerting' && (
                <div className="mt-2 text-[11px] text-db-muted">Mode: beta rules for dbctl metrics, incidents, query-advisor signals and report delivery.</div>
              )}
            </div>
          </label>
        ))}
      </div>

      <div className="sticky bottom-0 -mx-6 px-6 py-3 flex items-center gap-3 border-t border-db-border bg-db-bg/95 backdrop-blur">
        <button
          onClick={handleSave}
          disabled={saving}
          className="px-4 py-2 bg-blue-600 hover:bg-blue-500 disabled:opacity-50 rounded text-white text-sm"
        >
          {saving ? 'Saving...' : 'Save'}
        </button>
        {savedMsg && <span className="text-green-400 text-sm">{savedMsg}</span>}
      </div>
    </div>
  );
}
