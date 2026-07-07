import React, { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { advisorAPI, clustersAPI } from '@/api/endpoints';
import type { Recommendation, Severity, HostMetrics, PMMStatus } from '@/types';
import QueryAnalyzer from './QueryAnalyzer';
import AIAdvisor from './AIAdvisor';

interface PerformanceAdvisorProps {
  cluster: string;
  initialHostname?: string;
}

const severityStyles: Record<Severity, { badge: string; border: string; label: string }> = {
  critical: { badge: 'bg-red-900/40 text-red-300', border: 'border-red-700', label: 'Critical' },
  warning: { badge: 'bg-yellow-900/40 text-yellow-300', border: 'border-yellow-700', label: 'Warning' },
  info: { badge: 'bg-blue-900/40 text-blue-300', border: 'border-blue-700', label: 'Info' },
};

const categoryLabels: Record<string, string> = {
  fragmentation: 'Fragmentation',
  missing_primary_key: 'Missing Primary Key',
  redundant_index: 'Redundant Index',
  unused_index: 'Unused Index',
  write_only_index: 'Write-Only Index',
  missing_index: 'Missing Index',
  growth: 'Growth',
  slow_query: 'Slow Query',
  pmm_resource: 'Resource (PMM)',
  security_account: 'Insecure Account',
  innodb_log: 'InnoDB Log',
  workload: 'Workload',
};

// Sections group recommendation categories into the panels the user asked for.
const SECTIONS: { name: string; categories: string[] }[] = [
  { name: 'Security', categories: ['security_account'] },
  { name: 'InnoDB / Resource', categories: ['innodb_log', 'pmm_resource'] },
  { name: 'Locks', categories: ['lock_deadlock', 'lock_wait', 'lock_trx'] },
  { name: 'Indexes', categories: ['unused_index', 'write_only_index', 'redundant_index', 'missing_index'] },
  { name: 'Schema', categories: ['missing_primary_key', 'fragmentation'] },
  { name: 'Workload', categories: ['workload'] },
  { name: 'Growth', categories: ['growth'] },
  { name: 'Queries', categories: ['slow_query'] },
];

const categoryToSection: Record<string, string> = {};
for (const s of SECTIONS) for (const c of s.categories) categoryToSection[c] = s.name;

// Categories whose suggested_action is runnable SQL worth a copy button.
const sqlCategories = new Set(['redundant_index', 'unused_index', 'write_only_index', 'fragmentation', 'lock_wait', 'lock_deadlock']);

// Categories whose object is "schema.table" or "schema" — used to derive the
// database filter. Global findings (security, workload, resource, innodb) have no DB.
const schemaTableCategories = new Set([
  'missing_primary_key', 'fragmentation', 'unused_index', 'write_only_index', 'redundant_index', 'growth',
]);
const schemaOnlyCategories = new Set(['missing_index', 'slow_query']);

function recDatabase(rec: Recommendation): string | null {
  if (schemaTableCategories.has(rec.category)) return rec.object.split('.')[0] || null;
  if (schemaOnlyCategories.has(rec.category)) return rec.object || null;
  return null; // cluster-wide / global finding
}

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      onClick={() => {
        navigator.clipboard?.writeText(text).then(
          () => {
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          },
          () => {}
        );
      }}
      className="text-xs px-2 py-0.5 rounded bg-gray-700 hover:bg-gray-600 text-gray-200"
      title="Copy SQL"
    >
      {copied ? 'Copied' : 'Copy'}
    </button>
  );
}

function fmtNum(n: number | null): string {
  if (n === null || n === undefined || Number.isNaN(n)) return '—';
  if (Math.abs(n) >= 1000) return n.toLocaleString(undefined, { maximumFractionDigits: 0 });
  return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

function fmtPct(frac: number | null): string {
  if (frac === null || frac === undefined || Number.isNaN(frac)) return '—';
  return `${(frac * 100).toFixed(1)}%`;
}

function HostMetricsStrip({ m }: { m: HostMetrics }) {
  const items: { label: string; value: string }[] = [
    { label: 'QPS', value: fmtNum(m.qps) },
    { label: 'Threads running', value: fmtNum(m.threads_running) },
    { label: 'Buffer pool hit', value: fmtPct(m.buffer_pool_hit_ratio) },
    { label: 'CPU busy', value: fmtPct(m.cpu_busy) },
    { label: 'Mem used', value: fmtPct(m.mem_used) },
    { label: 'Disk I/O', value: fmtPct(m.disk_io_util) },
  ];
  return (
    <div className="flex items-center gap-4 flex-wrap">
      {items.map((it) => (
        <div key={it.label} className="flex flex-col">
          <span className="text-[10px] text-db-muted">{it.label}</span>
          <span className="text-sm font-mono text-gray-100">{it.value}</span>
        </div>
      ))}
    </div>
  );
}

// PMMPanel surfaces the PMM enrichment state so its presence/absence is explainable.
function PMMPanel({ status, metrics }: { status: PMMStatus | null; metrics: HostMetrics | null }) {
  // Hide entirely only when PMM was never opted into.
  if (!status || (!status.configured && !status.analyzer_enabled)) return null;

  const active = status.configured && status.analyzer_enabled && status.matched_series;
  const tone = active
    ? 'border-green-800 bg-green-900/20'
    : status.analyzer_enabled && !status.matched_series
      ? 'border-yellow-800 bg-yellow-900/20'
      : 'border-blue-800 bg-blue-900/20';

  return (
    <div className={`flex items-center justify-between gap-4 px-3 py-2 rounded border flex-shrink-0 ${tone}`}>
      <div className="flex items-center gap-3 min-w-0">
        <span className="text-xs uppercase tracking-wide text-db-muted flex-shrink-0">PMM</span>
        <span className="text-xs text-gray-300 truncate" title={status.note}>{status.note}</span>
      </div>
      {metrics && <HostMetricsStrip m={metrics} />}
    </div>
  );
}

function RecCard({ rec }: { rec: Recommendation }) {
  const style = severityStyles[rec.severity] ?? severityStyles.info;
  const showCopy = sqlCategories.has(rec.category) && !!rec.suggested_action;
  return (
    <div className={`bg-gray-800 rounded border ${style.border} p-3`}>
      <div className="flex items-center gap-2 mb-1">
        <span className={`text-xs px-2 py-0.5 rounded ${style.badge}`}>{style.label}</span>
        <span className="text-xs text-gray-400">{categoryLabels[rec.category] ?? rec.category}</span>
        {rec.object && <span className="text-xs font-mono text-gray-300 ml-auto">{rec.object}</span>}
      </div>
      <div className="text-sm text-gray-100">{rec.message}</div>
      {rec.suggested_action && (
        <div className="flex items-start gap-2 mt-1">
          <div className="text-xs text-gray-400 flex-1">
            <span className="text-gray-500">Action:</span>{' '}
            {showCopy ? <code className="font-mono text-gray-300">{rec.suggested_action}</code> : rec.suggested_action}
          </div>
          {showCopy && <CopyButton text={rec.suggested_action} />}
        </div>
      )}
    </div>
  );
}

type AdvisorTab = 'recommendations' | 'query-analytics' | 'ai-advisor';

export const PerformanceAdvisor: React.FC<PerformanceAdvisorProps> = ({ cluster, initialHostname }) => {
  const [activeTab, setActiveTab] = useState<AdvisorTab>('recommendations');
  const [hostname, setHostname] = useState<string>(initialHostname ?? '');
  const [dbFilter, setDbFilter] = useState<string>('');
  const [sevFilter, setSevFilter] = useState<string>('');
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());

  const { data: clusterStatus } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: () => clustersAPI.status(cluster),
    enabled: !!cluster,
  });

  const nodes = clusterStatus?.nodes || [];
  const selectedHostname = hostname || nodes[0]?.hostname || '';

  useEffect(() => {
    if (initialHostname) setHostname(initialHostname);
  }, [initialHostname]);

  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['advisor', cluster, selectedHostname],
    queryFn: () => advisorAPI.get(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
    // Advisor scans live schema — it can be slow, so don't auto-poll.
    refetchInterval: false,
  });

  const recs = data?.recommendations ?? [];
  const hostMetrics = data?.host_metrics ?? null;
  const pmmStatus = data?.pmm ?? null;

  const counts = recs.reduce(
    (acc, r) => {
      acc[r.severity] = (acc[r.severity] || 0) + 1;
      return acc;
    },
    {} as Record<Severity, number>
  );

  // Distinct databases present in the findings, for the database filter dropdown.
  const databases = useMemo(() => {
    const set = new Set<string>();
    for (const r of recs) {
      const db = recDatabase(r);
      if (db) set.add(db);
    }
    return Array.from(set).sort((a, b) => a.localeCompare(b));
  }, [recs]);

  // Apply the database + severity filters. A selected database keeps cluster-wide
  // (DB-less) findings visible since they aren't scoped to one schema.
  const filtered = useMemo(
    () =>
      recs.filter((r) => {
        if (sevFilter && r.severity !== sevFilter) return false;
        if (dbFilter) {
          const db = recDatabase(r);
          if (db !== null && db !== dbFilter) return false;
        }
        return true;
      }),
    [recs, dbFilter, sevFilter]
  );

  // Sections that are always shown even with zero findings (so users can
  // confirm the feature is active and see a healthy state).
  const alwaysShowSections = new Set(['Locks']);

  // Group filtered recs into sections, preserving SECTIONS order.
  const grouped = useMemo(() => {
    const map: Record<string, Recommendation[]> = {};
    for (const r of filtered) {
      const section = categoryToSection[r.category] ?? 'Other';
      (map[section] ||= []).push(r);
    }
    const ordered = SECTIONS.map((s) => s.name).filter(
      (n) => map[n]?.length || (data && alwaysShowSections.has(n))
    );
    if (map['Other']?.length) ordered.push('Other');
    return { map, ordered };
  }, [filtered, data]);

  const toggleSection = (name: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });

  if (!selectedHostname) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="flex flex-col h-full gap-4 p-4">
      {/* Header */}
      <div className="flex items-center justify-between flex-shrink-0">
        <div>
          <h2 className="text-xl font-bold text-gray-100">Performance Advisor</h2>
          <p className="text-xs text-db-muted mt-0.5">
            Security, schema, index, workload and query recommendations from live state, history and PMM
          </p>
        </div>
        {activeTab === 'recommendations' && (
          <div className="flex items-center gap-2">
            {(['critical', 'warning', 'info'] as Severity[]).map((s) => (
              <span key={s} className={`text-xs px-2 py-1 rounded ${severityStyles[s].badge}`}>
                {counts[s] || 0} {severityStyles[s].label}
              </span>
            ))}
            <button
              onClick={() => refetch()}
              disabled={isFetching}
              className="px-3 py-1 bg-blue-600 hover:bg-blue-500 disabled:opacity-50 rounded text-white text-sm"
            >
              {isFetching ? 'Analyzing…' : 'Analyze'}
            </button>
          </div>
        )}
      </div>

      {/* Tab bar */}
      <div className="flex items-center gap-0 border-b border-gray-700 flex-shrink-0 -mt-2">
        {([
          { key: 'recommendations', label: 'Recommendations' },
          { key: 'query-analytics', label: 'Query Analytics' },
          { key: 'ai-advisor', label: 'Smart Advisor' },
        ] as { key: AdvisorTab; label: string }[]).map(tab => (
          <button
            key={tab.key}
            onClick={() => setActiveTab(tab.key)}
            className={`px-4 py-2 text-sm border-b-2 transition-colors -mb-px ${
              activeTab === tab.key
                ? 'border-blue-500 text-blue-400'
                : 'border-transparent text-gray-400 hover:text-gray-200'
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      {activeTab === 'query-analytics' && (
        <div className="flex-1 overflow-hidden flex flex-col">
          <QueryAnalyzer
            cluster={cluster}
            hostname={selectedHostname}
            nodes={nodes}
            onHostnameChange={setHostname}
          />
        </div>
      )}

      {activeTab === 'ai-advisor' && (
        <div className="flex-1 overflow-y-auto flex flex-col">
          <AIAdvisor
            cluster={cluster}
            hostname={selectedHostname}
            nodes={nodes}
            onHostnameChange={setHostname}
          />
        </div>
      )}

      {activeTab === 'recommendations' && <>
      <PMMPanel status={pmmStatus} metrics={hostMetrics} />

      {/* Filters toolbar */}
      <div className="flex flex-wrap items-center gap-2 flex-shrink-0">
        {/* node selector — always visible */}
        {nodes.length > 0 && (
          <select
            value={selectedHostname}
            onChange={(e) => setHostname(e.target.value)}
            className="px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7"
          >
            {nodes.map((n) => (
              <option key={n.hostname} value={n.hostname}>
                {n.hostname}{n.is_master ? ' (master)' : ''}
              </option>
            ))}
          </select>
        )}

        {recs.length > 0 && <>
          {/* database selector */}
          {databases.length > 0 && (
            <select
              value={dbFilter}
              onChange={(e) => setDbFilter(e.target.value)}
              className="px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7"
            >
              <option value="">All databases</option>
              {databases.map((d) => (
                <option key={d} value={d}>{d}</option>
              ))}
            </select>
          )}

          {/* severity button group */}
          <div className="flex items-center gap-0 bg-gray-800 rounded p-0.5 h-7">
            {([
              { value: '', label: 'All' },
              { value: 'critical', label: 'Critical' },
              { value: 'warning',  label: 'Warning' },
              { value: 'info',     label: 'Info' },
            ] as { value: string; label: string }[]).map(({ value, label }) => (
              <button
                key={value || 'all'}
                onClick={() => setSevFilter(value)}
                className={`px-2.5 text-xs rounded h-full transition-colors ${
                  sevFilter === value
                    ? value === 'critical' ? 'bg-red-700 text-white'
                      : value === 'warning' ? 'bg-yellow-700 text-white'
                      : value === 'info' ? 'bg-blue-700 text-white'
                      : 'bg-blue-600 text-white'
                    : 'text-gray-400 hover:text-gray-200'
                }`}
              >
                {label}
              </button>
            ))}
          </div>

          <span className="text-xs text-gray-500 ml-auto">{filtered.length} of {recs.length} shown</span>
        </>}
      </div>

      {/* Body */}
      <div className="flex-1 overflow-y-auto">
        {isLoading && <div className="text-gray-400 text-sm p-2">Analyzing schema…</div>}
        {error && (
          <div className="text-red-400 text-sm p-2">Failed to run advisor: {String((error as Error).message)}</div>
        )}
        {data && recs.length === 0 && (
          <div className="text-green-400 text-sm p-4 bg-green-900/20 rounded border border-green-800">
            ✓ No issues found. Either everything looks healthy or there isn't enough history yet —
            let the collector run or capture snapshots to enable trend-based analysis.
          </div>
        )}
        {data && recs.length > 0 && filtered.length === 0 && (
          <div className="text-db-muted text-sm p-4">No findings match the current filters.</div>
        )}

        <div className="space-y-4">
          {grouped.ordered.map((section) => {
            const items = grouped.map[section] ?? [];
            const isCollapsed = collapsed.has(section);
            return (
              <div key={section}>
                <button
                  onClick={() => toggleSection(section)}
                  className="flex items-center gap-2 w-full text-left mb-2"
                >
                  <span className="text-xs text-db-muted">{isCollapsed ? '▸' : '▾'}</span>
                  <span className="text-sm font-semibold text-gray-200">{section}</span>
                  <span className="text-xs text-db-muted">({items.length})</span>
                </button>
                {!isCollapsed && (
                  <div className="space-y-2">
                    {items.length === 0 && alwaysShowSections.has(section) ? (
                      <div className="text-xs text-db-success bg-green-900/20 border border-green-800/40 rounded px-3 py-2">
                        ✓ No lock issues detected on this node
                      </div>
                    ) : (
                      items.map((rec, i) => (
                        <RecCard key={`${section}-${i}`} rec={rec} />
                      ))
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>
      </>}
    </div>
  );
};
