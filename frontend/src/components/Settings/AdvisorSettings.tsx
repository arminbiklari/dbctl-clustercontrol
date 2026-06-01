import { useState, useEffect, useCallback } from 'react';
import { settingsAPI } from '../../api/endpoints';

// The advisor analyzers that can be toggled. Each key matches a recommendation
// `category` emitted by the backend; disabling it stops that check from running.
interface AnalyzerDef {
  key: string;
  label: string;
  description: string;
  group: string;
}

const ANALYZERS: AnalyzerDef[] = [
  { key: 'security_account', label: 'Insecure accounts', description: "Accounts with no password or reachable from any host ('%').", group: 'Security' },
  { key: 'innodb_log', label: 'InnoDB log sizing', description: 'Flags a redo log too small for the write rate (frequent checkpoints).', group: 'InnoDB / Resource' },
  { key: 'pmm_resource', label: 'PMM resource pressure', description: 'Buffer pool, CPU, memory, connections, disk and I/O from PMM history.', group: 'InnoDB / Resource' },
  { key: 'unused_index', label: 'Unused indexes', description: 'Secondary indexes with no recorded reads — drop candidates.', group: 'Indexes' },
  { key: 'write_only_index', label: 'Write-only indexes', description: 'Indexes maintained on writes but never read.', group: 'Indexes' },
  { key: 'redundant_index', label: 'Redundant indexes', description: 'Indexes fully covered by another index.', group: 'Indexes' },
  { key: 'missing_index', label: 'Missing indexes', description: 'Slow queries running without a usable index (full scans).', group: 'Indexes' },
  { key: 'missing_primary_key', label: 'Missing primary keys', description: 'Tables without a PRIMARY KEY.', group: 'Schema' },
  { key: 'fragmentation', label: 'Fragmentation', description: 'Tables with significant reclaimable free space.', group: 'Schema' },
  { key: 'workload', label: 'Workload profile', description: 'Read-/write-heavy classification and hottest tables.', group: 'Workload' },
  { key: 'growth', label: 'Table growth', description: 'Tables growing fast over the retained history window.', group: 'Growth' },
  { key: 'slow_query', label: 'Slow queries', description: 'Worst recent query digests by average latency.', group: 'Queries' },
];

export default function AdvisorSettings() {
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [savedMsg, setSavedMsg] = useState('');
  // disabled holds the set of analyzer keys that are switched off.
  const [disabled, setDisabled] = useState<Set<string>>(new Set());

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const s = await settingsAPI.getAdvisor();
      setDisabled(new Set(s.analyzer_disabled || []));
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to load advisor settings');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const toggle = (key: string) => {
    setDisabled((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  const handleSave = async () => {
    setSaving(true);
    setError('');
    setSavedMsg('');
    try {
      const updated = await settingsAPI.updateAdvisor({ analyzer_disabled: Array.from(disabled) });
      setDisabled(new Set(updated.analyzer_disabled || []));
      setSavedMsg('Saved');
      setTimeout(() => setSavedMsg(''), 2000);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to save advisor settings');
    } finally {
      setSaving(false);
    }
  };

  if (loading) {
    return <div className="text-db-muted text-sm">Loading advisor settings…</div>;
  }

  // Group analyzers for display, preserving first-seen group order.
  const groups: string[] = [];
  for (const a of ANALYZERS) if (!groups.includes(a.group)) groups.push(a.group);

  return (
    <div className="max-w-2xl space-y-5">
      <div>
        <h2 className="text-base font-semibold text-db-text">Advisor analyzers</h2>
        <p className="text-xs text-db-muted mt-1">
          Enable or disable individual Performance Advisor checks. Disabled analyzers are skipped
          entirely — useful to cut noise or speed up analysis on large schemas.
        </p>
      </div>

      {error && (
        <div className="text-red-400 text-sm bg-red-900/20 border border-red-800 rounded px-3 py-2">{error}</div>
      )}

      <div className="space-y-4">
        {groups.map((group) => (
          <div key={group} className="space-y-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-db-muted">{group}</h3>
            <div className="space-y-2">
              {ANALYZERS.filter((a) => a.group === group).map((a) => {
                const enabled = !disabled.has(a.key);
                return (
                  <label
                    key={a.key}
                    className="flex items-start gap-3 px-3 py-2 rounded border border-db-border bg-db-surface cursor-pointer"
                  >
                    <input
                      type="checkbox"
                      checked={enabled}
                      onChange={() => toggle(a.key)}
                      className="mt-0.5"
                    />
                    <div className="min-w-0">
                      <div className="text-sm text-db-text">{a.label}</div>
                      <div className="text-xs text-db-muted">{a.description}</div>
                    </div>
                  </label>
                );
              })}
            </div>
          </div>
        ))}
      </div>

      <div className="flex items-center gap-3 pt-1">
        <button
          onClick={handleSave}
          disabled={saving}
          className="px-4 py-2 bg-blue-600 hover:bg-blue-500 disabled:opacity-50 rounded text-white text-sm"
        >
          {saving ? 'Saving…' : 'Save'}
        </button>
        {savedMsg && <span className="text-green-400 text-sm">{savedMsg}</span>}
      </div>
    </div>
  );
}
