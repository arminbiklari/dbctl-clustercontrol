import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import BinlogViewer from '@/components/BinlogViewer';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  binlogAPI: {
    status: vi.fn(),
    events: vi.fn(),
  },
}));

function renderComponent(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <BinlogViewer cluster={cluster} />
    </QueryClientProvider>
  );
}

const mockStatus = {
  master_binlog_file: 'mysql-bin.000042',
  master_binlog_pos: 123456789,
  master_gtid: 'aaaaaaaa-1111-2222-3333-000000000001:1-99',
  replica_lag_per_node: { 'db-replica-1': 2, 'db-replica-2': 8 },
  timestamp: new Date().toISOString(),
};

const mockEvents = {
  events: [
    { timestamp: '2026-05-30T10:00:00Z', log_file: 'mysql-bin.000042', log_pos: 100, event_type: 'Query', query: 'BEGIN' },
    { timestamp: '2026-05-30T10:00:01Z', log_file: 'mysql-bin.000042', log_pos: 200, event_type: 'Write_rows', query: undefined },
  ],
  total_count: 2,
};

describe('BinlogViewer', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows loading state initially', () => {
    vi.mocked(endpoints.binlogAPI.status).mockReturnValue(new Promise(() => {}));
    vi.mocked(endpoints.binlogAPI.events).mockReturnValue(new Promise(() => {}));
    renderComponent();
    expect(screen.getByText(/loading binlog/i)).toBeInTheDocument();
  });

  it('renders master binlog file and position', async () => {
    vi.mocked(endpoints.binlogAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.binlogAPI.events).mockResolvedValue(mockEvents);
    renderComponent();

    await waitFor(() => {
      // File name appears in both the status header and the events table
      expect(screen.getAllByText('mysql-bin.000042').length).toBeGreaterThan(0);
      expect(screen.getByText('123,456,789')).toBeInTheDocument();
    });
  });

  it('renders replica lag bars for each replica', async () => {
    vi.mocked(endpoints.binlogAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.binlogAPI.events).mockResolvedValue(mockEvents);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('db-replica-1')).toBeInTheDocument();
      expect(screen.getByText('db-replica-2')).toBeInTheDocument();
      expect(screen.getByText('2s')).toBeInTheDocument();
      expect(screen.getByText('8s')).toBeInTheDocument();
    });
  });

  it('renders binlog events table', async () => {
    vi.mocked(endpoints.binlogAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.binlogAPI.events).mockResolvedValue(mockEvents);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('Query')).toBeInTheDocument();
      expect(screen.getByText('Write_rows')).toBeInTheDocument();
      expect(screen.getByText('BEGIN')).toBeInTheDocument();
    });
  });

  it('shows credential error on 503', async () => {
    const axiosError = {
      response: { status: 503, data: { error: 'credential error: cannot decrypt' } },
    };
    vi.mocked(endpoints.binlogAPI.status).mockRejectedValue(axiosError);
    vi.mocked(endpoints.binlogAPI.events).mockRejectedValue(axiosError);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/credential error/i)).toBeInTheDocument();
      expect(screen.getByText(/settings/i)).toBeInTheDocument();
    });
  });

  it('shows GTID set when available', async () => {
    vi.mocked(endpoints.binlogAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.binlogAPI.events).mockResolvedValue(mockEvents);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('aaaaaaaa-1111-2222-3333-000000000001:1-99')).toBeInTheDocument();
    });
  });

  it('changes limit and re-fetches events', async () => {
    vi.mocked(endpoints.binlogAPI.status).mockResolvedValue(mockStatus);
    vi.mocked(endpoints.binlogAPI.events).mockResolvedValue(mockEvents);
    renderComponent();

    await waitFor(() => screen.getByText('Query'));

    const select = screen.getByDisplayValue('50');
    fireEvent.change(select, { target: { value: '100' } });

    await waitFor(() => {
      expect(endpoints.binlogAPI.events).toHaveBeenCalledWith('test-cluster', 100);
    });
  });
});
