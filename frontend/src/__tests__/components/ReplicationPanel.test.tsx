import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import ReplicationPanel from '@/components/ReplicationPanel';
import { ConfirmProvider } from '@/components/ui/ConfirmProvider';
import { SuperuserProvider } from '@/components/ui/SuperuserModal';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  replicationAPI: {
    candidates: vi.fn(),
    changeMaster: vi.fn(),
    changeMasterDryRun: vi.fn(),
  },
  jobsAPI: {
    list: vi.fn(),
  },
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: vi.fn(),
}));

import { useAuthStore } from '@/stores/auth';

function renderComponent(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <SuperuserProvider>
      <ConfirmProvider>
        <QueryClientProvider client={queryClient}>
          <ReplicationPanel cluster={cluster} />
        </QueryClientProvider>
      </ConfirmProvider>
    </SuperuserProvider>
  );
}

const mockCandidates = [
  {
    node_status: { hostname: 'db-replica-1', host: '10.0.0.2', port: 3306, reachable: true, role: 'replica', is_master: false, server_version: '8.0.32', uptime: 0 },
    eligible: true,
    score: 95,
    reasons: ['low lag', 'data node'],
    disqualifications: [],
  },
  {
    node_status: { hostname: 'db-replica-2', host: '10.0.0.3', port: 3306, reachable: false, role: 'replica', is_master: false, server_version: '8.0.32', uptime: 0 },
    eligible: false,
    score: 0,
    reasons: [],
    disqualifications: ['node is not reachable'],
  },
];

describe('ReplicationPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue([]);
  });

  it('shows permission denied banner for viewer role', () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'viewer', role: 'viewer', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue([]);
    renderComponent();
    expect(screen.getByText(/permission denied/i)).toBeInTheDocument();
  });

  it('shows permission denied for DBA role', () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'dba', role: 'dba', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue([]);
    renderComponent();
    expect(screen.getByText(/permission denied/i)).toBeInTheDocument();
  });

  it('does not show permission denied for admin role', () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue([]);
    renderComponent();
    expect(screen.queryByText(/permission denied/i)).not.toBeInTheDocument();
  });

  it('renders candidate ranking table', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue(mockCandidates);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('db-replica-1')).toBeInTheDocument();
      expect(screen.getByText('db-replica-2')).toBeInTheDocument();
    });
  });

  it('shows Eligible/Disqualified badges', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue(mockCandidates);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('Eligible')).toBeInTheDocument();
      expect(screen.getByText('Disqualified')).toBeInTheDocument();
    });
  });

  it('shows candidate scores', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue(mockCandidates);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('95')).toBeInTheDocument();
    });
  });

  it('populates new master dropdown with eligible candidates', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue(mockCandidates);
    renderComponent();

    await waitFor(() => {
      // Only eligible candidates appear in the select
      expect(screen.getByRole('option', { name: /db-replica-1.*score: 95/i })).toBeInTheDocument();
    });
  });

  it('disables execute buttons for viewer role', () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'viewer', role: 'viewer', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue([]);
    renderComponent();

    const dryRunBtn = screen.getByRole('button', { name: /dry run/i });
    expect(dryRunBtn).toBeDisabled();
  });

  it('shows empty state when no candidates available', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: [] } } as any);
    vi.mocked(endpoints.replicationAPI.candidates).mockResolvedValue([]);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/no candidates available/i)).toBeInTheDocument();
    });
  });
});
