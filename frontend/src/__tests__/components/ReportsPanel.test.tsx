import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import ReportsPanel from '@/components/ReportsPanel';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  reportsAPI: {
    listCluster: vi.fn(),
    runCluster: vi.fn(),
  },
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { username: 'ops', role: 'operator', clusters: ['alpha'] },
  }),
}));

const mockEndpoints = endpoints as unknown as {
  reportsAPI: {
    listCluster: ReturnType<typeof vi.fn>;
    runCluster: ReturnType<typeof vi.fn>;
  };
};

function makeClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } },
  });
}

function renderReports() {
  return render(
    <QueryClientProvider client={makeClient()}>
      <ReportsPanel cluster="alpha" />
    </QueryClientProvider>
  );
}

function report(overrides = {}) {
  return {
    id: 7,
    cluster_name: 'alpha',
    report_type: 'monthly',
    period_start: '2026-06-05T10:00:00Z',
    period_end: '2026-07-05T10:00:00Z',
    generated_at: '2026-07-05T10:00:00Z',
    payload: {
      version: 3,
      total_nodes: 1,
      active_anomalies: 1,
      lag_incidents: 1,
      node_health: { reachable: 1, unreachable: 0, unknown: 0, nodes: [] },
      replication: { replicas: 1, lagging_replicas: 1, lagging_samples: 1, replica_details: [] },
      mysql_load: { avg_qps: 20, slow_queries: 3, slow_queries_reliable: true },
      anomalies: {
        active: 1,
        total: 1,
        details: [{
          id: 42,
          node_hostname: 'alpha-1',
          metric: 'threads_running',
          kind: 'spike',
          severity: 'warning',
          score: 8.5,
          observed: 12,
          baseline: 3,
          description: 'threads_running spike',
          started_at: '2026-07-05T09:00:00Z',
          last_seen_at: '2026-07-05T10:00:00Z',
          active: true,
        }],
      },
      scheduler: { scope: 'global', recent_runs: 2, failed_runs: 0, failures: [] },
    },
    ...overrides,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('ReportsPanel', () => {
  it('runs a cluster-scoped report from the cluster page', async () => {
    mockEndpoints.reportsAPI.listCluster.mockResolvedValue([]);
    mockEndpoints.reportsAPI.runCluster.mockResolvedValue(report({ id: 8 }));

    renderReports();

    fireEvent.click(await screen.findByRole('button', { name: /run now/i }));

    await waitFor(() => {
      expect(mockEndpoints.reportsAPI.runCluster).toHaveBeenCalledWith('alpha');
    });
  });

  it('shows anomaly evidence in report detail drawer', async () => {
    mockEndpoints.reportsAPI.listCluster.mockResolvedValue([report()]);

    renderReports();

    fireEvent.click(await screen.findByText('Report #7'));

    expect(await screen.findByText('Anomaly details')).toBeInTheDocument();
    expect(screen.getByText('threads_running spike')).toBeInTheDocument();
    expect(screen.getByText('alpha-1')).toBeInTheDocument();
  });
});
