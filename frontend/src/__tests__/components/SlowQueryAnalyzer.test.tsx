import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import { SlowQueryAnalyzer } from '@/components/SlowQueryAnalyzer';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  slowQueryAPI: {
    list: vi.fn(),
    history: vi.fn(),
    takeSnapshot: vi.fn(),
  },
  clustersAPI: {
    status: vi.fn(),
  },
}));

const mockEndpoints = endpoints as unknown as {
  slowQueryAPI: { list: ReturnType<typeof vi.fn>; history: ReturnType<typeof vi.fn>; takeSnapshot: ReturnType<typeof vi.fn> };
  clustersAPI: { status: ReturnType<typeof vi.fn> };
};

const mockNodes = [
  { hostname: 'db-primary', host: '10.0.0.1', port: 3306, reachable: true, role: 'master', is_master: true },
  { hostname: 'db-replica-1', host: '10.0.0.2', port: 3306, reachable: true, role: 'replica', is_master: false },
];

const mockClusterStatus = {
  cluster_name: 'test',
  nodes: mockNodes,
  timestamp: new Date().toISOString(),
};

function makeDigest(overrides: Partial<{
  digest: string;
  schema_name: string;
  query_sample: string;
  exec_count: number;
  total_latency_ms: number;
  avg_latency_ms: number;
  max_latency_ms: number;
  avg_rows_examined: number;
  avg_rows_sent: number;
  no_index_used: number;
  no_good_index_used: number;
}> = {}) {
  return {
    digest: 'abc123',
    schema_name: 'mydb',
    query_sample: 'SELECT * FROM users',
    exec_count: 100,
    total_latency_ms: 5000,
    avg_latency_ms: 50,
    max_latency_ms: 200,
    avg_rows_examined: 500,
    avg_rows_sent: 10,
    no_index_used: 0,
    no_good_index_used: 0,
    ...overrides,
  };
}

function renderAnalyzer(cluster = 'test') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <SlowQueryAnalyzer cluster={cluster} />
    </QueryClientProvider>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  mockEndpoints.clustersAPI.status.mockResolvedValue(mockClusterStatus);
  mockEndpoints.slowQueryAPI.history.mockResolvedValue([]);
});

describe('SlowQueryAnalyzer', () => {
  it('renders empty state when no digests returned', async () => {
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([]);
    renderAnalyzer();
    await waitFor(() => {
      expect(screen.getByText(/No slow queries found/i)).toBeInTheDocument();
    });
  });

  it('renders query list with row numbers', async () => {
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([
      makeDigest({ digest: 'd1', query_sample: 'SELECT * FROM orders' }),
      makeDigest({ digest: 'd2', schema_name: 'wallex', query_sample: 'SELECT * FROM accounts' }),
    ]);
    renderAnalyzer();
    await waitFor(() => {
      expect(screen.getByText('#1')).toBeInTheDocument();
      expect(screen.getByText('#2')).toBeInTheDocument();
    });
  });

  it('expands a row on click and shows query details', async () => {
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([
      makeDigest({ digest: 'd1', query_sample: 'SELECT id FROM orders WHERE status = ?', total_latency_ms: 9000 }),
    ]);
    renderAnalyzer();
    await waitFor(() => expect(screen.getByText('SELECT id FROM orders WHERE status = ?')).toBeInTheDocument());

    // "Avg Rows Examined" only appears in the expanded detail panel, never in summary.
    expect(screen.queryByText('Avg Rows Examined')).not.toBeInTheDocument();

    // Click the row to expand
    fireEvent.click(screen.getByText('SELECT id FROM orders WHERE status = ?').closest('button')!);

    await waitFor(() => {
      expect(screen.getByText('Avg Rows Examined')).toBeInTheDocument();
      expect(screen.getByText('Avg Rows Sent')).toBeInTheDocument();
    });
  });

  it('BUG FIX: two rows with same digest hash expand independently', async () => {
    // Regression test for the same-digest row expansion bug.
    // ROLLBACK from margin-trade-6 and margin-trade-stable share the same digest hash,
    // so clicking one used to expand both. After the fix they use a composite key.
    const sharedDigest = 'rollback-hash-abc';
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([
      makeDigest({ digest: sharedDigest, schema_name: 'margin-trade-6', query_sample: 'ROLLBACK', total_latency_ms: 30000 }),
      makeDigest({ digest: sharedDigest, schema_name: 'margin-trade-stable', query_sample: 'ROLLBACK', total_latency_ms: 28000 }),
    ]);
    renderAnalyzer();

    // Wait for both rows to render
    await waitFor(() => {
      expect(screen.getByText('margin-trade-6')).toBeInTheDocument();
      expect(screen.getByText('margin-trade-stable')).toBeInTheDocument();
    });

    // Find both ROLLBACK rows
    const rollbackRows = screen.getAllByText('ROLLBACK');
    expect(rollbackRows).toHaveLength(2);

    // Click the first row's button
    const firstRowBtn = rollbackRows[0].closest('button')!;
    fireEvent.click(firstRowBtn);

    await waitFor(() => {
      // "Avg Rows Examined" is only in expanded detail panels — should appear exactly once.
      const detailEls = screen.getAllByText('Avg Rows Examined');
      expect(detailEls).toHaveLength(1);
    });

    // Clicking the same row again should collapse it
    fireEvent.click(firstRowBtn);
    await waitFor(() => {
      expect(screen.queryByText('Avg Rows Examined')).not.toBeInTheDocument();
    });

    // Now expand the second row — must not expand the first
    const secondRowBtn = rollbackRows[1].closest('button')!;
    fireEvent.click(secondRowBtn);
    await waitFor(() => {
      // Still exactly one expanded detail panel — not two
      const detailEls = screen.getAllByText('Avg Rows Examined');
      expect(detailEls).toHaveLength(1);
    });
  });

  it('sorts by total latency by default (descending)', async () => {
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([
      makeDigest({ digest: 'd1', query_sample: 'SELECT slow', total_latency_ms: 5000 }),
      makeDigest({ digest: 'd2', schema_name: 'other', query_sample: 'SELECT faster', total_latency_ms: 1000 }),
    ]);
    renderAnalyzer();
    await waitFor(() => {
      const items = screen.getAllByText(/SELECT/);
      // The first item rendered should be the one with higher total latency
      expect(items[0].textContent).toContain('SELECT slow');
    });
  });

  it('auto-refresh toggle button changes label', async () => {
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([]);
    renderAnalyzer();
    await waitFor(() => {
      expect(screen.getByText(/Auto/)).toBeInTheDocument();
    });
    fireEvent.click(screen.getByText(/Auto/));
    await waitFor(() => {
      expect(screen.getByText(/Manual/)).toBeInTheDocument();
    });
  });

  it('shows summary metrics when digests are present', async () => {
    mockEndpoints.slowQueryAPI.list.mockResolvedValue([
      makeDigest({ exec_count: 1234, total_latency_ms: 9999, max_latency_ms: 500 }),
    ]);
    renderAnalyzer();
    await waitFor(() => {
      expect(screen.getByText('Total Queries')).toBeInTheDocument();
      expect(screen.getByText('Max Latency')).toBeInTheDocument();
      expect(screen.getByText('Total Executions')).toBeInTheDocument();
    });
  });
});
