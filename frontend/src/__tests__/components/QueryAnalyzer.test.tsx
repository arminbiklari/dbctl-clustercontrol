import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import QueryAnalyzer from '@/components/QueryAnalyzer';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  queryAnalyticsAPI: { get: vi.fn(), timeseries: vi.fn() },
}));

const nodes = [
  { hostname: 'db-primary', is_master: true },
  { hostname: 'db-replica-1', is_master: false },
];

function renderComponent(onHostnameChange = vi.fn()) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <QueryAnalyzer
        cluster="test-cluster"
        hostname="db-primary"
        nodes={nodes}
        onHostnameChange={onHostnameChange}
      />
    </QueryClientProvider>
  );
}

const mockAnalytics = {
  total_query_time_ms: 12345,
  items: [
    {
      digest: 'abc123', schema_name: 'orders', query_sample: 'SELECT * FROM orders WHERE id = ?',
      stmt_type: 'select', query_count: 5000, query_time_ms: 9000, query_time_avg_ms: 1.8,
      query_time_max_ms: 40, lock_time_ms: 2, rows_examined: 100000, rows_sent: 5000,
      rows_affected: 0, query_time_pct: 73, no_index_used: 0,
    },
    {
      digest: 'def456', schema_name: 'billing', query_sample: 'UPDATE invoices SET paid = ?',
      stmt_type: 'update', query_count: 200, query_time_ms: 3000, query_time_avg_ms: 15,
      query_time_max_ms: 120, lock_time_ms: 50, rows_examined: 4000, rows_sent: 0,
      rows_affected: 200, query_time_pct: 27, no_index_used: 3,
    },
  ],
};

describe('QueryAnalyzer', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(endpoints.queryAnalyticsAPI.timeseries).mockResolvedValue({ points: [] } as any);
  });

  it('renders query analytics rows after load', async () => {
    vi.mocked(endpoints.queryAnalyticsAPI.get).mockResolvedValue(mockAnalytics as any);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/SELECT \* FROM orders/)).toBeInTheDocument();
      expect(screen.getByText(/UPDATE invoices/)).toBeInTheDocument();
    });
  });

  it('shows the empty message when no data is collected', async () => {
    vi.mocked(endpoints.queryAnalyticsAPI.get).mockResolvedValue({ total_query_time_ms: 0, items: [] } as any);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/no data collected yet/i)).toBeInTheDocument();
    });
  });

  it('switches group-by from Query to Database', async () => {
    vi.mocked(endpoints.queryAnalyticsAPI.get).mockResolvedValue(mockAnalytics as any);
    renderComponent();

    await waitFor(() => screen.getByText(/SELECT \* FROM orders/));

    fireEvent.click(screen.getByRole('button', { name: /^Database$/ }));

    // group_by=db triggers a refetch with the new param.
    await waitFor(() => {
      expect(endpoints.queryAnalyticsAPI.get).toHaveBeenCalledWith(
        'test-cluster', 'db-primary', expect.objectContaining({ group_by: 'db' }),
      );
    });
  });

  it('filters rows by schema in query mode', async () => {
    vi.mocked(endpoints.queryAnalyticsAPI.get).mockResolvedValue(mockAnalytics as any);
    renderComponent();

    await waitFor(() => screen.getByText(/SELECT \* FROM orders/));

    // Pick the schema-filter <select> — the one whose default option is "All databases".
    const selects = screen.getAllByRole('combobox') as HTMLSelectElement[];
    const filterSelect = selects.find(
      s => s.querySelector('option[value=""]')?.textContent === 'All databases',
    )!;
    fireEvent.change(filterSelect, { target: { value: 'orders' } });

    await waitFor(() => {
      expect(screen.getByText(/SELECT \* FROM orders/)).toBeInTheDocument();
      expect(screen.queryByText(/UPDATE invoices/)).not.toBeInTheDocument();
    });
  });

  it('toggles sort when a sortable header is clicked', async () => {
    vi.mocked(endpoints.queryAnalyticsAPI.get).mockResolvedValue(mockAnalytics as any);
    renderComponent();

    await waitFor(() => screen.getByText(/SELECT \* FROM orders/));

    // Clicking the "Count" header sorts without throwing; rows stay rendered.
    fireEvent.click(screen.getByText('Count'));
    await waitFor(() => {
      expect(screen.getByText(/SELECT \* FROM orders/)).toBeInTheDocument();
      expect(screen.getByText(/UPDATE invoices/)).toBeInTheDocument();
    });
  });
});
