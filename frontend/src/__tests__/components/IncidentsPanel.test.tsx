import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import IncidentsPanel from '@/components/IncidentsPanel';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  incidentsAPI: {
    list: vi.fn(),
  },
}));

const mockEndpoints = endpoints as unknown as {
  incidentsAPI: { list: ReturnType<typeof vi.fn> };
};

function renderIncidents() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
  return render(
    <MemoryRouter>
      <QueryClientProvider client={queryClient}>
        <IncidentsPanel cluster="alpha" />
      </QueryClientProvider>
    </MemoryRouter>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('IncidentsPanel', () => {
  it('shows deterministic incident evidence when AI assessment is absent', async () => {
    mockEndpoints.incidentsAPI.list.mockResolvedValue({
      incidents: [{
        id: 1,
        cluster_name: 'alpha',
        node_hostname: 'alpha-1',
        metric: 'seconds_behind',
        kind: 'spike',
        severity: 'warning',
        score: 7.5,
        observed: 90,
        baseline: 2,
        unit: 's',
        description: 'replica lag spike',
        started_at: '2026-07-05T09:00:00Z',
        last_seen_at: '2026-07-05T10:00:00Z',
        active: true,
      }],
    });

    renderIncidents();

    expect(await screen.findByText('replica lag spike')).toBeInTheDocument();
    expect(screen.getByText('seconds_behind')).toBeInTheDocument();
    expect(screen.getByText('alpha-1')).toBeInTheDocument();
    expect(screen.queryByText(/AI assessment/)).not.toBeInTheDocument();
  });
});
