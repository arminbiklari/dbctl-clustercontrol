import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import { VariablesEditor } from '@/components/VariablesEditor';
import { SuperuserProvider } from '@/components/ui/SuperuserModal';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  clustersAPI: { status: vi.fn() },
  nodesAPI: { getVariables: vi.fn(), getVariableHistory: vi.fn(), setVariable: vi.fn() },
}));

function renderComponent(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <SuperuserProvider>
      <MemoryRouter initialEntries={[`/${cluster}/variables`]}>
        <QueryClientProvider client={queryClient}>
          <VariablesEditor cluster={cluster} />
        </QueryClientProvider>
      </MemoryRouter>
    </SuperuserProvider>
  );
}

const mockStatus = {
  cluster_name: 'test-cluster',
  nodes: [
    { hostname: 'db-primary', host: '10.0.0.1', port: 3306, reachable: true, role: 'master', is_master: true, server_version: '8.0.32', uptime: 0 },
  ],
  timestamp: new Date().toISOString(),
};

const mockVariables = {
  variables: {
    innodb_buffer_pool_size: '134217728',
    max_connections: '151',
    slow_query_log: 'ON',
  },
};

describe('VariablesEditor', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(endpoints.nodesAPI.getVariableHistory).mockResolvedValue([] as any);
  });

  it('shows "No nodes available" when the cluster has no nodes', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue({ ...mockStatus, nodes: [] } as any);
    renderComponent();
    await waitFor(() => {
      expect(screen.getByText(/no nodes available/i)).toBeInTheDocument();
    });
  });

  it('renders the variable rows after load', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.nodesAPI.getVariables).mockResolvedValue(mockVariables as any);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('innodb_buffer_pool_size')).toBeInTheDocument();
      expect(screen.getByText('max_connections')).toBeInTheDocument();
      expect(screen.getByText('slow_query_log')).toBeInTheDocument();
    });
  });

  it('filters variables by search term', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.nodesAPI.getVariables).mockResolvedValue(mockVariables as any);
    renderComponent();

    await waitFor(() => screen.getByText('innodb_buffer_pool_size'));

    fireEvent.change(screen.getByPlaceholderText(/search variables/i), { target: { value: 'max_conn' } });

    await waitFor(() => {
      expect(screen.getByText('max_connections')).toBeInTheDocument();
      expect(screen.queryByText('innodb_buffer_pool_size')).not.toBeInTheDocument();
    });
  });

  it('filters variables by category tab', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.nodesAPI.getVariables).mockResolvedValue(mockVariables as any);
    renderComponent();

    await waitFor(() => screen.getByText('innodb_buffer_pool_size'));

    // innodb_buffer_pool_size is categorised under "InnoDB".
    fireEvent.click(screen.getByRole('button', { name: /^InnoDB$/ }));

    await waitFor(() => {
      expect(screen.getByText('innodb_buffer_pool_size')).toBeInTheDocument();
      expect(screen.queryByText('max_connections')).not.toBeInTheDocument();
    });
  });

  it('enters and cancels inline edit mode', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.nodesAPI.getVariables).mockResolvedValue(mockVariables as any);
    renderComponent();

    await waitFor(() => screen.getByText('max_connections'));

    fireEvent.click(screen.getAllByRole('button', { name: /^Edit$/ })[0]);
    expect(screen.getByRole('button', { name: /^Save$/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/ }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: /^Save$/ })).not.toBeInTheDocument();
    });
  });

  it('shows a connection error when the variables query fails with 503', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus as any);
    vi.mocked(endpoints.nodesAPI.getVariables).mockRejectedValue({
      response: { status: 503, data: { error: 'node unreachable' } },
    });
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/connection error/i)).toBeInTheDocument();
      expect(screen.getByText(/node unreachable/i)).toBeInTheDocument();
    });
  });
});
