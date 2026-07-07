import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { Bell, Filter, Plus, Search, X } from 'lucide-react';
import { alertingAPI } from '../api/endpoints';
import { useAuthStore } from '../stores/auth';
import type { AlertMetricDefinition, AlertRule, AlertRuleType, AlertRuleTypeDefinition } from '../types';
import { hasRole } from '../utils/roles';

const fallbackCatalog: AlertRuleTypeDefinition[] = [
  {
    rule_type: 'metric_threshold',
    label: 'Metric threshold',
    metrics: [
      { key: 'replica_lag', label: 'Replica lag', unit: 's', description: 'Maximum latest replica lag' },
      { key: 'qps', label: 'QPS', unit: 'qps', description: 'Cluster aggregate queries per second' },
      { key: 'threads_running', label: 'Threads running', unit: 'threads', description: 'Running threads' },
      { key: 'threads_connected', label: 'Threads connected', unit: 'threads', description: 'Connected threads' },
      { key: 'health_percentage', label: 'Health percentage', unit: '%', description: 'Reachable node percentage' },
      { key: 'reachable_nodes', label: 'Reachable nodes', unit: 'nodes', description: 'Reachable node count' },
      { key: 'buffer_pool_hit_ratio', label: 'Buffer pool hit ratio', unit: '%', description: 'Worst latest InnoDB hit ratio' },
    ],
  },
  {
    rule_type: 'incident_threshold',
    label: 'Incident threshold',
    metrics: [
      { key: 'active_incidents', label: 'Active incidents', unit: 'events', description: 'Open incidents' },
      { key: 'critical_incidents', label: 'Critical incidents', unit: 'events', description: 'Open critical incidents' },
      { key: 'warning_incidents', label: 'Warning incidents', unit: 'events', description: 'Open warning incidents' },
    ],
  },
  {
    rule_type: 'query_advisor',
    label: 'Query advisor',
    metrics: [
      { key: 'slow_query_count', label: 'Slow query count', unit: 'queries', description: 'Slow digest execution count' },
      { key: 'slow_query_avg_latency_ms', label: 'Digest avg latency', unit: 'ms', description: 'Worst average performance_schema digest latency' },
      { key: 'slow_query_max_latency_ms', label: 'Digest max latency', unit: 'ms', description: 'Worst max performance_schema digest latency' },
      { key: 'no_index_query_count', label: 'No-index query count', unit: 'queries', description: 'No-index digest count' },
      { key: 'advisor_critical_count', label: 'Advisor critical findings', unit: 'findings', description: 'Critical advisor findings' },
      { key: 'advisor_warning_count', label: 'Advisor warning findings', unit: 'findings', description: 'Warning advisor findings' },
    ],
  },
  { rule_type: 'report_delivery', label: 'Report delivery', metrics: [] },
];

const operators: AlertRule['operator'][] = ['>', '>=', '<', '<=', '==', '!='];

function defaultRule(cluster: string, catalog: AlertRuleTypeDefinition[] = fallbackCatalog): AlertRule {
  const metric = catalog.find((c) => c.rule_type === 'metric_threshold')?.metrics[0]?.key ?? 'replica_lag';
  return {
    cluster_name: cluster,
    name: '',
    rule_type: 'metric_threshold',
    source: 'dbctl',
    metric_key: metric,
    operator: '>',
    threshold: 30,
    duration_seconds: 0,
    severity: 'warning',
    window_seconds: 300,
    labels: {},
    contact_point_ids: [],
    enabled: true,
    beta: true,
  };
}

function fmtDate(v?: string) {
  return v ? new Date(v).toLocaleString() : '-';
}

function typeLabel(ruleType: AlertRuleType, catalog: AlertRuleTypeDefinition[]) {
  return catalog.find((c) => c.rule_type === ruleType)?.label ?? ruleType;
}

function metricDef(rule: AlertRule, catalog: AlertRuleTypeDefinition[]): AlertMetricDefinition | undefined {
  return catalog.find((c) => c.rule_type === rule.rule_type)?.metrics.find((m) => m.key === rule.metric_key);
}

function stateForRule(rule: AlertRule, firingRuleIDs: Set<string>) {
  if (!rule.enabled) return 'disabled';
  if (rule.id && firingRuleIDs.has(rule.id)) return 'firing';
  return 'normal';
}

export default function AlertingPanel({ cluster }: { cluster: string }) {
  const qc = useQueryClient();
  const { user } = useAuthStore();
  const canManageRules = hasRole(user?.role, 'operator');
  const [tab, setTab] = useState<'rules' | 'events' | 'delivery'>('rules');
  const [builderOpen, setBuilderOpen] = useState(false);
  const [form, setForm] = useState<AlertRule>(() => defaultRule(cluster));
  const [query, setQuery] = useState('');
  const [typeFilter, setTypeFilter] = useState<'all' | AlertRuleType>('all');
  const [stateFilter, setStateFilter] = useState<'all' | 'firing' | 'normal' | 'disabled'>('all');
  const [error, setError] = useState('');

  const { data: catalogData = fallbackCatalog } = useQuery({
    queryKey: ['alert-catalog'],
    queryFn: alertingAPI.catalog,
  });
  const catalog = catalogData.length ? catalogData : fallbackCatalog;

  const { data: contacts = [] } = useQuery({
    queryKey: ['alert-contact-points'],
    queryFn: alertingAPI.ruleContactPoints,
    enabled: canManageRules,
  });
  const { data: rules = [] } = useQuery({
    queryKey: ['alert-rules', cluster],
    queryFn: () => alertingAPI.rules(cluster),
  });
  const { data: events = [] } = useQuery({
    queryKey: ['alert-events', cluster],
    queryFn: () => alertingAPI.events(cluster, false, 100),
  });
  const { data: notifications = [] } = useQuery({
    queryKey: ['alert-notifications', cluster],
    queryFn: () => alertingAPI.notifications(cluster, 100),
  });

  const firingRuleIDs = useMemo(
    () => new Set(events.filter((e) => e.status === 'firing').map((e) => e.rule_id)),
    [events]
  );
  const summary = useMemo(() => ({
    total: rules.length,
    firing: rules.filter((r) => r.id && firingRuleIDs.has(r.id)).length,
    disabled: rules.filter((r) => !r.enabled).length,
    deliveryFailures: notifications.filter((n) => n.status === 'failed').length,
  }), [rules, firingRuleIDs, notifications]);

  const visibleRules = useMemo(() => rules.filter((r) => {
    const state = stateForRule(r, firingRuleIDs);
    const text = `${r.name} ${r.rule_type} ${r.metric_key}`.toLowerCase();
    return (typeFilter === 'all' || r.rule_type === typeFilter)
      && (stateFilter === 'all' || state === stateFilter)
      && (!query.trim() || text.includes(query.toLowerCase()));
  }), [rules, firingRuleIDs, typeFilter, stateFilter, query]);

  const contactOptions = useMemo(() => contacts.filter((c) => c.enabled), [contacts]);
  const currentType = catalog.find((c) => c.rule_type === form.rule_type) ?? catalog[0];
  const currentMetric = metricDef(form, catalog);
  const canSave = form.name.trim()
    && (!form.enabled || form.contact_point_ids.length > 0)
    && (form.rule_type === 'report_delivery' || (form.metric_key && form.threshold !== undefined));

  const save = useMutation({
    mutationFn: () => form.id ? alertingAPI.updateRule(cluster, form.id, form) : alertingAPI.createRule(cluster, form),
    onSuccess: () => {
      setForm(defaultRule(cluster, catalog));
      setBuilderOpen(false);
      setError('');
      qc.invalidateQueries({ queryKey: ['alert-rules', cluster] });
    },
    onError: (e: any) => setError(e?.response?.data?.error || e.message || 'Save failed'),
  });

  const remove = useMutation({
    mutationFn: (id: string) => alertingAPI.deleteRule(cluster, id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['alert-rules', cluster] }),
    onError: (e: any) => setError(e?.response?.data?.error || e.message || 'Delete failed'),
  });

  const openNewRule = () => {
    setForm(defaultRule(cluster, catalog));
    setBuilderOpen(true);
  };

  const setRuleType = (rule_type: AlertRuleType) => {
    const nextType = catalog.find((c) => c.rule_type === rule_type);
    const firstMetric = nextType?.metrics[0]?.key ?? '';
    setForm((prev) => ({
      ...prev,
      rule_type,
      metric_key: firstMetric,
      threshold: rule_type === 'report_delivery' ? undefined : prev.threshold ?? 30,
      operator: rule_type === 'report_delivery' ? '>' : prev.operator,
    }));
  };

  const toggleContact = (id: string) => {
    setForm((prev) => ({
      ...prev,
      contact_point_ids: prev.contact_point_ids.includes(id)
        ? prev.contact_point_ids.filter((x) => x !== id)
        : [...prev.contact_point_ids, id],
    }));
  };

  const conditionPreview = form.rule_type === 'report_delivery'
    ? 'Send each generated cluster report to selected contact points.'
    : `${currentMetric?.label ?? form.metric_key} ${form.operator} ${form.threshold ?? ''}${currentMetric?.unit ? ` ${currentMetric.unit}` : ''}`;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-db-text">Alerting</h1>
          <p className="text-xs text-db-muted mt-1">Beta rules for dbctl metrics, incidents, query advisor signals, and report delivery.</p>
        </div>
        {canManageRules && (
          <button className="btn btn-primary flex items-center gap-2" onClick={openNewRule}>
            <Plus size={16} /> Create rule
          </button>
        )}
      </div>

      {error && <div className="text-red-400 text-sm bg-red-900/20 border border-red-800 rounded px-3 py-2">{error}</div>}

      <div className="grid md:grid-cols-4 gap-3">
        <SummaryCard label="Rules" value={summary.total} tone="text-db-text" />
        <SummaryCard label="Firing" value={summary.firing} tone={summary.firing > 0 ? 'text-red-400' : 'text-green-400'} />
        <SummaryCard label="Disabled" value={summary.disabled} tone="text-db-muted" />
        <SummaryCard label="Delivery failures" value={summary.deliveryFailures} tone={summary.deliveryFailures > 0 ? 'text-yellow-300' : 'text-green-400'} />
      </div>

      <div className="flex gap-2 border-b border-db-border">
        {(['rules', 'events', 'delivery'] as const).map((t) => (
          <button key={t} className={`px-3 py-2 text-sm border-b-2 ${tab === t ? 'border-blue-500 text-db-text' : 'border-transparent text-db-muted'}`} onClick={() => setTab(t)}>
            {t === 'rules' ? 'Rules' : t === 'events' ? 'Alert events' : 'Delivery history'}
          </button>
        ))}
      </div>

      {tab === 'rules' && (
        <div className="space-y-3">
          <div className="flex flex-col xl:flex-row gap-2 xl:items-center bg-db-surface border border-db-border rounded p-3">
            <div className="relative flex-1">
              <Search size={15} className="absolute left-3 top-2.5 text-db-muted" />
              <input className="input w-full pl-9" placeholder="Search rules" value={query} onChange={(e) => setQuery(e.target.value)} />
            </div>
            <div className="flex items-center gap-2">
              <Filter size={15} className="text-db-muted" />
              <select className="input min-w-48" value={typeFilter} onChange={(e) => setTypeFilter(e.target.value as 'all' | AlertRuleType)}>
                <option value="all">All rule types</option>
                {catalog.map((c) => <option key={c.rule_type} value={c.rule_type}>{c.label}</option>)}
              </select>
              <select className="input min-w-36" value={stateFilter} onChange={(e) => setStateFilter(e.target.value as typeof stateFilter)}>
                <option value="all">All states</option>
                <option value="firing">Firing</option>
                <option value="normal">Normal</option>
                <option value="disabled">Disabled</option>
              </select>
            </div>
          </div>

          <div className="bg-db-surface border border-db-border rounded overflow-hidden">
            <div className="grid grid-cols-[1.3fr_150px_1.2fr_1.2fr_100px_110px_110px_90px] gap-3 px-4 py-2 text-[11px] uppercase text-db-muted border-b border-db-border">
              <span>Name</span><span>Type</span><span>Signal</span><span>Condition</span><span>Severity</span><span>State</span><span>Contact</span><span>Actions</span>
            </div>
            {visibleRules.length === 0 ? (
              <div className="p-8 text-center text-sm text-db-muted">No alert rules match current filters.</div>
            ) : visibleRules.map((r) => {
              const state = stateForRule(r, firingRuleIDs);
              const m = metricDef(r, catalog);
              return (
                <div key={r.id} className="grid grid-cols-[1.3fr_150px_1.2fr_1.2fr_100px_110px_110px_90px] gap-3 px-4 py-3 text-sm border-b border-db-border last:border-b-0 items-center">
                  <span className="text-db-text truncate">{r.name}</span>
                  <span className="text-db-muted">{typeLabel(r.rule_type, catalog)}</span>
                  <span className="text-db-muted truncate">{m?.label || (r.metric_key || 'Report generated')}</span>
                  <span className="text-db-muted truncate">{r.rule_type === 'report_delivery' ? 'send report' : `${r.operator} ${r.threshold}${m?.unit ? ` ${m.unit}` : ''}`}</span>
                  <SeverityBadge severity={r.severity} />
                  <StateBadge state={state} />
                  <span className="text-db-muted">{r.contact_point_ids?.length ?? 0} endpoint</span>
                  <span className="flex gap-2">
                    {canManageRules && <button className="text-xs text-blue-300" onClick={() => { setForm({ ...defaultRule(cluster, catalog), ...r, labels: r.labels ?? {}, contact_point_ids: r.contact_point_ids ?? [] }); setBuilderOpen(true); }}>Edit</button>}
                    {canManageRules && r.id && <button className="text-xs text-red-300" onClick={() => remove.mutate(r.id!)}>Delete</button>}
                  </span>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {tab === 'events' && (
        <div className="bg-db-surface border border-db-border rounded overflow-hidden">
          {events.length === 0 ? <div className="p-4 text-sm text-db-muted">No alert events.</div> : events.map((e) => (
            <div key={e.id} className="grid md:grid-cols-[120px_120px_1fr_160px] gap-3 px-4 py-3 text-sm border-b border-db-border last:border-b-0">
              <StateBadge state={e.status === 'firing' ? 'firing' : 'normal'} />
              <SeverityBadge severity={e.severity} />
              <span className="text-db-text">{e.message}</span>
              <span className="text-db-muted">{fmtDate(e.last_seen_at)}</span>
            </div>
          ))}
        </div>
      )}

      {tab === 'delivery' && (
        <div className="bg-db-surface border border-db-border rounded overflow-hidden">
          {notifications.length === 0 ? <div className="p-4 text-sm text-db-muted">No delivery history.</div> : notifications.map((n) => (
            <div key={n.id} className="grid md:grid-cols-[100px_90px_1fr_160px] gap-3 px-4 py-3 text-sm border-b border-db-border last:border-b-0">
              <span className={n.status === 'sent' ? 'text-green-400' : 'text-red-400'}>{n.status}</span>
              <span className="text-db-muted">{n.attempts} attempt</span>
              <span className="text-db-muted truncate">{n.last_error || n.response || '-'}</span>
              <span className="text-db-muted">{fmtDate(n.created_at)}</span>
            </div>
          ))}
        </div>
      )}

      {builderOpen && canManageRules && (
        <div className="fixed inset-0 z-50 bg-black/50 flex justify-end">
          <div className="w-full max-w-3xl h-full bg-db-bg border-l border-db-border shadow-2xl overflow-y-auto">
            <div className="sticky top-0 bg-db-surface border-b border-db-border px-5 py-4 flex items-center justify-between">
              <div>
                <div className="text-base font-semibold text-db-text">{form.id ? 'Edit alert rule' : 'Create alert rule'}</div>
                <div className="text-xs text-db-muted">Guided builder keeps signal type and condition compatible.</div>
              </div>
              <button className="btn btn-ghost" onClick={() => setBuilderOpen(false)}><X size={16} /></button>
            </div>

            <div className="p-5 space-y-4">
              <BuilderSection title="Rule identity">
                <div className="grid md:grid-cols-[1fr_180px_140px] gap-3">
                  <Field label="Rule name">
                    <input className="input w-full" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="Replica lag above 30s" />
                  </Field>
                  <Field label="Severity">
                    <select className="input w-full" value={form.severity} onChange={(e) => setForm({ ...form, severity: e.target.value as AlertRule['severity'] })}>
                      <option value="critical">Critical</option>
                      <option value="warning">Warning</option>
                      <option value="info">Info</option>
                    </select>
                  </Field>
                  <Field label="State">
                    <label className="flex items-center gap-2 h-10 text-sm text-db-text">
                      <input type="checkbox" checked={form.enabled} onChange={(e) => setForm({ ...form, enabled: e.target.checked })} />
                      Enabled
                    </label>
                  </Field>
                </div>
              </BuilderSection>

              <BuilderSection title="Signal source">
                <div className="grid md:grid-cols-2 gap-3">
                  <Field label="Rule type">
                    <select className="input w-full" value={form.rule_type} onChange={(e) => setRuleType(e.target.value as AlertRuleType)}>
                      {catalog.map((c) => <option key={c.rule_type} value={c.rule_type}>{c.label}</option>)}
                    </select>
                  </Field>
                  <div className="rounded border border-db-border bg-db-surface/60 px-3 py-2 text-xs text-db-muted">
                    {form.rule_type === 'metric_threshold' && 'Use latest persisted dbctl cluster/node metrics.'}
                    {form.rule_type === 'incident_threshold' && 'Use active Incident Radar anomaly counts.'}
                    {form.rule_type === 'query_advisor' && 'Use digest-latency and advisor finding metrics.'}
                    {form.rule_type === 'report_delivery' && 'Send generated reports to selected endpoints.'}
                  </div>
                </div>
              </BuilderSection>

              <BuilderSection title="Condition">
                {form.rule_type === 'report_delivery' ? (
                  <div className="rounded border border-blue-900 bg-blue-900/10 px-3 py-3 text-sm text-blue-200">No threshold needed. Rule fires when dbctl generates a cluster report.</div>
                ) : (
                  <div className="grid md:grid-cols-[1fr_110px_180px] gap-3">
                    <Field label="Metric">
                      <select className="input w-full" value={form.metric_key} onChange={(e) => setForm({ ...form, metric_key: e.target.value })}>
                        {currentType.metrics.map((m) => <option key={m.key} value={m.key}>{m.label}</option>)}
                      </select>
                      {currentMetric && <div className="text-[11px] text-db-muted mt-1">{currentMetric.description}</div>}
                    </Field>
                    <Field label="Operator">
                      <select className="input w-full" value={form.operator} onChange={(e) => setForm({ ...form, operator: e.target.value as AlertRule['operator'] })}>
                        {operators.map((op) => <option key={op}>{op}</option>)}
                      </select>
                    </Field>
                    <Field label={`Threshold${currentMetric?.unit ? ` (${currentMetric.unit})` : ''}`}>
                      <input className="input w-full" type="number" value={form.threshold ?? ''} onChange={(e) => setForm({ ...form, threshold: Number(e.target.value) })} />
                    </Field>
                  </div>
                )}
              </BuilderSection>

              <BuilderSection title="Notifications">
                {contactOptions.length === 0 ? (
                  <div className="text-xs text-yellow-300">Create contact points in Settings &gt; Alerting.</div>
                ) : (
                  <div className="grid md:grid-cols-2 gap-2">
                    {contactOptions.map((c) => (
                      <label key={c.id} className="flex items-center gap-3 rounded border border-db-border bg-db-surface px-3 py-2 text-sm text-db-text">
                        <input type="checkbox" checked={form.contact_point_ids.includes(c.id)} onChange={() => toggleContact(c.id)} />
                        <span className="min-w-0">
                          <span className="block truncate">{c.name}</span>
                          <span className="block text-[11px] text-db-muted">{c.kind}</span>
                        </span>
                      </label>
                    ))}
                  </div>
                )}
                {form.enabled && form.contact_point_ids.length === 0 && <div className="text-[11px] text-yellow-300 mt-2">Enabled rules need at least one contact point.</div>}
              </BuilderSection>

              <BuilderSection title="Preview">
                <div className="flex items-start gap-3 rounded border border-db-border bg-db-surface p-3">
                  <Bell size={18} className="text-blue-300 mt-0.5" />
                  <div className="text-sm text-db-text">
                    <div>{form.name || 'Unnamed rule'}</div>
                    <div className="text-xs text-db-muted mt-1">{conditionPreview}</div>
                  </div>
                </div>
              </BuilderSection>

              <div className="flex justify-end gap-2 pt-2">
                <button className="btn btn-ghost" onClick={() => setBuilderOpen(false)}>Cancel</button>
                <button className="btn btn-primary" disabled={save.isPending || !canSave} onClick={() => save.mutate()}>
                  {form.id ? 'Save rule' : 'Create rule'}
                </button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

function SummaryCard({ label, value, tone }: { label: string; value: number; tone: string }) {
  return (
    <div className="bg-db-surface border border-db-border rounded p-4">
      <div className="text-[11px] uppercase text-db-muted">{label}</div>
      <div className={`text-2xl font-semibold mt-1 ${tone}`}>{value}</div>
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block">
      <div className="text-[11px] uppercase text-db-muted mb-1">{label}</div>
      {children}
    </label>
  );
}

function BuilderSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="border border-db-border rounded bg-db-bg p-4">
      <h3 className="text-sm font-semibold text-db-text mb-3">{title}</h3>
      {children}
    </section>
  );
}

function SeverityBadge({ severity }: { severity: AlertRule['severity'] }) {
  const cls = severity === 'critical' ? 'text-red-300 bg-red-900/20 border-red-800'
    : severity === 'warning' ? 'text-yellow-300 bg-yellow-900/20 border-yellow-800'
      : 'text-blue-300 bg-blue-900/20 border-blue-800';
  return <span className={`px-2 py-1 rounded border text-[11px] ${cls}`}>{severity}</span>;
}

function StateBadge({ state }: { state: 'firing' | 'normal' | 'disabled' }) {
  const cls = state === 'firing' ? 'text-red-300 bg-red-900/20 border-red-800'
    : state === 'normal' ? 'text-green-300 bg-green-900/20 border-green-800'
      : 'text-db-muted bg-db-border border-db-border';
  return <span className={`px-2 py-1 rounded border text-[11px] ${cls}`}>{state}</span>;
}
