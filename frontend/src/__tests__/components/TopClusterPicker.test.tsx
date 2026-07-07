import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import TopClusterPicker from '@/components/TopClusterPicker';
import * as endpoints from '@/api/endpoints';
import { useClusterStore } from '@/stores/cluster';
import type { ClusterConfig } from '@/types';

vi.mock('@/api/endpoints', () => ({
  clustersAPI: {
    list: vi.fn(),
  },
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { username: 'admin', role: 'admin', clusters: ['*'] },
  }),
}));

function LocationProbe() {
  const location = useLocation();
  return <div data-testid="location">{location.pathname}{location.search}</div>;
}

function renderPicker(initialPath = '/alpha/replication?tab=lag') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <MemoryRouter initialEntries={[initialPath]}>
      <QueryClientProvider client={queryClient}>
        <TopClusterPicker allowedSections={['dashboard', 'replication', 'insights']} />
        <LocationProbe />
      </QueryClientProvider>
    </MemoryRouter>
  );
}

function clusters(n: number): ClusterConfig[] {
  return Array.from({ length: n }, (_, i) => ({
    name: `cluster-${String(i + 1).padStart(2, '0')}`,
    node_count: (i % 4) + 1,
    replication_user: 'repl',
    cred_backend: i % 2 === 0 ? 'store' : 'vault_db_engine',
  }));
}

describe('TopClusterPicker', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    useClusterStore.getState().setSelectedCluster(null);
  });

  it('filters large cluster lists and shows result counts', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue([
      { name: 'alpha', node_count: 4, replication_user: 'repl', cred_backend: 'store' },
      { name: 'beta', node_count: 3, replication_user: 'repl', cred_backend: 'store' },
      ...clusters(55),
    ]);

    renderPicker();
    fireEvent.click(await screen.findByRole('button', { name: /cluster/i }));
    expect(screen.getByText(/57 of 57 clusters/i)).toBeInTheDocument();

    fireEvent.change(screen.getByPlaceholderText(/search clusters/i), { target: { value: 'beta' } });

    await waitFor(() => {
      expect(screen.getByText(/1 of 57 clusters/i)).toBeInTheDocument();
      expect(screen.getByText('beta')).toBeInTheDocument();
    });
  });

  it('preserves current section and query string when switching cluster', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue([
      { name: 'alpha', node_count: 4, replication_user: 'repl', cred_backend: 'store' },
      { name: 'beta', node_count: 3, replication_user: 'repl', cred_backend: 'vault_db_engine' },
    ]);

    renderPicker('/alpha/replication?tab=lag');
    fireEvent.click(await screen.findByRole('button', { name: /cluster/i }));
    fireEvent.click(screen.getByText('beta'));

    await waitFor(() => {
      expect(screen.getByTestId('location')).toHaveTextContent('/beta/replication?tab=lag');
    });
  });

  it('falls back to dashboard from non-cluster routes', async () => {
    vi.mocked(endpoints.clustersAPI.list).mockResolvedValue([
      { name: 'alpha', node_count: 4, replication_user: 'repl', cred_backend: 'store' },
    ]);

    renderPicker('/settings');
    fireEvent.click(await screen.findByRole('button', { name: /cluster/i }));
    fireEvent.click(screen.getByText('alpha'));

    await waitFor(() => {
      expect(screen.getByTestId('location')).toHaveTextContent('/alpha/dashboard');
    });
  });
});
