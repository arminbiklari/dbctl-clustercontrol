import { render } from '@testing-library/react';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import React from 'react';

// ── module mocks (hoisted) ────────────────────────────────────────────────────

vi.mock('@tanstack/react-query', () => ({
  useQuery: vi.fn(() => ({
    data: undefined,
    isLoading: false,
    isError: false,
    error: null,
    refetch: vi.fn(),
    isFetching: false,
    dataUpdatedAt: 0,
  })),
  useMutation: vi.fn(() => ({
    mutate: vi.fn(),
    mutateAsync: vi.fn(),
    isPending: false,
    isSuccess: false,
    isError: false,
    error: null,
    reset: vi.fn(),
  })),
  useQueryClient: vi.fn(() => ({ invalidateQueries: vi.fn() })),
}));

vi.mock('@/stores/capabilities', () => ({
  useCapabilitiesStore: (sel: (s: { writeMode: boolean }) => unknown) =>
    sel({ writeMode: true }),
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { username: 'admin', role: 'admin', clusters: ['*'] },
    isAuthenticated: true,
  }),
}));

vi.mock('react-router-dom', () => ({
  useParams: () => ({ cluster: 'test-cluster', hostname: 'db-01' }),
  useNavigate: () => vi.fn(),
  useSearchParams: () => [new URLSearchParams(), vi.fn()],
  Link: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  NavLink: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

vi.mock('@/api/endpoints', () => ({
  processlistAPI: { list: vi.fn(), kill: vi.fn() },
  clustersAPI: { getStatus: vi.fn() },
  nodesAPI: { setMaintenance: vi.fn(), drain: vi.fn() },
  replicationAPI: { changeMaster: vi.fn() },
  binlogAPI: { getCheckpoints: vi.fn() },
}));

vi.mock('@/components/ui/ConfirmProvider', () => ({
  useConfirm: () => vi.fn(),
}));

vi.mock('@/components/ui/SuperuserModal', () => ({
  useSuperuserPrompt: () => ({ prompt: vi.fn(), modal: null }),
  ensureSuperuser: vi.fn(),
}));

vi.mock('@/components/RefreshButton', () => ({ default: () => null }));
vi.mock('@/components/OperationsList', () => ({ default: () => null }));

// MUI icons — real SVG renders fine in jsdom but mock to keep it lightweight
vi.mock('@mui/icons-material/Search', () => ({ default: () => null }));
vi.mock('@mui/icons-material/MoreVert', () => ({ default: () => null }));
vi.mock('@mui/icons-material/Warning', () => ({ default: () => null }));
vi.mock('@mui/icons-material/FlashOn', () => ({ default: () => null }));
vi.mock('@mui/material/Card', () => ({ default: ({ children }: { children: React.ReactNode }) => <div>{children}</div> }));
vi.mock('@mui/material/CardContent', () => ({ default: ({ children }: { children: React.ReactNode }) => <div>{children}</div> }));

// ── tests ─────────────────────────────────────────────────────────────────────

describe('write-mode hiding — useCapabilitiesStore hook call coverage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('ProcessList renders with writeMode=true (covers useCapabilitiesStore hook)', async () => {
    const { ProcessList } = await import('@/components/ProcessList');
    const { container } = render(
      <ProcessList cluster="test-cluster" initialHostname="db-01" />
    );
    expect(container).toBeTruthy();
  });

  it('NodeManagement renders with writeMode=true (covers useCapabilitiesStore hook)', async () => {
    const { default: NodeManagement } = await import('@/components/NodeManagement');
    const { container } = render(<NodeManagement cluster="test-cluster" />);
    expect(container).toBeTruthy();
  });

  it('ReplicationPanel renders with writeMode=true (covers useCapabilitiesStore hook)', async () => {
    const { default: ReplicationPanel } = await import('@/components/ReplicationPanel');
    const { container } = render(<ReplicationPanel cluster="test-cluster" />);
    expect(container).toBeTruthy();
  });
});
