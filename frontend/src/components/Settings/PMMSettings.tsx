import { useState, useEffect, useCallback } from 'react';
import { settingsAPI } from '../../api/endpoints';
import type { PMMSettings as PMMSettingsType } from '../../types';

export default function PMMSettings() {
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [savedMsg, setSavedMsg] = useState('');
  const [testResult, setTestResult] = useState<{ ok: boolean; error?: string } | null>(null);
  const [testing, setTesting] = useState(false);

  const [enabled, setEnabled] = useState(false);
  const [address, setAddress] = useState('');
  const [username, setUsername] = useState('admin');
  const [tlsSkip, setTlsSkip] = useState(false);
  const [analyzerEnabled, setAnalyzerEnabled] = useState(false);
  const [lookbackDays, setLookbackDays] = useState(7);
  const [passwordSet, setPasswordSet] = useState(false);
  // Password is write-only: empty input means "leave unchanged" unless explicitly edited.
  const [password, setPassword] = useState('');
  const [passwordTouched, setPasswordTouched] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const s: PMMSettingsType = await settingsAPI.getPMM();
      setEnabled(s.pmm_enabled);
      setAddress(s.pmm_address);
      setUsername(s.pmm_username || 'admin');
      setTlsSkip(s.pmm_tls_skip_verify);
      setAnalyzerEnabled(s.pmm_analyzer_enabled);
      setLookbackDays(s.pmm_lookback_days || 7);
      setPasswordSet(s.pmm_password_set);
      setPassword('');
      setPasswordTouched(false);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to load PMM settings');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const passwordField = () => (passwordTouched ? password : undefined);

  const handleSave = async () => {
    setSaving(true);
    setError('');
    setSavedMsg('');
    setTestResult(null);
    try {
      const updated = await settingsAPI.updatePMM({
        pmm_enabled: enabled,
        pmm_address: address,
        pmm_username: username,
        pmm_password: passwordField(),
        pmm_tls_skip_verify: tlsSkip,
        pmm_analyzer_enabled: analyzerEnabled,
        pmm_lookback_days: lookbackDays,
      });
      setPasswordSet(updated.pmm_password_set);
      setPassword('');
      setPasswordTouched(false);
      setSavedMsg('Saved');
      setTimeout(() => setSavedMsg(''), 2000);
    } catch (e: any) {
      setError(e?.response?.data?.error || e.message || 'Failed to save PMM settings');
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setTestResult(null);
    setError('');
    try {
      const res = await settingsAPI.testPMM({
        pmm_address: address,
        pmm_username: username,
        pmm_password: passwordField(),
        pmm_tls_skip_verify: tlsSkip,
      });
      setTestResult(res);
    } catch (e: any) {
      setTestResult({ ok: false, error: e?.response?.data?.error || e.message || 'Test failed' });
    } finally {
      setTesting(false);
    }
  };

  if (loading) {
    return <div className="text-db-muted text-sm">Loading PMM settings…</div>;
  }

  return (
    <div className="max-w-2xl space-y-5">
      <div>
        <h2 className="text-base font-semibold text-db-text">PMM Integration</h2>
        <p className="text-xs text-db-muted mt-1">
          Connect a Percona Monitoring and Management server to enrich the Performance Advisor with
          host and throughput metrics. The password is encrypted at rest and never returned by the API.
        </p>
      </div>

      {error && (
        <div className="text-red-400 text-sm bg-red-900/20 border border-red-800 rounded px-3 py-2">{error}</div>
      )}

      <label className="flex items-center gap-2 text-sm text-db-text">
        <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
        Enable PMM integration
      </label>

      <div className="space-y-1">
        <label className="block text-xs text-db-muted">PMM address</label>
        <input
          type="text"
          value={address}
          onChange={(e) => setAddress(e.target.value)}
          placeholder="pmm.example.com"
          className="w-full px-3 py-2 bg-db-surface border border-db-border rounded text-db-text text-sm"
        />
      </div>

      <div className="space-y-1">
        <label className="block text-xs text-db-muted">Username</label>
        <input
          type="text"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          placeholder="admin"
          autoComplete="off"
          className="w-full px-3 py-2 bg-db-surface border border-db-border rounded text-db-text text-sm"
        />
      </div>

      <div className="space-y-1">
        <label className="block text-xs text-db-muted">
          Password {passwordSet && !passwordTouched && <span className="text-green-400">(configured — leave blank to keep)</span>}
        </label>
        <input
          type="password"
          value={password}
          onChange={(e) => {
            setPassword(e.target.value);
            setPasswordTouched(true);
          }}
          placeholder={passwordSet ? '••••••••' : 'Enter password'}
          autoComplete="new-password"
          className="w-full px-3 py-2 bg-db-surface border border-db-border rounded text-db-text text-sm"
        />
      </div>

      <label className="flex items-center gap-2 text-sm text-db-text">
        <input type="checkbox" checked={tlsSkip} onChange={(e) => setTlsSkip(e.target.checked)} />
        Skip TLS certificate verification (self-signed PMM)
      </label>

      {/* Analyzer enhancement */}
      <div className="border-t border-db-border pt-4 space-y-3">
        <div>
          <h3 className="text-sm font-semibold text-db-text">Analyzer enhancement</h3>
          <p className="text-xs text-db-muted mt-1">
            When enabled, the Performance Advisor aggregates cluster and host metrics from PMM over
            the lookback window and adds resource recommendations (buffer pool, CPU, connections, disk).
          </p>
        </div>

        <label className="flex items-center gap-2 text-sm text-db-text">
          <input
            type="checkbox"
            checked={analyzerEnabled}
            onChange={(e) => {
              setAnalyzerEnabled(e.target.checked);
              // Analyzer enhancement implies PMM is in use — keep the master switch consistent.
              if (e.target.checked) setEnabled(true);
            }}
          />
          Enable PMM enhancement for the analyzer
        </label>

        <div className="space-y-1">
          <label className="block text-xs text-db-muted">Metrics lookback window (days)</label>
          <input
            type="number"
            min={1}
            max={90}
            value={lookbackDays}
            onChange={(e) => setLookbackDays(Math.max(1, Math.min(90, Number(e.target.value) || 1)))}
            disabled={!analyzerEnabled}
            className="w-32 px-3 py-2 bg-db-surface border border-db-border rounded text-db-text text-sm disabled:opacity-50"
          />
          <p className="text-[11px] text-db-muted">
            Default 7 days. A longer window gives steadier trends but makes each analysis slower.
          </p>
        </div>
      </div>

      {testResult && (
        <div
          className={`text-sm rounded px-3 py-2 border ${
            testResult.ok
              ? 'text-green-400 bg-green-900/20 border-green-800'
              : 'text-red-400 bg-red-900/20 border-red-800'
          }`}
        >
          {testResult.ok ? '✓ Connection successful' : `✗ ${testResult.error || 'Connection failed'}`}
        </div>
      )}

      <div className="flex items-center gap-3 pt-1">
        <button
          onClick={handleSave}
          disabled={saving}
          className="px-4 py-2 bg-blue-600 hover:bg-blue-500 disabled:opacity-50 rounded text-white text-sm"
        >
          {saving ? 'Saving…' : 'Save'}
        </button>
        <button
          onClick={handleTest}
          disabled={testing || !address}
          className="px-4 py-2 bg-gray-700 hover:bg-gray-600 disabled:opacity-50 rounded text-db-text text-sm"
        >
          {testing ? 'Testing…' : 'Test connection'}
        </button>
        {savedMsg && <span className="text-green-400 text-sm">{savedMsg}</span>}
      </div>
    </div>
  );
}
