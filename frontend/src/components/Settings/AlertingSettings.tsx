import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { alertingAPI } from '../../api/endpoints';
import type { AlertContactKind } from '../../types';

const emptyForm = {
  name: '',
  kind: 'webhook' as AlertContactKind,
  secret: '',
  recipients: '',
  enabled: true,
};

export default function AlertingSettings() {
  const qc = useQueryClient();
  const [form, setForm] = useState(emptyForm);
  const [error, setError] = useState('');
  const { data: points = [], isLoading } = useQuery({
    queryKey: ['alert-contact-points'],
    queryFn: alertingAPI.contactPoints,
  });

  const save = useMutation({
    mutationFn: () => alertingAPI.createContactPoint({
      name: form.name.trim(),
      kind: form.kind,
      enabled: form.enabled,
      secret: form.kind === 'email' ? undefined : form.secret.trim(),
      config: form.kind === 'email'
        ? { recipients: form.recipients.split(',').map((s) => s.trim()).filter(Boolean) }
        : {},
    }),
    onSuccess: () => {
      setForm(emptyForm);
      setError('');
      qc.invalidateQueries({ queryKey: ['alert-contact-points'] });
    },
    onError: (e: any) => setError(e?.response?.data?.error || e.message || 'Save failed'),
  });

  const test = useMutation({
    mutationFn: (id: string) => alertingAPI.testContactPoint(id),
    onError: (e: any) => setError(e?.response?.data?.error || e.message || 'Test failed'),
  });

  const remove = useMutation({
    mutationFn: (id: string) => alertingAPI.deleteContactPoint(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['alert-contact-points'] }),
    onError: (e: any) => setError(e?.response?.data?.error || e.message || 'Delete failed'),
  });

  return (
    <div className="max-w-5xl space-y-5">
      <div>
        <h2 className="text-base font-semibold text-db-text">Alerting beta</h2>
        <p className="text-xs text-db-muted mt-1">Contact points for rule notifications and report delivery.</p>
      </div>

      {error && <div className="text-red-400 text-sm bg-red-900/20 border border-red-800 rounded px-3 py-2">{error}</div>}

      <div className="grid md:grid-cols-5 gap-3 p-4 bg-db-surface border border-db-border rounded">
        <input className="input" placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        <select className="input" value={form.kind} onChange={(e) => setForm({ ...form, kind: e.target.value as AlertContactKind })}>
          <option value="webhook">Webhook</option>
          <option value="mattermost">Mattermost</option>
          <option value="email">Email</option>
        </select>
        {form.kind === 'email' ? (
          <input className="input md:col-span-2" placeholder="Recipients, comma-separated" value={form.recipients} onChange={(e) => setForm({ ...form, recipients: e.target.value })} />
        ) : (
          <input className="input md:col-span-2" placeholder="Endpoint URL" value={form.secret} onChange={(e) => setForm({ ...form, secret: e.target.value })} />
        )}
        <button className="btn btn-primary" disabled={save.isPending || !form.name.trim()} onClick={() => save.mutate()}>
          Add contact
        </button>
      </div>

      <div className="bg-db-surface border border-db-border rounded overflow-hidden">
        <div className="grid grid-cols-5 gap-3 px-4 py-2 text-[11px] uppercase text-db-muted border-b border-db-border">
          <span>Name</span><span>Kind</span><span>Status</span><span>Secret</span><span>Actions</span>
        </div>
        {isLoading ? (
          <div className="p-4 text-sm text-db-muted">Loading...</div>
        ) : points.length === 0 ? (
          <div className="p-4 text-sm text-db-muted">No contact points.</div>
        ) : points.map((p) => (
          <div key={p.id} className="grid grid-cols-5 gap-3 px-4 py-3 text-sm border-b border-db-border last:border-b-0">
            <span className="text-db-text">{p.name}</span>
            <span className="text-db-muted">{p.kind}</span>
            <span className={p.enabled ? 'text-green-400' : 'text-db-muted'}>{p.enabled ? 'enabled' : 'disabled'}</span>
            <span className={p.secret_set || p.kind === 'email' ? 'text-green-400' : 'text-yellow-400'}>{p.secret_set || p.kind === 'email' ? 'ready' : 'missing'}</span>
            <span className="flex gap-2">
              <button className="text-xs text-blue-300 hover:text-blue-200" onClick={() => test.mutate(p.id)}>Test</button>
              <button className="text-xs text-red-300 hover:text-red-200" onClick={() => remove.mutate(p.id)}>Delete</button>
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}
