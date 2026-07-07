import { useState, useEffect } from 'react';
import ClusterList from '../components/Settings/ClusterList';
import PMMSettings from '../components/Settings/PMMSettings';
import AdvisorSettings from '../components/Settings/AdvisorSettings';
import ModuleSettings from '../components/Settings/ModuleSettings';
import AlertingSettings from '../components/Settings/AlertingSettings';
import { AccountManagement } from '../components/AccountManagement';
import { TeamsAdmin } from '../components/TeamsAdmin';
import apiClient from '../api/client';
import type { AdminStatus } from '../types';

type SettingsTab = 'clusters' | 'accounts' | 'teams' | 'modules' | 'pmm' | 'advisor' | 'alerting';

const tabs: { id: SettingsTab; label: string }[] = [
  { id: 'clusters', label: 'Clusters' },
  { id: 'accounts', label: 'Accounts' },
  { id: 'teams', label: 'Teams' },
  { id: 'modules', label: 'Modules' },
  { id: 'pmm', label: 'PMM' },
  { id: 'advisor', label: 'Advisor' },
  { id: 'alerting', label: 'Alerting' },
];

export default function SettingsPage() {
  const [activeTab, setActiveTab] = useState<SettingsTab>('clusters');
  const [status, setStatus] = useState<AdminStatus | null>(null);

  useEffect(() => {
    apiClient.getAdminStatus().then(setStatus).catch(() => {});
  }, []);

  return (
    <div className="flex flex-col h-full min-h-0">
      {/* Page header */}
      <div className="p-4 border-b border-db-border bg-db-surface flex items-center justify-between">
        <h1 className="text-lg font-semibold text-db-text">Settings</h1>
        {status && (
          <div className="flex items-center gap-3 text-xs text-db-muted">
            <span className={status.db === 'ok' ? 'text-green-400' : 'text-red-400'}>
              DB: {status.db}
            </span>
            <span className={status.vault === 'ok' ? 'text-green-400' : status.vault === 'disabled' ? 'text-db-muted' : 'text-red-400'}>
              Vault: {status.vault}
            </span>
          </div>
        )}
      </div>

      {/* Tabs */}
      <div className="flex gap-1 px-4 pt-3 border-b border-db-border bg-db-surface">
        {tabs.map((t) => (
          <button
            key={t.id}
            onClick={() => setActiveTab(t.id)}
            className={`px-4 py-2 text-sm rounded-t border-b-2 ${
              activeTab === t.id
                ? 'border-blue-500 text-db-text'
                : 'border-transparent text-db-muted hover:text-db-text'
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {/* Content. Teams renders its own full-height two-pane layout, so it gets
          no padding/scroll wrapper; the rest scroll inside a padded container. */}
      {activeTab === 'teams' ? (
        <div className="flex-1 min-h-0 bg-db-bg">
          <TeamsAdmin />
        </div>
      ) : (
        <div className="flex-1 min-h-0 overflow-y-auto bg-db-bg">
          {activeTab === 'clusters' && <div className="p-6"><ClusterList /></div>}
          {activeTab === 'accounts' && <AccountManagement />}
          {activeTab === 'modules' && <div className="min-h-full p-6 pb-0"><ModuleSettings /></div>}
          {activeTab === 'pmm' && <div className="p-6"><PMMSettings /></div>}
          {activeTab === 'advisor' && <div className="p-6"><AdvisorSettings /></div>}
          {activeTab === 'alerting' && <div className="p-6"><AlertingSettings /></div>}
        </div>
      )}
    </div>
  );
}
