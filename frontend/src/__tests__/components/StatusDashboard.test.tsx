import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import { ThemeProvider } from '@mui/material';
import { dbctlTheme } from '@/theme';
import StatusDashboard from '@/components/StatusDashboard';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  clustersAPI: {
    status: vi.fn(),
    metrics: vi.fn(),
  },
}));

vi.mock('@/hooks/useReplicationHistory', () => ({
  useReplicationHistory: () => [],
}));

function renderDashboard(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <MemoryRouter initialEntries={[`/${cluster}/dashboard`]}>
      <ThemeProvider theme={dbctlTheme}>
        <QueryClientProvider client={queryClient}>
          <StatusDashboard cluster={cluster} />
        </QueryClientProvider>
      </ThemeProvider>
    </MemoryRouter>
  );
}

const mockStatus = {
  cluster_name: 'test-cluster',
  nodes: [
    { hostname: 'db-primary', host: '10.0.0.1', port: 3306, reachable: true, role: 'master', is_master: true, server_version: '8.0.32', uptime: 0 },
    { hostname: 'db-replica-1', host: '10.0.0.2', port: 3306, reachable: true, role: 'replica', is_master: false, server_version: '8.0.32', uptime: 0,
      replica_status: { io_running: 'Yes' as const, sql_running: 'Yes' as const, seconds_behind_source: 2, gtid_caught_up: true } },
  ],
  timestamp: new Date().toISOString(),
};

const mockMetrics = {
  cluster_name: 'test-cluster',
  master_uptime: 172800,
  avg_replica_lag: 2,
  max_replica_lag: 2,
  connection_count: 42,
  threads_running: 5,
  qps: 1500,
  slow_queries: 3,
  health_percentage: 100,
  replica_lag: [{ hostname: 'db-replica-1', lag_seconds: 2 }],
  nodes: [],
  timestamp: new Date().toISOString(),
};

describe('StatusDashboard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders loading skeletons initially', () => {
    vi.mocked(endpoints.clustersAPI.status).mockReturnValue(new Promise(() => {}));
    vi.mocked(endpoints.clustersAPI.metrics).mockReturnValue(new Promise(() => {}));
    renderDashboard();
    // MUI Skeletons render with role="progressbar" or as divs; check no data is shown
    expect(screen.queryByText('db-primary')).not.toBeInTheDocument();
  });

  it('renders cluster status and node table on success', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.clustersAPI.metrics).mockResolvedValue(mockMetrics);
    renderDashboard();

    await waitFor(() => {
      // Hostnames appear in both the topology bar and the node table
      expect(screen.getAllByText('db-primary').length).toBeGreaterThan(0);
      expect(screen.getAllByText('db-replica-1').length).toBeGreaterThan(0);
    });
  });

  it('shows Operational chip when all nodes are up', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.clustersAPI.metrics).mockResolvedValue(mockMetrics);
    renderDashboard();

    await waitFor(() => {
      expect(screen.getByText('Operational')).toBeInTheDocument();
    });
  });

  it('shows credential error alert with Configure Credentials button on 503', async () => {
    const axiosError = {
      response: { status: 503, data: { error: 'credential error: store backend: ...' } },
    };
    vi.mocked(endpoints.clustersAPI.status).mockRejectedValue(axiosError);
    vi.mocked(endpoints.clustersAPI.metrics).mockRejectedValue(axiosError);
    renderDashboard();

    await waitFor(() => {
      expect(screen.getByText(/credential error/i)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /configure credentials/i })).toBeInTheDocument();
    });
  });

  it('shows generic connectivity error with Retry button on non-503', async () => {
    const networkError = { response: { status: 500, data: { error: 'internal server error' } } };
    vi.mocked(endpoints.clustersAPI.status).mockRejectedValue(networkError);
    vi.mocked(endpoints.clustersAPI.metrics).mockRejectedValue(networkError);
    renderDashboard();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /retry/i })).toBeInTheDocument();
    });
  });

  it('shows metrics warning banner when metrics fail but status succeeds', async () => {
    const metricsError = { response: { status: 503, data: { error: 'credential error: decrypt failed' } } };
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.clustersAPI.metrics).mockRejectedValue(metricsError);
    renderDashboard();

    await waitFor(() => {
      expect(screen.getByText(/metrics unavailable/i)).toBeInTheDocument();
    });
  });

  it('shows node roles in the node table', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.clustersAPI.metrics).mockResolvedValue(mockMetrics);
    renderDashboard();

    await waitFor(() => {
      // Master/Replica labels appear as Chip labels in the node table
      expect(screen.getAllByText('Master').length).toBeGreaterThan(0);
      expect(screen.getAllByText('Replica').length).toBeGreaterThan(0);
    });
  });

  it('shows replica lag chip in node table for replicas', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.clustersAPI.metrics).mockResolvedValue(mockMetrics);
    renderDashboard();

    await waitFor(() => {
      expect(screen.getByText('2s')).toBeInTheDocument();
    });
  });

  it('displays KPI values from metrics', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.clustersAPI.metrics).mockResolvedValue(mockMetrics);
    renderDashboard();

    await waitFor(() => {
      // Connection count
      expect(screen.getByText('42')).toBeInTheDocument();
    });
  });
});
