import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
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
      clusters: ['*'], // wildcard ACL — sees every cluster (matches bootstrap admin)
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

// A fresh QueryClient per render avoids cross-test cache bleed (e.g. the
// "never resolves" loading test leaving a pending ['clusters'] query cached).
function renderSelector() {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0, staleTime: 0 },
    },
  });
  return render(
    <MemoryRouter>
      <QueryClientProvider client={queryClient}>
        <ClusterSelector />
      </QueryClientProvider>
    </MemoryRouter>
  );
}

describe('ClusterSelector', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders loading state initially', () => {
    vi.mocked(endpoints.clustersAPI.list).mockReturnValue(
      new Promise(() => {}) // Never resolves
    );

    renderSelector();

    expect(screen.getByText(/loading clusters/i)).toBeInTheDocument();
  });

  it('renders cluster list when data loads', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue([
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
    ]);

    renderSelector();

    await waitFor(() => {
      expect(screen.getByText('cluster1')).toBeInTheDocument();
      expect(screen.getByText('cluster2')).toBeInTheDocument();
    });
  });

  it('filters clusters by search term', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue([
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
    ]);

    renderSelector();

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
