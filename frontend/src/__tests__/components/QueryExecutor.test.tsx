import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import QueryExecutor from '@/components/QueryExecutor';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  queryAPI: {
    execute: vi.fn(),
    getWhitelist: vi.fn(),
  },
  nodesAPI: {
    list: vi.fn(),
  },
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: vi.fn(),
}));

vi.mock('@/components/ui/SuperuserModal', () => ({
  useSuperuserPrompt: () => ({}),
  ensureSuperuser: vi.fn().mockResolvedValue(undefined),
}));

import { useAuthStore } from '@/stores/auth';

function renderComponent(cluster = 'test-cluster') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <QueryExecutor cluster={cluster} />
    </QueryClientProvider>
  );
}

const mockNodes = [
  { hostname: 'db-primary', host: '10.0.0.1', port: 3306 },
  { hostname: 'db-replica-1', host: '10.0.0.2', port: 3306 },
];

describe('QueryExecutor', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(endpoints.nodesAPI.list).mockResolvedValue(mockNodes);
    vi.mocked(endpoints.queryAPI.getWhitelist).mockResolvedValue([]);
  });

  it('shows access denied for non-DBA/admin users', () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'viewer', role: 'viewer', clusters: ['test-cluster'] } } as any);
    renderComponent();
    expect(screen.getByText(/access denied/i)).toBeInTheDocument();
  });

  it('shows access denied for operator role', () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'ops', role: 'operator', clusters: ['test-cluster'] } } as any);
    renderComponent();
    expect(screen.getByText(/access denied/i)).toBeInTheDocument();
  });

  it('renders query editor for DBA role', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'dba', role: 'dba', clusters: ['test-cluster'] } } as any);
    renderComponent();
    await waitFor(() => {
      expect(screen.getByPlaceholderText(/select \* from/i)).toBeInTheDocument();
    });
  });

  it('renders node selector with loaded nodes', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: ['test-cluster'] } } as any);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByRole('option', { name: /db-primary/i })).toBeInTheDocument();
      expect(screen.getByRole('option', { name: /db-replica-1/i })).toBeInTheDocument();
    });
  });

  it('executes query successfully and shows results', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: ['test-cluster'] } } as any);
    vi.mocked(endpoints.queryAPI.execute).mockResolvedValue({
      rows: [{ Variable_name: 'max_connections', Value: '151' }],
      columns: ['Variable_name', 'Value'],
      execution_time_ms: 5,
      audit_id: 'audit-123',
    });
    renderComponent();

    await waitFor(() => screen.getByRole('option', { name: /db-primary/i }));

    const select = screen.getByRole('combobox');
    fireEvent.change(select, { target: { value: 'db-primary' } });

    const executeBtn = screen.getByRole('button', { name: /execute/i });
    fireEvent.click(executeBtn);

    await waitFor(() => {
      expect(screen.getByText('max_connections')).toBeInTheDocument();
      expect(screen.getByText('151')).toBeInTheDocument();
    });
  });

  it('shows error message when query fails', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: ['test-cluster'] } } as any);
    vi.mocked(endpoints.queryAPI.execute).mockRejectedValue(
      new Error('Query not allowed in freeform mode')
    );
    renderComponent();

    await waitFor(() => screen.getByRole('option', { name: /db-primary/i }));

    const select = screen.getByRole('combobox');
    fireEvent.change(select, { target: { value: 'db-primary' } });

    const executeBtn = screen.getByRole('button', { name: /execute/i });
    fireEvent.click(executeBtn);

    await waitFor(() => {
      expect(screen.getByText(/query error/i)).toBeInTheDocument();
    });
  });

  it('blocks execution when no node selected', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: ['test-cluster'] } } as any);
    renderComponent();

    await waitFor(() => screen.getByRole('button', { name: /execute/i }));

    const executeBtn = screen.getByRole('button', { name: /execute/i });
    expect(executeBtn).toBeDisabled();
  });

  it('shows CSV download button after successful query', async () => {
    vi.mocked(useAuthStore).mockReturnValue({ user: { username: 'admin', role: 'admin', clusters: ['test-cluster'] } } as any);
    vi.mocked(endpoints.queryAPI.execute).mockResolvedValue({
      rows: [{ col: 'val' }],
      columns: ['col'],
      execution_time_ms: 3,
      audit_id: 'x',
    });
    renderComponent();

    await waitFor(() => screen.getByRole('option', { name: /db-primary/i }));
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'db-primary' } });
    fireEvent.click(screen.getByRole('button', { name: /execute/i }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /csv/i })).toBeInTheDocument();
    });
  });
});
