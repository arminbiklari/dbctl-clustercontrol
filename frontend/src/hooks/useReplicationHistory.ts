import { useState, useEffect, useRef } from 'react';
import { clustersAPI } from '@/api/endpoints';

export interface LagPoint {
  time: Date;
  /** lag per replica hostname (key = hostname, value = seconds) */
  lags: Record<string, number>;
}

/**
 * Accumulates per-replica replication lag snapshots over time.
 * Keeps the last `maxPoints` samples (default 40, every 15s = ~10 minutes of history).
 * Starts collecting immediately on mount so the chart fills in as the user watches.
 */
export function useReplicationHistory(
  cluster: string,
  intervalMs = 15_000,
  maxPoints = 40,
) {
  const [history, setHistory] = useState<LagPoint[]>([]);
  const clusterRef = useRef(cluster);
  clusterRef.current = cluster;

  useEffect(() => {
    setHistory([]); // reset when cluster changes

    const tick = async () => {
      try {
        const m = await clustersAPI.metrics(clusterRef.current);
        const lags: Record<string, number> = {};
        (m.replica_lag ?? []).forEach(r => {
          lags[r.hostname] = r.lag_seconds;
        });
        if (Object.keys(lags).length === 0) return; // standalone or no replicas

        setHistory(prev => {
          const next = [...prev, { time: new Date(), lags }];
          return next.length > maxPoints ? next.slice(next.length - maxPoints) : next;
        });
      } catch {
        // silently ignore — chart just won't update
      }
    };

    tick(); // immediate first sample
    const id = setInterval(tick, intervalMs);
    return () => clearInterval(id);
  }, [cluster, intervalMs, maxPoints]);

  return history;
}
