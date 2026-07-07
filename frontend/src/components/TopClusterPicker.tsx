import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown, Search } from 'lucide-react';
import { clustersAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import { useClusterStore } from '@/stores/cluster';
import type { ClusterConfig } from '@/types';

interface Props {
  allowedSections: string[];
}

const RECENT_KEY = 'recentClusters';
const MAX_RECENT = 5;

function readRecent(): string[] {
  try {
    const raw = localStorage.getItem(RECENT_KEY);
    const parsed = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : [];
  } catch {
    return [];
  }
}

function writeRecent(cluster: string) {
  const next = [cluster, ...readRecent().filter((c) => c !== cluster)].slice(0, MAX_RECENT);
  localStorage.setItem(RECENT_KEY, JSON.stringify(next));
}

function clusterMeta(c?: ClusterConfig) {
  if (!c) return '';
  const nodes = `${c.node_count} node${c.node_count === 1 ? '' : 's'}`;
  const creds = c.cred_backend === 'vault_db_engine' ? 'Vault creds' : 'Stored creds';
  return `${nodes} · ${creds}`;
}

function routeForCluster(pathname: string, search: string, target: string, allowedSections: string[]) {
  const parts = pathname.split('/').filter(Boolean);
  if (parts.length >= 2) {
    const section = parts[1];
    if (allowedSections.includes(section)) {
      return `/${[target, ...parts.slice(1)].join('/')}${search}`;
    }
  }
  return `/${target}/dashboard`;
}

export default function TopClusterPicker({ allowedSections }: Props) {
  const navigate = useNavigate();
  const location = useLocation();
  const { user } = useAuthStore();
  const { selectedCluster, setSelectedCluster } = useClusterStore();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [highlighted, setHighlighted] = useState(0);
  const rootRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const { data: clusters = [], isLoading } = useQuery({
    queryKey: ['clusters'],
    queryFn: async () => clustersAPI.list(),
  });

  const accessibleClusters = useMemo(() => {
    if (!user) return [];
    if (user.clusters.includes('*')) return clusters;
    return clusters.filter((c) => user.clusters.includes(c.name));
  }, [clusters, user]);

  const routeCluster = location.pathname.split('/').filter(Boolean)[0] ?? null;
  const activeClusterName = accessibleClusters.some((c) => c.name === routeCluster)
    ? routeCluster
    : selectedCluster;
  const selected = accessibleClusters.find((c) => c.name === activeClusterName);

  const results = useMemo(() => {
    const q = query.trim().toLowerCase();
    const recent = readRecent();
    const rank = (c: ClusterConfig) => {
      if (c.name === activeClusterName) return -20;
      const recentIdx = recent.indexOf(c.name);
      return recentIdx >= 0 ? recentIdx - 10 : 0;
    };
    return accessibleClusters
      .filter((c) => {
        if (!q) return true;
        return [
          c.name,
          c.instance_name ?? '',
          c.cred_backend ?? '',
          String(c.node_count),
        ].some((v) => v.toLowerCase().includes(q));
      })
      .sort((a, b) => {
        const ar = rank(a);
        const br = rank(b);
        if (ar !== br) return ar - br;
        return a.name.localeCompare(b.name);
      });
  }, [accessibleClusters, query, activeClusterName]);

  useEffect(() => {
    if (isLoading) return;
    if (selectedCluster && !accessibleClusters.some((c) => c.name === selectedCluster)) {
      setSelectedCluster(null);
    }
  }, [accessibleClusters, isLoading, selectedCluster, setSelectedCluster]);

  useEffect(() => {
    if (!open) return;
    const onDown = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [open]);

  useEffect(() => {
    const onKey = (event: globalThis.KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      const editing = target?.tagName === 'INPUT' || target?.tagName === 'TEXTAREA' || target?.isContentEditable;
      if (!editing && event.key === '/') {
        event.preventDefault();
        setOpen(true);
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    if (!open) return;
    setHighlighted(0);
    window.setTimeout(() => inputRef.current?.focus(), 0);
  }, [open, query]);

  const selectCluster = (cluster: ClusterConfig) => {
    setSelectedCluster(cluster.name);
    writeRecent(cluster.name);
    setOpen(false);
    setQuery('');
    navigate(routeForCluster(location.pathname, location.search, cluster.name, allowedSections));
  };

  const onKeyDown = (event: KeyboardEvent) => {
    if (!open && (event.key === '/' || event.key === 'Enter' || event.key === 'ArrowDown')) {
      event.preventDefault();
      setOpen(true);
      return;
    }
    if (!open) return;
    if (event.key === 'Escape') {
      setOpen(false);
      return;
    }
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      setHighlighted((v) => Math.min(v + 1, Math.max(results.length - 1, 0)));
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      setHighlighted((v) => Math.max(v - 1, 0));
      return;
    }
    if (event.key === 'Enter' && results[highlighted]) {
      event.preventDefault();
      selectCluster(results[highlighted]);
    }
  };

  return (
    <div ref={rootRef} className="relative w-[220px]" onKeyDown={onKeyDown}>
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="w-full h-9 flex items-center gap-2 px-2.5 rounded border border-db-border bg-db-bg hover:border-db-accent text-left"
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        <div className="min-w-0 flex-1">
          <div className="text-[9px] uppercase tracking-wide text-db-muted leading-none">Cluster</div>
          <div className="text-xs font-semibold text-db-text truncate leading-5">
            {selected?.name ?? activeClusterName ?? 'Select cluster'}
          </div>
        </div>
        <ChevronDown size={14} className="text-db-muted flex-shrink-0" />
      </button>

      {open && (
        <div className="absolute left-0 right-0 top-full mt-2 z-50 rounded border border-db-border bg-db-surface shadow-xl">
          <div className="p-2 border-b border-db-border">
            <div className="relative">
              <Search size={15} className="absolute left-3 top-2.5 text-db-muted" />
              <input
                ref={inputRef}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search clusters..."
                className="w-full pl-9 pr-3 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted text-sm focus:outline-none focus:border-db-accent"
              />
            </div>
            <div className="mt-2 text-[11px] text-db-muted">
              {results.length} of {accessibleClusters.length} clusters
            </div>
          </div>

          <div role="listbox" className="max-h-[420px] overflow-y-auto p-1">
            {results.map((cluster, idx) => (
              <button
                key={cluster.name}
                type="button"
                role="option"
                aria-selected={cluster.name === activeClusterName}
                onMouseEnter={() => setHighlighted(idx)}
                onClick={() => selectCluster(cluster)}
                className={`w-full text-left px-3 py-2 rounded text-sm ${
                  idx === highlighted
                    ? 'bg-db-border'
                    : cluster.name === activeClusterName
                      ? 'bg-db-accent/15 text-db-accent'
                      : 'hover:bg-db-border'
                }`}
              >
                <div className="flex items-center gap-2">
                  <span className="font-medium truncate flex-1">{cluster.name}</span>
                  {cluster.name === activeClusterName && <span className="text-[10px] text-db-accent">selected</span>}
                </div>
                <div className="text-[11px] text-db-muted truncate mt-0.5">{clusterMeta(cluster)}</div>
              </button>
            ))}
            {!isLoading && results.length === 0 && (
              <div className="px-3 py-8 text-center text-xs text-db-muted">No clusters match your search</div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
