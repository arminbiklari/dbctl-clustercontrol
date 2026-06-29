import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import NodeManagement from '@/components/NodeManagement';
import { SuperuserProvider } from '@/components/ui/SuperuserModal';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  clustersAPI: {
    status: vi.fn(),
  },
}));

function renderComponent(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <SuperuserProvider>
      <MemoryRouter initialEntries={[`/${cluster}/nodes`]}>
        <QueryClientProvider client={queryClient}>
          <NodeManagement cluster={cluster} />
        </QueryClientProvider>
      </MemoryRouter>
    </SuperuserProvider>
  );
}

const mockStatus = {
  cluster_name: 'test-cluster',
  nodes: [
    {
      hostname: 'db-primary',
      host: '10.0.0.1',
      port: 3306,
      reachable: true,
      role: 'master',
      is_master: true,
      server_version: '8.0.32',
      uptime: 0,
    },
    {
      hostname: 'db-replica-1',
      host: '10.0.0.2',
      port: 3306,
      reachable: true,
      role: 'replica',
      is_master: false,
      server_version: '8.0.32',
      uptime: 0,
      replica_status: {
        io_running: 'Yes' as const,
        sql_running: 'Yes' as const,
        seconds_behind_source: 1,
        gtid_caught_up: true as const,
      },
    },
    {
      hostname: 'db-replica-2',
      host: '10.0.0.3',
      port: 3306,
      reachable: false,
      role: 'replica',
      is_master: false,
      server_version: '8.0.32',
      uptime: 0,
    },
  ],
  timestamp: new Date().toISOString(),
};

describe('NodeManagement', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows loading state while fetching', () => {
    vi.mocked(endpoints.clustersAPI.status).mockReturnValue(new Promise(() => {}));
    renderComponent();
    expect(screen.getByText(/loading nodes/i)).toBeInTheDocument();
  });

  it('renders all nodes after data loads', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('db-primary')).toBeInTheDocument();
      expect(screen.getByText('db-replica-1')).toBeInTheDocument();
      expect(screen.getByText('db-replica-2')).toBeInTheDocument();
    });
  });

  it('shows host:port for each node', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('10.0.0.1:3306')).toBeInTheDocument();
    });
  });

  it('shows Master/Replica badges', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    renderComponent();

    await waitFor(() => {
      // "Master" appears as both a filter button and a badge in the table
      expect(screen.getAllByText('Master').length).toBeGreaterThanOrEqual(2);
      expect(screen.getAllByText('Replica').length).toBeGreaterThan(0);
    });
  });

  it('shows Up/Down status for reachable nodes', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    renderComponent();

    await waitFor(() => {
      expect(screen.getAllByText('Up').length).toBe(2);
      expect(screen.getByText('Down')).toBeInTheDocument();
    });
  });

  it('filters nodes by search term', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    renderComponent();

    await waitFor(() => screen.getByText('db-primary'));

    const searchInput = screen.getByPlaceholderText(/search nodes/i);
    fireEvent.change(searchInput, { target: { value: 'replica-1' } });

    await waitFor(() => {
      expect(screen.queryByText('db-primary')).not.toBeInTheDocument();
      expect(screen.getByText('db-replica-1')).toBeInTheDocument();
    });
  });

  it('filters nodes by role', async () => {
    vi.mocked(endpoints.clustersAPI.status).mockResolvedValue(mockStatus);
    renderComponent();

    await waitFor(() => screen.getByText('db-primary'));

    const masterBtn = screen.getByRole('button', { name: /^master$/i });
    fireEvent.click(masterBtn);

    await waitFor(() => {
      expect(screen.queryByText('db-replica-1')).not.toBeInTheDocument();
      expect(screen.getByText('db-primary')).toBeInTheDocument();
    });
  });

  it('shows credential error message on 503', async () => {
    const axiosError = {
      response: { status: 503, data: { error: 'credential error: store backend: ...' } },
    };
    vi.mocked(endpoints.clustersAPI.status).mockRejectedValue(axiosError);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/credential error/i)).toBeInTheDocument();
    });
  });

  it('shows connection error message on non-credential errors', async () => {
    const networkError = {
      response: { status: 500, data: { error: 'database connection refused' } },
    };
    vi.mocked(endpoints.clustersAPI.status).mockRejectedValue(networkError);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/connection error/i)).toBeInTheDocument();
    });
  });
});
