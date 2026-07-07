import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import { PerformanceAdvisor } from '@/components/PerformanceAdvisor';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  advisorAPI: {
    get: vi.fn(),
  },
  clustersAPI: {
    status: vi.fn(),
  },
}));

const mockEndpoints = endpoints as unknown as {
  advisorAPI: { get: ReturnType<typeof vi.fn> };
  clustersAPI: { status: ReturnType<typeof vi.fn> };
};

const mockNodes = [
  { hostname: 'db-primary', host: '10.0.0.1', port: 3306, reachable: true, role: 'master', is_master: true },
];

const mockClusterStatus = {
  cluster_name: 'test',
  nodes: mockNodes,
  timestamp: new Date().toISOString(),
};

function makeRec(overrides: Partial<{
  severity: 'critical' | 'warning' | 'info';
  category: string;
  object: string;
  message: string;
  suggested_action: string;
}> = {}) {
  return {
    severity: 'warning' as const,
    category: 'unused_index',
    object: 'mydb.orders',
    message: 'Index `idx_status` shows no usage',
    suggested_action: "DROP INDEX `idx_status` ON `mydb`.`orders`",
    ...overrides,
  };
}

function emptyResponse() {
  return { recommendations: [], host_metrics: null, pmm: null };
}

function renderAdvisor(cluster = 'test', initialHostname?: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <PerformanceAdvisor cluster={cluster} initialHostname={initialHostname} />
    </QueryClientProvider>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  mockEndpoints.clustersAPI.status.mockResolvedValue(mockClusterStatus);
});

describe('PerformanceAdvisor', () => {
  it('shows success message when no issues found', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue(emptyResponse());
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/No issues found/i)).toBeInTheDocument();
    });
  });

  it('uses deep-linked hostname as initial advisor target', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue(emptyResponse());
    renderAdvisor('test', 'db-replica');
    await waitFor(() => {
      expect(mockEndpoints.advisorAPI.get).toHaveBeenCalledWith('test', 'db-replica');
    });
  });

  it('renders recommendations grouped into sections', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({ severity: 'critical', category: 'missing_primary_key', object: 'mydb.t1', message: 'Table has no PRIMARY KEY' }),
        makeRec({ severity: 'warning', category: 'unused_index', object: 'mydb.orders', message: 'Index shows no usage' }),
        makeRec({ severity: 'warning', category: 'fragmentation', object: 'mydb.logs', message: 'Table is fragmented' }),
        makeRec({ severity: 'info', category: 'growth', object: 'mydb.events', message: 'Grew 100 MB' }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      // Section headers (semibold spans) — use getAllByText since badge labels may collide
      const schemaEls = screen.getAllByText('Schema');
      expect(schemaEls.length).toBeGreaterThanOrEqual(1);
      const indexEls = screen.getAllByText('Indexes');
      expect(indexEls.length).toBeGreaterThanOrEqual(1);
      const growthEls = screen.getAllByText('Growth');
      expect(growthEls.length).toBeGreaterThanOrEqual(1);
      // Recommendations
      expect(screen.getByText(/Table has no PRIMARY KEY/)).toBeInTheDocument();
      expect(screen.getByText(/Index shows no usage/)).toBeInTheDocument();
    });
  });

  it('shows severity badge counts in header', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({ severity: 'critical', category: 'security_account' }),
        makeRec({ severity: 'warning', category: 'unused_index' }),
        makeRec({ severity: 'warning', category: 'fragmentation' }),
        makeRec({ severity: 'info', category: 'growth' }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/1 Critical/)).toBeInTheDocument();
      expect(screen.getByText(/2 Warning/)).toBeInTheDocument();
      expect(screen.getByText(/1 Info/)).toBeInTheDocument();
    });
  });

  it('severity filter hides non-matching recommendations', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({ severity: 'critical', category: 'security_account', message: 'No password set' }),
        makeRec({ severity: 'info', category: 'growth', message: 'Grew 100 MB' }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/No password set/)).toBeInTheDocument();
      expect(screen.getByText(/Grew 100 MB/)).toBeInTheDocument();
    });

    // Apply "critical only" filter via the severity button group
    fireEvent.click(screen.getByRole('button', { name: 'Critical' }));

    await waitFor(() => {
      expect(screen.getByText(/No password set/)).toBeInTheDocument();
      expect(screen.queryByText(/Grew 100 MB/)).not.toBeInTheDocument();
    });
  });

  it('database filter hides schema-specific findings but keeps cluster-wide ones', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({ category: 'unused_index', object: 'db_a.orders', message: 'Index on db_a' }),
        makeRec({ category: 'unused_index', object: 'db_b.accounts', message: 'Index on db_b' }),
        // cluster-wide finding (security) — should always remain visible
        makeRec({ severity: 'critical', category: 'security_account', object: "'root'@'%'", message: 'Wildcard host account' }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/Index on db_a/)).toBeInTheDocument();
      expect(screen.getByText(/Index on db_b/)).toBeInTheDocument();
      expect(screen.getByText(/Wildcard host account/)).toBeInTheDocument();
    });

    // Filter to db_a only
    const dbSelect = screen.getByDisplayValue('All databases');
    fireEvent.change(dbSelect, { target: { value: 'db_a' } });

    await waitFor(() => {
      expect(screen.getByText(/Index on db_a/)).toBeInTheDocument();
      // db_b finding should disappear
      expect(screen.queryByText(/Index on db_b/)).not.toBeInTheDocument();
      // Cluster-wide security finding must stay visible
      expect(screen.getByText(/Wildcard host account/)).toBeInTheDocument();
    });
  });

  it('section collapse hides and re-shows recommendations', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({ category: 'unused_index', object: 'mydb.t', message: 'Unused index finding' }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/Unused index finding/)).toBeInTheDocument();
    });

    // Collapse the "Indexes" section
    fireEvent.click(screen.getByText('Indexes'));
    await waitFor(() => {
      expect(screen.queryByText(/Unused index finding/)).not.toBeInTheDocument();
    });

    // Re-expand
    fireEvent.click(screen.getByText('Indexes'));
    await waitFor(() => {
      expect(screen.getByText(/Unused index finding/)).toBeInTheDocument();
    });
  });

  it('copy button appears for SQL-actionable categories', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({
          category: 'unused_index',
          message: 'Index shows no usage',
          suggested_action: "DROP INDEX `idx_x` ON `mydb`.`t`",
        }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText('Copy')).toBeInTheDocument();
    });
  });

  it('does NOT show copy button for non-SQL categories', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({
          severity: 'info',
          category: 'growth',
          object: 'mydb.events',
          message: 'Grew 200 MB',
          suggested_action: 'Review retention policies',
        }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/Grew 200 MB/)).toBeInTheDocument();
      expect(screen.queryByText('Copy')).not.toBeInTheDocument();
    });
  });

  it('PMM panel is hidden when PMM is not configured', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [],
      host_metrics: null,
      pmm: { configured: false, analyzer_enabled: false, lookback_days: 7, matched_series: false, note: '' },
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.queryByText('PMM')).not.toBeInTheDocument();
    });
  });

  it('PMM panel shows note when PMM configured but analyzer disabled', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [],
      host_metrics: null,
      pmm: {
        configured: true,
        analyzer_enabled: false,
        lookback_days: 7,
        matched_series: false,
        note: 'PMM is connected. Turn on "Analyzer enhancement" in Settings → PMM',
      },
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText('PMM')).toBeInTheDocument();
      expect(screen.getByText(/Turn on/)).toBeInTheDocument();
    });
  });

  it('resets the severity filter when "All" is clicked', async () => {
    mockEndpoints.advisorAPI.get.mockResolvedValue({
      recommendations: [
        makeRec({ severity: 'critical', category: 'security_account', message: 'Passwordless account' }),
        makeRec({ severity: 'info', category: 'growth', message: 'Table growth detected' }),
      ],
      host_metrics: null,
      pmm: null,
    });
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/Passwordless account/)).toBeInTheDocument();
    });

    // Apply severity filter via the button group
    fireEvent.click(screen.getByRole('button', { name: 'Critical' }));
    await waitFor(() => {
      expect(screen.queryByText(/Table growth detected/)).not.toBeInTheDocument();
    });

    // Reset by clicking "All"
    fireEvent.click(screen.getByRole('button', { name: 'All' }));
    await waitFor(() => {
      expect(screen.getByText(/Table growth detected/)).toBeInTheDocument();
    });
  });

  it('shows error state when advisor API fails', async () => {
    mockEndpoints.advisorAPI.get.mockRejectedValue(new Error('connection refused'));
    renderAdvisor();
    await waitFor(() => {
      expect(screen.getByText(/Failed to run advisor/i)).toBeInTheDocument();
    });
  });
});
