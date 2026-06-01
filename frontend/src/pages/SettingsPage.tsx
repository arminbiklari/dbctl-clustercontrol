import { useState, useEffect } from 'react';
import ClusterList from '../components/Settings/ClusterList';
import PMMSettings from '../components/Settings/PMMSettings';
import AdvisorSettings from '../components/Settings/AdvisorSettings';
import apiClient from '../api/client';
import type { AdminStatus } from '../types';

type SettingsTab = 'clusters' | 'pmm' | 'advisor';

const tabs: { id: SettingsTab; label: string }[] = [
  { id: 'clusters', label: 'Clusters' },
  { id: 'pmm', label: 'PMM' },
  { id: 'advisor', label: 'Advisor' },
];

export default function SettingsPage() {
  const [activeTab, setActiveTab] = useState<SettingsTab>('clusters');
  const [status, setStatus] = useState<AdminStatus | null>(null);

  useEffect(() => {
    apiClient.getAdminStatus().then(setStatus).catch(() => {});
  }, []);

  return (
    <div className="flex flex-col h-full">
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

      {/* Content */}
      <div className="flex-1 overflow-y-auto p-6 bg-db-bg">
        {activeTab === 'clusters' && <ClusterList />}
        {activeTab === 'pmm' && <PMMSettings />}
        {activeTab === 'advisor' && <AdvisorSettings />}
      </div>
    </div>
  );
}
