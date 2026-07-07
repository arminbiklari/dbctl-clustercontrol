import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@mui/material';
import React from 'react';
import { dbctlTheme } from '@/theme';
import InsightDashboard from '@/components/InsightDashboard';
import * as endpoints from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';

vi.mock('@/api/endpoints', () => ({
  insightsAPI: {
    overview: vi.fn(),
    metricsTimeseries: vi.fn(),
    slowQueries: vi.fn(),
    jobs: vi.fn(),
    growth: vi.fn(),
    auth: vi.fn(),
  },
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: vi.fn((selector) => selector({ user: { username: 'admin', role: 'admin', clusters: ['*'] } })),
}));

vi.mock('recharts', () => ({
  ResponsiveContainer: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Area: () => null,
  AreaChart: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Bar: () => null,
  BarChart: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  CartesianGrid: () => null,
  Cell: () => null,
  Legend: () => null,
  Line: () => null,
  LineChart: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Pie: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  PieChart: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Tooltip: () => null,
  XAxis: () => null,
  YAxis: () => null,
}));

type MockAuthSnapshot = {
  user: { username: string; role: 'admin' | 'viewer'; clusters: string[] };
};

function mockAuth(snapshot: MockAuthSnapshot) {
  vi.mocked(useAuthStore).mockImplementation((selector: unknown) => {
    if (typeof selector === 'function') {
      return (selector as (state: MockAuthSnapshot) => unknown)(snapshot) as never;
    }
    return snapshot as never;
  });
}

function renderInsight() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <MemoryRouter initialEntries={['/alpha/insights']}>
      <ThemeProvider theme={dbctlTheme}>
        <QueryClientProvider client={queryClient}>
          <InsightDashboard cluster="alpha" />
        </QueryClientProvider>
      </ThemeProvider>
    </MemoryRouter>
  );
}

describe('InsightDashboard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockAuth({ user: { username: 'admin', role: 'admin', clusters: ['*'] } });
    vi.mocked(endpoints.insightsAPI.overview).mockResolvedValue({
      cluster_name: 'alpha',
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      health: {
        total_nodes: 2,
        reachable_nodes: 2,
        health_percentage: 100,
        max_replica_lag: 1,
        active_incidents: 0,
        critical_incidents: 0,
      },
    });
    vi.mocked(endpoints.insightsAPI.metricsTimeseries).mockResolvedValue({
      cluster_name: 'alpha',
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      bucket_sec: 300,
      series: [{
        node_hostname: 'db-1',
        points: [{
          ts: new Date().toISOString(),
          qps: 120,
          threads_connected: 20,
          threads_running: 4,
          slow_queries: 2,
          slow_queries_delta: 1,
          replica_lag: 1,
          buffer_pool_hit_ratio: 99.2,
          rows_read: 1000,
          rows_read_delta: 25,
          rows_inserted_delta: 3,
          rows_updated_delta: 2,
          rows_deleted_delta: 1,
          deadlocks: 0,
          deadlocks_delta: 0,
        }],
      }],
    });
    vi.mocked(endpoints.insightsAPI.slowQueries).mockResolvedValue({
      cluster_name: 'alpha',
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      queries: [{
        cluster_name: 'alpha',
        node_hostname: 'db-1',
        snapshot_at: new Date().toISOString(),
        digest: 'abc',
        schema_name: 'app',
        query_sample: 'select * from orders',
        exec_count: 10,
        avg_latency_ms: 120,
        max_latency_ms: 400,
      }],
    });
    vi.mocked(endpoints.insightsAPI.jobs).mockResolvedValue({
      cluster_name: 'alpha',
      latest_jobs: [],
      scheduled_runs: [],
      failed_jobs: 0,
      failed_runs: 0,
    });
    vi.mocked(endpoints.insightsAPI.growth).mockResolvedValue({
      cluster_name: 'alpha',
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      tables: [{
        cluster_name: 'alpha',
        node_hostname: 'db-1',
        schema_name: 'app',
        table_name: 'orders',
        first_seen_at: new Date(Date.now() - 3600_000).toISOString(),
        last_seen_at: new Date().toISOString(),
        first_bytes: 1024,
        last_bytes: 4096,
        growth_bytes: 3072,
      }],
      coverage: {
        sample_count: 4,
        table_count: 1,
      },
    });
    vi.mocked(endpoints.insightsAPI.auth).mockResolvedValue({
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      total_attempts: 3,
      failed_attempts: 1,
      success_count: 2,
      refresh_errors: 4,
      by_user: [{ username: 'admin', success: 2, failed: 1, total: 3 }],
      by_action: { 'auth.login': 3, 'auth.refresh': 4 },
      recent_failures: [],
      recent_refresh_failures: [],
    });
  });

  it('renders overview metrics and switches page-local tabs', async () => {
    renderInsight();

    await waitFor(() => {
      expect(screen.getByText('Insight / Statistics')).toBeInTheDocument();
      expect(screen.getByText('100%')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'InnoDB' }));
    expect(screen.getAllByText('Buffer Pool Hit').length).toBeGreaterThan(0);
  });

  it('renders observability tabs', async () => {
    renderInsight();
    await screen.findByText('Insight / Statistics');

    fireEvent.click(screen.getByRole('button', { name: 'Queries' }));
    expect(await screen.findByText('Top Latency Digests')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Growth' }));
    expect(screen.getByText('Top Table Growth')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Security' }));
    expect(screen.getByText('dbctl Login Authentication')).toBeInTheDocument();
    expect(endpoints.insightsAPI.auth).toHaveBeenCalled();
  });

  it('renders zero replica lag as valid chart data', async () => {
    vi.mocked(endpoints.insightsAPI.metricsTimeseries).mockResolvedValueOnce({
      cluster_name: 'alpha',
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      bucket_sec: 300,
      series: [{
        node_hostname: 'db-1',
        points: [{ ts: new Date().toISOString(), replica_lag: 0 }],
      }],
    });

    renderInsight();
    await screen.findByText('Insight / Statistics');

    fireEvent.click(screen.getByRole('button', { name: 'Replication' }));
    expect(screen.queryByText('No samples in selected range.')).not.toBeInTheDocument();
  });

  it('does not crash when growth endpoint returns null tables', async () => {
    vi.mocked(endpoints.insightsAPI.growth).mockResolvedValueOnce({
      cluster_name: 'alpha',
      range: '24h',
      since: new Date(Date.now() - 3600_000).toISOString(),
      until: new Date().toISOString(),
      tables: null,
      empty_reason: 'no table_stat snapshots in selected range',
      coverage: {
        sample_count: 0,
        table_count: 0,
      },
    } as never);

    renderInsight();
    await screen.findByText('Insight / Statistics');

    fireEvent.click(screen.getByRole('button', { name: 'Growth' }));
    expect(screen.getAllByText('no table_stat snapshots in selected range').length).toBeGreaterThan(0);
  });

  it('hides admin security monitoring for non-admin users', async () => {
    mockAuth({ user: { username: 'viewer', role: 'viewer', clusters: ['alpha'] } });

    renderInsight();
    await screen.findByText('Insight / Statistics');

    expect(screen.queryByRole('button', { name: 'Security' })).not.toBeInTheDocument();
    expect(endpoints.insightsAPI.auth).not.toHaveBeenCalled();
  });
});
