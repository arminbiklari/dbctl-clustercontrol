import React, { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { aiAdvisorAPI } from '@/api/endpoints';
import type { AIScorePoint, AITopic, AnomalyEvent } from '@/types';
import Markdown from './ui/Markdown';

interface NodeRef {
  hostname: string;
  is_master: boolean;
}

interface AIAdvisorProps {
  cluster: string;
  hostname: string;
  nodes: NodeRef[];
  onHostnameChange: (h: string) => void;
}

const TOPICS: { value: AITopic; label: string; hint: string }[] = [
  { value: 'all', label: 'Overall', hint: 'Most impactful issues across every area' },
  { value: 'slow_query', label: 'Slow Queries', hint: 'Slow queries and missing indexes' },
  { value: 'index', label: 'Indexing', hint: 'Unused/redundant/missing indexes' },
  { value: 'security', label: 'Security', hint: 'Account hygiene and least privilege' },
  { value: 'innodb', label: 'InnoDB', hint: 'Redo log, buffer pool, write throughput' },
  { value: 'metrics', label: 'Metrics', hint: 'Host metrics, growth and locking trends' },
  { value: 'config', label: 'Config Tuning', hint: 'Are variables tuned for the actual workload?' },
];

const SUBSCORE_ORDER = ['performance', 'schema', 'security', 'config', 'capacity'];

function scoreColor(score: number): string {
  if (score >= 80) return 'text-green-400';
  if (score >= 50) return 'text-yellow-300';
  return 'text-red-400';
}

function barColor(score: number): string {
  if (score >= 80) return 'bg-green-500';
  if (score >= 50) return 'bg-yellow-500';
  return 'bg-red-500';
}

function ringColor(score: number): string {
  if (score >= 80) return 'stroke-green-500';
  if (score >= 50) return 'stroke-yellow-500';
  return 'stroke-red-500';
}

// ScoreRing renders the 0-100 score as a circular gauge.
function ScoreRing({ score }: { score: number }) {
  const r = 30;
  const c = 2 * Math.PI * r;
  return (
    <div className="relative w-20 h-20 flex-shrink-0">
      <svg viewBox="0 0 72 72" className="w-20 h-20 -rotate-90">
        <circle cx="36" cy="36" r={r} fill="none" strokeWidth="6" className="stroke-gray-700" />
        <circle
          cx="36" cy="36" r={r} fill="none" strokeWidth="6" strokeLinecap="round"
          strokeDasharray={`${(score / 100) * c} ${c}`}
          className={ringColor(score)}
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span className={`text-xl font-bold font-mono ${scoreColor(score)}`}>{score}</span>
        <span className="text-[9px] uppercase tracking-wider text-db-muted">health</span>
      </div>
    </div>
  );
}

// Sparkline shows the recent score trajectory.
function Sparkline({ points }: { points: AIScorePoint[] }) {
  if (points.length < 2) return null;
  const w = 120;
  const h = 32;
  const xs = points.map((_, i) => (i / (points.length - 1)) * (w - 4) + 2);
  const ys = points.map((p) => h - 2 - (p.score / 100) * (h - 4));
  const path = xs.map((x, i) => `${x},${ys[i]}`).join(' ');
  const last = points[points.length - 1].score;
  const first = points[0].score;
  return (
    <div className="flex flex-col items-end gap-0.5" title={`Score trend over the last ${points.length} runs`}>
      <svg width={w} height={h} className="overflow-visible">
        <polyline points={path} fill="none" strokeWidth="1.5" className={ringColor(last)} />
        <circle cx={xs[xs.length - 1]} cy={ys[ys.length - 1]} r="2.5" className={`${barColor(last)} stroke-none`} fill="currentColor" />
      </svg>
      <span className={`text-[10px] ${last < first ? 'text-red-400' : last > first ? 'text-green-400' : 'text-db-muted'}`}>
        {last < first ? '▼' : last > first ? '▲' : '—'} {Math.abs(last - first)} pts over {points.length} runs
      </span>
    </div>
  );
}

function SubscoreBars({ subscores }: { subscores: Record<string, number> }) {
  const entries = SUBSCORE_ORDER.filter((k) => k in subscores);
  if (entries.length === 0) return null;
  return (
    <div className="grid grid-cols-2 sm:grid-cols-5 gap-x-4 gap-y-2 flex-1 min-w-0">
      {entries.map((k) => (
        <div key={k} className="min-w-0">
          <div className="flex justify-between text-[10px] mb-0.5">
            <span className="uppercase tracking-wide text-db-muted truncate">{k}</span>
            <span className={`font-mono ${scoreColor(subscores[k])}`}>{subscores[k]}</span>
          </div>
          <div className="h-1.5 rounded bg-gray-700 overflow-hidden">
            <div className={`h-full rounded ${barColor(subscores[k])}`} style={{ width: `${subscores[k]}%` }} />
          </div>
        </div>
      ))}
    </div>
  );
}

// capSentences truncates s to at most max complete sentences. A '.'/'!'/'?' only
// ends a sentence when followed by whitespace/end, so decimals like "25.9" are kept
// (mirrors the backend capToSentences fix).
function capSentences(s: string, max: number): string {
  let count = 0;
  for (let i = 0; i < s.length; i++) {
    const ch = s[i];
    if (ch !== '.' && ch !== '!' && ch !== '?') continue;
    const next = s[i + 1];
    if (next && !/\s/.test(next)) continue;
    if (++count >= max) return s.slice(0, i + 1).trim();
  }
  return s;
}

// cleanRationale flattens the model rationale to a short line of plain prose. It
// strips the score/subscore preamble + per-category duplications the gauge already
// shows, removes markdown markers, then hard-caps the length so even a legacy
// full-essay row renders as a readable blurb. A compliant 2-sentence rationale
// passes through nearly untouched.
function cleanRationale(raw: string): string {
  let s = raw
    .replace(/\r\n/g, '\n')
    .replace(/\n+/g, ' ')
    .replace(/[#*_`]+/g, '')
    .replace(/\s{2,}/g, ' ')
    .trim();

  // Drop leading preamble the gauge/subscore bars already convey.
  s = s
    .replace(/^\s*overall\s+health\s+score\s*[:=]?\s*\d{1,3}\s*/i, '')
    .replace(/^\s*\(?\s*critical failure[^).]*\)?\s*/i, '')
    .replace(/^\s*subscores?\s*[:=]?\s*/i, '');
  // Remove inline per-category duplications ("Performance: 0", "Schema = 80", …).
  s = s.replace(/\b(performance|schema|security|config|capacity)\s*[:=]\s*\d{1,3}\b\s*[-–:]?\s*/gi, '');
  s = s.replace(/\s{2,}/g, ' ').replace(/^[\s,;:–-]+/, '').trim();

  const capped = capSentences(s, 2);
  if (capped.length <= 280) return capped;
  const cut = capped.slice(0, 280);
  const lastSpace = cut.lastIndexOf(' ');
  return `${(lastSpace > 0 ? cut.slice(0, lastSpace) : cut).trim()}…`;
}

// HealthScorePanel shows the latest scheduled smart score: gauge, per-category
// breakdown, a short rationale and trend. Best-effort: 404 means "not computed yet".
function HealthScorePanel({ cluster, hostname }: { cluster: string; hostname: string }) {
  const { data, isLoading, isError } = useQuery({
    queryKey: ['ai-score', cluster, hostname],
    queryFn: () => aiAdvisorAPI.getScore(cluster, hostname),
    enabled: !!cluster && !!hostname,
    retry: false,
    refetchInterval: false,
  });

  if (isLoading) return <div className="text-xs text-db-muted">Loading health score…</div>;
  if (isError || !data) {
    return (
      <div className="text-xs text-db-muted px-3 py-2 rounded border border-gray-700 bg-gray-800/40">
        No health score yet — enable the scheduled score job (ai.score_enabled) and let it run.
      </div>
    );
  }

  const hasSubscores = data.subscores && Object.keys(data.subscores).length > 0;
  const rationale = data.rationale ? cleanRationale(data.rationale) : '';
  return (
    <div className="rounded-lg border border-gray-700 bg-gray-800/60 p-4 space-y-3">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-gray-200">Health Score</h3>
        <span className="text-[10px] text-db-muted">
          {data.model} · {new Date(data.computed_at).toLocaleString()}
        </span>
      </div>

      {/* Header row: ring + subscores + sparkline */}
      <div className="flex flex-wrap items-center gap-4">
        <ScoreRing score={data.score} />
        {hasSubscores ? (
          <SubscoreBars subscores={data.subscores!} />
        ) : (
          <div className="flex-1 min-w-[8rem] text-[10px] italic text-db-muted">
            Per-category breakdown unavailable for this run.
          </div>
        )}
        {data.history && data.history.length > 1 && <Sparkline points={data.history} />}
      </div>

      {/* Rationale: short plain-prose summary. The detailed, per-area write-up
          lives in the on-demand "Analyze node" advice above, not here. */}
      {rationale && (
        <p className="rounded border border-gray-700/60 bg-gray-900/40 px-3 py-2 text-xs leading-relaxed text-gray-300">
          {rationale}
        </p>
      )}
    </div>
  );
}

// ── Incident Radar ────────────────────────────────────────────────────────────

const SEV_DOT: Record<string, string> = {
  critical: 'bg-red-500',
  warning: 'bg-yellow-400',
  info: 'bg-blue-400',
};

const KIND_LABEL: Record<string, string> = {
  spike: 'Spike',
  drop: 'Drop',
  trend: 'Trend',
  saturation: 'Saturation',
  flap: 'Flapping',
};

function fmtNum(n?: number): string {
  if (n == null) return '—';
  if (Math.abs(n) >= 1000) return n.toLocaleString(undefined, { maximumFractionDigits: 0 });
  if (Math.abs(n) >= 1) return n.toLocaleString(undefined, { maximumFractionDigits: 2 });
  return n.toPrecision(2);
}

function AnomalyRow({ a }: { a: AnomalyEvent }) {
  return (
    <div className="flex items-start gap-2.5 px-3 py-2 rounded border border-gray-700 bg-gray-800/50">
      <span className={`mt-1.5 h-2 w-2 rounded-full flex-shrink-0 ${SEV_DOT[a.severity] ?? 'bg-gray-500'}`} />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-baseline gap-x-2">
          <span className="text-sm font-medium text-gray-100">{a.metric}</span>
          <span className="text-[10px] uppercase tracking-wide text-db-muted">{KIND_LABEL[a.kind] ?? a.kind}</span>
          {a.observed != null && a.baseline != null && (
            <span className="text-xs text-db-muted font-mono">
              {fmtNum(a.observed)}{a.unit ? ` ${a.unit}` : ''} vs ~{fmtNum(a.baseline)}
            </span>
          )}
        </div>
        <div className="text-xs text-gray-300 mt-0.5">{a.description}</div>
      </div>
    </div>
  );
}

// IncidentRadar shows active anomalies + the AI incident assessment (when present).
function IncidentRadar({ cluster, hostname }: { cluster: string; hostname: string }) {
  const { data, isLoading } = useQuery({
    queryKey: ['anomalies', cluster, hostname],
    queryFn: () => aiAdvisorAPI.getAnomalies(cluster, hostname),
    enabled: !!cluster && !!hostname,
    retry: false,
    refetchInterval: 60_000,
  });

  const anomalies = data?.anomalies ?? [];
  // The assessment is shared across a node's active events; take the first non-empty.
  const assessed = anomalies.find((a) => a.assessment);

  if (isLoading) return <div className="text-xs text-db-muted">Loading incident radar…</div>;

  if (anomalies.length === 0) {
    return (
      <div className="rounded-lg border border-gray-700 bg-gray-800/40 px-4 py-3">
        <div className="flex items-center gap-2 text-sm text-green-400">
          <span className="h-2 w-2 rounded-full bg-green-500" />
          Incident Radar: node within its learned baseline
        </div>
        <p className="text-xs text-db-muted mt-1">
          No anomalies detected. dbctl watches qps, threads, replication lag, connection saturation,
          buffer-pool hit ratio, deadlocks and reachability against this node's own history.
        </p>
      </div>
    );
  }

  return (
    <div className="rounded-lg border border-gray-700 bg-gray-800/60 p-4">
      <div className="flex items-center justify-between mb-2">
        <h3 className="text-sm font-semibold text-gray-100 flex items-center gap-2">
          <span className="h-2 w-2 rounded-full bg-red-500 animate-pulse" />
          Incident Radar
        </h3>
        <span className="text-[10px] text-db-muted">{anomalies.length} active anomal{anomalies.length === 1 ? 'y' : 'ies'}</span>
      </div>

      {assessed?.assessment && (
        <div className="mb-3 rounded border border-purple-700/50 bg-purple-900/15 p-3">
          <div className="text-[10px] uppercase tracking-wide text-purple-300 mb-1">
            AI incident assessment{assessed.assessment_model ? ` · ${assessed.assessment_model}` : ''}
          </div>
          <Markdown text={assessed.assessment} />
        </div>
      )}

      <div className="space-y-1.5">
        {anomalies.map((a, i) => (
          <AnomalyRow key={`${a.metric}-${a.kind}-${i}`} a={a} />
        ))}
      </div>
    </div>
  );
}

// ── Error helpers ─────────────────────────────────────────────────────────────

function axiosStatus(err: unknown): number {
  return (err as any)?.response?.status ?? 0;
}
function axiosMessage(err: unknown): string {
  return (err as any)?.response?.data?.error || (err as any)?.message || String(err);
}

function isRateLimited(status: number, msg: string): boolean {
  return status === 429 || /rate limit|too many requests|exhausted/i.test(msg);
}

function adviceErrorTitle(err: unknown): string {
  const status = axiosStatus(err);
  const msg = axiosMessage(err);
  if (status === 504 || msg.includes('timed out') || msg.includes('timeout')) return 'Model timed out';
  if (isRateLimited(status, msg)) return 'Rate limited';
  if (status === 503) return 'AI advisor not configured';
  if (status === 502) return 'AI advisor request failed';
  return 'Smart analysis failed';
}

function adviceErrorDetail(err: unknown): string {
  const status = axiosStatus(err);
  const msg = axiosMessage(err);
  if (status === 504 || msg.includes('timed out') || msg.includes('timeout')) {
    return 'The model took too long to respond. Raise ai.timeout in config.yaml (e.g. timeout: 180s) or switch to a faster model.';
  }
  if (isRateLimited(status, msg)) {
    return 'All model API keys at the gateway are exhausted. Wait for the rate limit to reset or add more keys — dbctl does not auto-retry to avoid making it worse.';
  }
  // Show the server's error message for other failures.
  return msg;
}

export const AIAdvisor: React.FC<AIAdvisorProps> = ({ cluster, hostname, nodes, onHostnameChange }) => {
  const [topic, setTopic] = useState<AITopic>('all');

  const advice = useMutation({
    mutationFn: (t: AITopic) => aiAdvisorAPI.getAdvice(cluster, hostname, t),
  });

  if (!hostname) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="flex flex-col gap-4">
      <IncidentRadar cluster={cluster} hostname={hostname} />

      {/* Controls */}
      <div className="flex flex-wrap items-center gap-2 flex-shrink-0">
        {nodes.length > 0 && (
          <select
            value={hostname}
            onChange={(e) => onHostnameChange(e.target.value)}
            className="px-2.5 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs h-7"
          >
            {nodes.map((n) => (
              <option key={n.hostname} value={n.hostname}>
                {n.hostname}{n.is_master ? ' (master)' : ''}
              </option>
            ))}
          </select>
        )}

        <div className="flex flex-wrap gap-1" role="tablist" aria-label="Advice topic">
          {TOPICS.map((t) => (
            <button
              key={t.value}
              title={t.hint}
              onClick={() => setTopic(t.value)}
              className={`px-2.5 py-1 rounded-full text-xs h-7 border transition-colors ${
                topic === t.value
                  ? 'bg-purple-600/30 border-purple-500 text-purple-200'
                  : 'bg-gray-800 border-gray-700 text-gray-400 hover:border-gray-500 hover:text-gray-200'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        <button
          onClick={() => advice.mutate(topic)}
          disabled={advice.isPending}
          className="px-4 py-1 bg-purple-600 hover:bg-purple-500 disabled:opacity-50 rounded-md text-white text-sm font-medium h-7 ml-auto shadow-sm flex items-center gap-1.5"
        >
          {advice.isPending ? (
            <>
              <span className="h-2 w-2 rounded-full bg-white/80 animate-pulse" />
              Analyzing…
            </>
          ) : (
            <>✨ Analyze node</>
          )}
        </button>
      </div>

      {/* Advice body — natural height, no constrained scroll box */}
      <div>
        {advice.isError && (
          <div className="text-red-400 text-sm p-3 bg-red-900/20 rounded border border-red-800 space-y-1">
            <div className="font-medium">{adviceErrorTitle(advice.error)}</div>
            <div className="text-red-300/80 text-xs">{adviceErrorDetail(advice.error)}</div>
          </div>
        )}
        {!advice.data && !advice.isPending && !advice.isError && (
          <div className="text-db-muted text-sm p-6 rounded-lg border border-dashed border-gray-700 text-center">
            <p className="text-gray-300 mb-1">Pick a topic and analyze this node.</p>
            <p>
              The Smart Advisor correlates rule-based findings, slow queries, server configuration,
              host metrics and 7-day growth trends to predict issues before they hit. Credentials and
              account identities are redacted locally and never leave the box.
            </p>
          </div>
        )}
        {advice.isPending && (
          <div className="text-db-muted text-sm p-6 rounded-lg border border-dashed border-gray-700 text-center animate-pulse">
            Gathering evidence and asking {''}the model — this usually takes 10–30 seconds…
          </div>
        )}
        {advice.data && (
          <div className="rounded-lg border border-gray-700 bg-gray-800/60">
            <div className="flex flex-wrap items-center gap-2 px-4 py-2 border-b border-gray-700 text-xs text-db-muted">
              <span className="font-medium text-gray-300">
                {TOPICS.find((t) => t.value === advice.data.topic)?.label ?? advice.data.topic}
              </span>
              <span className="ml-auto">{advice.data.model}</span>
              <span>· {advice.data.tokens_used} tokens</span>
              <span
                className="px-1.5 py-0.5 rounded bg-gray-700 text-gray-300"
                title={`Redaction firewall masked ${advice.data.redacted_count} item(s): ${advice.data.redacted_kinds.join(', ') || 'none'}`}
              >
                🛡 {advice.data.redacted_count} redacted
              </span>
            </div>
            <div className="p-4">
              <Markdown text={advice.data.advice} />
            </div>
          </div>
        )}
      </div>

      {/* Scheduled health score — reference, kept below the on-demand workflow. */}
      <HealthScorePanel cluster={cluster} hostname={hostname} />
    </div>
  );
};

export default AIAdvisor;
