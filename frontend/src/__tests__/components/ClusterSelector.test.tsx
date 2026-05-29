import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import ClusterSelector from '@/components/ClusterSelector';
import * as endpoints from '@/api/endpoints';

// Mock the API
vi.mock('@/api/endpoints', () => ({
  clustersAPI: {
    list: vi.fn(),
  },
}));

// Mock auth store
vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: {
      username: 'testuser',
      role: 'admin',
      clusters: ['cluster1', 'cluster2'],
    },
  }),
}));

// Mock cluster store
vi.mock('@/stores/cluster', () => ({
  useClusterStore: () => ({
    selectedCluster: 'cluster1',
    setSelectedCluster: vi.fn(),
  }),
}));

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: false },
  },
});

describe('ClusterSelector', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders loading state initially', () => {
    vi.mocked(endpoints.clustersAPI.list).mockReturnValue(
      new Promise(() => {}) // Never resolves
    );

    render(
      <QueryClientProvider client={queryClient}>
        <ClusterSelector />
      </QueryClientProvider>
    );

    expect(screen.getByText(/loading clusters/i)).toBeInTheDocument();
  });

  it('renders cluster list when data loads', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue({
      data: [
        {
          name: 'cluster1',
          node_count: 3,
          database_count: 5,
          replication_user: 'repl',
        },
        {
          name: 'cluster2',
          node_count: 2,
          database_count: 3,
          replication_user: 'repl',
        },
      ],
      timestamp: new Date().toISOString(),
    });

    render(
      <QueryClientProvider client={queryClient}>
        <ClusterSelector />
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('cluster1')).toBeInTheDocument();
      expect(screen.getByText('cluster2')).toBeInTheDocument();
    });
  });

  it('filters clusters by search term', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue({
      data: [
        {
          name: 'production-db',
          node_count: 3,
          database_count: 5,
          replication_user: 'repl',
        },
        {
          name: 'staging-db',
          node_count: 2,
          database_count: 3,
          replication_user: 'repl',
        },
      ],
      timestamp: new Date().toISOString(),
    });

    render(
      <QueryClientProvider client={queryClient}>
        <ClusterSelector />
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('production-db')).toBeInTheDocument();
    });

    const searchInput = screen.getByPlaceholderText(/search clusters/i);
    fireEvent.change(searchInput, { target: { value: 'staging' } });

    await waitFor(() => {
      expect(screen.queryByText('production-db')).not.toBeInTheDocument();
      expect(screen.getByText('staging-db')).toBeInTheDocument();
    });
  });
});
