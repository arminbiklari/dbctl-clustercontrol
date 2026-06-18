import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClientProvider, QueryClient } from '@tanstack/react-query';
import { ThemeProvider } from '@mui/material';
import { dbctlTheme } from '@/theme';
import OperationsList from '@/components/OperationsList';
import { ConfirmProvider } from '@/components/ui/ConfirmProvider';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  jobsAPI: {
    list: vi.fn(),
  },
}));

function renderComponent(cluster?: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } },
  });
  return render(
    <ConfirmProvider>
      <ThemeProvider theme={dbctlTheme}>
        <QueryClientProvider client={queryClient}>
          <OperationsList cluster={cluster} />
        </QueryClientProvider>
      </ThemeProvider>
    </ConfirmProvider>
  );
}

const mockJobs = [
  {
    id: 'job-11111111-aaaa-bbbb-cccc-000000000001',
    type: 'change_master',
    cluster: 'prod-cluster',
    status: 'done' as const,
    started_at: new Date(Date.now() - 60_000).toISOString(),
    finished_at: new Date().toISOString(),
    steps: [
      { number: 1, name: 'Check candidates', status: 'ok' as const, target: 'db-replica-1' },
      { number: 2, name: 'Promote replica', status: 'ok' as const, target: 'db-replica-1' },
    ],
  },
  {
    id: 'job-22222222-aaaa-bbbb-cccc-000000000002',
    type: 'change_master',
    cluster: 'staging-cluster',
    status: 'failed' as const,
    started_at: new Date(Date.now() - 30_000).toISOString(),
    error: 'replica is not eligible',
    steps: [
      { number: 1, name: 'Check candidates', status: 'failed' as const, detail: 'no eligible replicas' },
    ],
  },
];

describe('OperationsList', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows loading indicator initially', () => {
    vi.mocked(endpoints.jobsAPI.list).mockReturnValue(new Promise(() => {}));
    renderComponent();
    // LinearProgress renders while loading
    expect(screen.queryByText(/no operations yet/i)).not.toBeInTheDocument();
  });

  it('shows empty state when no jobs', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue([]);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText(/no operations yet/i)).toBeInTheDocument();
    });
  });

  it('renders job rows for all jobs', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue(mockJobs);
    renderComponent();

    await waitFor(() => {
      expect(screen.getAllByText(/change master/i).length).toBeGreaterThan(0);
    });
  });

  it('shows cluster chips on job rows', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue(mockJobs);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('prod-cluster')).toBeInTheDocument();
      expect(screen.getByText('staging-cluster')).toBeInTheDocument();
    });
  });

  it('shows Done/Failed status chips', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue(mockJobs);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('Done')).toBeInTheDocument();
      expect(screen.getByText('Failed')).toBeInTheDocument();
    });
  });

  it('filters jobs by cluster prop', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue(mockJobs);
    renderComponent('prod-cluster');

    await waitFor(() => {
      expect(screen.getByText('prod-cluster')).toBeInTheDocument();
      expect(screen.queryByText('staging-cluster')).not.toBeInTheDocument();
    });
  });

  it('shows all jobs when no cluster prop provided', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue(mockJobs);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('prod-cluster')).toBeInTheDocument();
      expect(screen.getByText('staging-cluster')).toBeInTheDocument();
    });
  });

  it('shows truncated job ID in monospace', async () => {
    vi.mocked(endpoints.jobsAPI.list).mockResolvedValue(mockJobs);
    renderComponent();

    await waitFor(() => {
      expect(screen.getByText('job-1111')).toBeInTheDocument();
    });
  });
});
