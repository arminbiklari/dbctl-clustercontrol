import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import AlertingPanel from '@/components/AlertingPanel';
import * as endpoints from '@/api/endpoints';

vi.mock('@/api/endpoints', () => ({
  alertingAPI: {
    catalog: vi.fn(),
    ruleContactPoints: vi.fn(),
    rules: vi.fn(),
    events: vi.fn(),
    notifications: vi.fn(),
    createRule: vi.fn(),
    updateRule: vi.fn(),
    deleteRule: vi.fn(),
  },
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { username: 'ops', role: 'operator', clusters: ['alpha'] },
  }),
}));

const mock = endpoints as unknown as {
  alertingAPI: Record<string, ReturnType<typeof vi.fn>>;
};

function renderPanel() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <AlertingPanel cluster="alpha" />
    </QueryClientProvider>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  mock.alertingAPI.catalog.mockResolvedValue([
    { rule_type: 'metric_threshold', label: 'Metric threshold', metrics: [
      { key: 'replica_lag', label: 'Replica lag', description: 'lag', unit: 's' },
    ] },
    { rule_type: 'incident_threshold', label: 'Incident threshold', metrics: [
      { key: 'active_incidents', label: 'Active incidents', description: 'incidents', unit: 'events' },
    ] },
    { rule_type: 'query_advisor', label: 'Query advisor', metrics: [
      { key: 'slow_query_max_latency_ms', label: 'Slow query max latency', description: 'slow', unit: 'ms' },
    ] },
    { rule_type: 'report_delivery', label: 'Report delivery', metrics: [] },
  ]);
  mock.alertingAPI.ruleContactPoints.mockResolvedValue([
    { id: 'cp1', name: 'Mattermost', kind: 'mattermost', config: {}, secret_set: true, enabled: true, created_at: '', updated_at: '' },
  ]);
  mock.alertingAPI.rules.mockResolvedValue([]);
  mock.alertingAPI.events.mockResolvedValue([]);
  mock.alertingAPI.notifications.mockResolvedValue([]);
});

describe('AlertingPanel', () => {
  it('shows dependent metrics for selected rule type', async () => {
    renderPanel();
    fireEvent.click(await screen.findByRole('button', { name: /create rule/i }));

    fireEvent.change(screen.getByDisplayValue('Metric threshold'), { target: { value: 'query_advisor' } });

    expect(screen.getByDisplayValue('Slow query max latency')).toBeInTheDocument();
    expect(screen.queryByText('Replica lag')).not.toBeInTheDocument();
  });

  it('hides threshold fields for report delivery rules', async () => {
    renderPanel();
    fireEvent.click(await screen.findByRole('button', { name: /create rule/i }));

    fireEvent.change(screen.getByDisplayValue('Metric threshold'), { target: { value: 'report_delivery' } });

    expect(screen.getByText(/no threshold needed/i)).toBeInTheDocument();
    expect(screen.queryByText(/^Threshold/)).not.toBeInTheDocument();
  });
});
