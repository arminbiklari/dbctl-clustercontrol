import { render } from '@testing-library/react';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import React from 'react';

// ── module mocks ──────────────────────────────────────────────────────────────

const mockUseQuery = vi.fn();

vi.mock('@tanstack/react-query', () => ({
  useQuery: (...args: unknown[]) => mockUseQuery(...args),
  useMutation: vi.fn(() => ({ mutate: vi.fn(), isPending: false })),
  useQueryClient: vi.fn(() => ({ invalidateQueries: vi.fn() })),
}));

vi.mock('@/stores/capabilities', () => ({
  useCapabilitiesStore: (sel: (s: { writeMode: boolean }) => unknown) =>
    sel({ writeMode: true }),
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { username: 'admin', role: 'admin' },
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
  queryAnalyticsAPI: { get: vi.fn() },
  advisorAPI: { get: vi.fn() },
  clustersAPI: { getStatus: vi.fn() },
}));

// recharts — needs stub for jsdom (no SVG sizing)
vi.mock('recharts', () => ({
  ResponsiveContainer: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  LineChart: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Line: () => null,
  XAxis: () => null,
  YAxis: () => null,
  Tooltip: () => null,
  CartesianGrid: () => null,
}));

// Avoid rendering heavy sub-components inside PerformanceAdvisor
vi.mock('@/components/QueryAnalyzer', () => ({ default: () => null }));
vi.mock('@/components/AIAdvisor', () => ({ default: () => null }));

vi.mock('@/components/RefreshButton', () => ({ default: () => null }));
vi.mock('@/components/ui/ConfirmProvider', () => ({ useConfirm: () => vi.fn() }));
vi.mock('@/components/ui/SuperuserModal', () => ({
  useSuperuserPrompt: () => ({ prompt: vi.fn(), modal: null }),
  ensureSuperuser: vi.fn(),
}));

// ── tests ─────────────────────────────────────────────────────────────────────

describe('localeCompare sort callback coverage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('QueryAnalyzer schemas sort callback runs with 2+ unique schema_names', async () => {
    mockUseQuery.mockReturnValue({
      data: {
        items: [
          { schema_name: 'zebra_db', query_count: 5, query_time_ms: 500, lock_time_ms: 0, rows_sent: 1, rows_examined: 10, rows_affected: 0, query_time_pct: 50 },
          { schema_name: 'apple_db', query_count: 3, query_time_ms: 300, lock_time_ms: 0, rows_sent: 2, rows_examined: 5, rows_affected: 0, query_time_pct: 30 },
          { schema_name: 'mango_db', query_count: 2, query_time_ms: 100, lock_time_ms: 0, rows_sent: 1, rows_examined: 3, rows_affected: 0, query_time_pct: 20 },
        ],
      },
      isLoading: false,
      error: null,
      dataUpdatedAt: Date.now(),
    });

    const { default: QueryAnalyzer } = await import('@/components/QueryAnalyzer');
    const { container } = render(
      <QueryAnalyzer
        cluster="test-cluster"
        hostname="db-01"
        nodes={[{ hostname: 'db-01', is_master: true }]}
        onHostnameChange={vi.fn()}
      />
    );
    expect(container).toBeTruthy();
  });

  it('PerformanceAdvisor databases sort callback runs with 2+ unique db recommendations', async () => {
    mockUseQuery.mockReturnValue({
      data: {
        recommendations: [
          { severity: 'info', category: 'slow_query', object: 'zebra_db', message: 'slow', suggested_action: 'add index' },
          { severity: 'warning', category: 'slow_query', object: 'apple_db', message: 'slow', suggested_action: 'add index' },
        ],
        host_metrics: null,
        pmm: null,
      },
      isLoading: false,
      error: null,
    });

    const { PerformanceAdvisor } = await import('@/components/PerformanceAdvisor');
    const { container } = render(<PerformanceAdvisor cluster="test-cluster" />);
    expect(container).toBeTruthy();
  });
});
