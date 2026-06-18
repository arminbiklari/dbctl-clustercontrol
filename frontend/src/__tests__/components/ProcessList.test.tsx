import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import { ProcessList } from '@/components/ProcessList';
import { SuperuserProvider } from '@/components/ui/SuperuserModal';
import { ConfirmProvider } from '@/components/ui/ConfirmProvider';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  clustersAPI: { status: vi.fn() },
  processlistAPI: { list: vi.fn(), kill: vi.fn() },
}));

function renderComponent(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <ConfirmProvider>
      <SuperuserProvider>
        <MemoryRouter initialEntries={[`/${cluster}/processlist`]}>
          <QueryClientProvider client={queryClient}>
            <ProcessList cluster={cluster} />
          </QueryClientProvider>
        </MemoryRouter>
      </SuperuserProvider>
    </ConfirmProvider>
  );
}

const mockStatus = {
  cluster_name: 'test-cluster',
  nodes: [
    { hostname: 'db-primary', host: '10.0.0.1', port: 3306, reachable: true, role: 'master', is_master: true, server_version: '8.0.32', uptime: 0 },
    { hostname: 'db-replica-1', host: '10.0.0.2', port: 3306, reachable: true, role: 'replica', is_master: false, server_version: '8.0.32', uptime: 0 },
  ],
  timestamp: new Date().toISOString(),
};

const mockProcesses = {
  count: 2,
  processes: [
    { id: 101, user: 'app_user', host: '10.0.0.9:5512', db: 'orders', command: 'Query', time_sec: 3, state: 'executing', rows_sent: 10, rows_examined: 200, info: 'SELECT * FROM orders' },
    { id: 102, user: 'root', host: 'localhost', db: 'mysql', command: 'Sleep', time_sec: 0, state: 'Sleep', rows_sent: 0, rows_examined: 0, info: '' },
  ],
};

describe('ProcessList', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows "No nodes available" when the cluster has no nodes', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue({ ...mockStatus, nodes: [] } as any);
    renderComponent();
    await waitFor(() => {
      expect(screen.getByText(/no nodes available/i)).toBeInTheDocument();
    });
  });

  it('renders processes and computed stats after load', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.processlistAPI.list).mockResolvedValue(mockProcesses as any);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('app_user')).toBeInTheDocument();
      expect(screen.getByText('root')).toBeInTheDocument();
    });
    // Total / Active / Sleeping stat cards.
    expect(screen.getByText('Total Processes')).toBeInTheDocument();
    expect(screen.getByText('Active')).toBeInTheDocument();
    expect(screen.getByText('Sleeping')).toBeInTheDocument();
  });

  it('filters processes by user', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.processlistAPI.list).mockResolvedValue(mockProcesses as any);
    renderComponent();

    await waitFor(() => screen.getByText('app_user'));

    fireEvent.change(screen.getByPlaceholderText(/filter by user/i), { target: { value: 'app' } });

    await waitFor(() => {
      expect(screen.getByText('app_user')).toBeInTheDocument();
      expect(screen.queryByText('root')).not.toBeInTheDocument();
    });
  });

  it('filters processes by database', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.processlistAPI.list).mockResolvedValue(mockProcesses as any);
    renderComponent();

    await waitFor(() => screen.getByText('app_user'));

    fireEvent.change(screen.getByPlaceholderText(/filter by database/i), { target: { value: 'orders' } });

    await waitFor(() => {
      expect(screen.getByText('app_user')).toBeInTheDocument();
      expect(screen.queryByText('root')).not.toBeInTheDocument();
    });
  });

  it('shows a connection error when the processlist query fails with 503', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.processlistAPI.list).mockRejectedValue({
      response: { status: 503, data: { error: 'cannot connect to node' } },
    });
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/connection error/i)).toBeInTheDocument();
      expect(screen.getByText(/cannot connect to node/i)).toBeInTheDocument();
    });
  });
});
