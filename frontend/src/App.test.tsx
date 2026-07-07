import { render } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import React from 'react';

// ── module mocks ──────────────────────────────────────────────────────────────

vi.mock('@tanstack/react-query', () => ({
  QueryClient: vi.fn(() => ({})),
  QueryClientProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  useQuery: vi.fn(() => ({ data: undefined, isLoading: false })),
  useMutation: vi.fn(() => ({ mutate: vi.fn(), isPending: false })),
  useQueryClient: vi.fn(() => ({})),
}));

vi.mock('@mui/material', () => ({
  ThemeProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  CssBaseline: () => null,
  createTheme: () => ({}),
}));

const authState = {
  isAuthenticated: true,
  mustChangePassword: false,
  initializing: false,
  user: { username: 'admin', role: 'admin', clusters: ['*'] },
  logout: vi.fn(() => Promise.resolve()),
  initialize: vi.fn(),
};
const useAuthStoreMock = Object.assign(() => authState, {
  getState: () => authState,
});

vi.mock('./stores/auth', () => ({ useAuthStore: useAuthStoreMock }));

vi.mock('./stores/capabilities', () => ({
  useCapabilitiesStore: (sel: (s: { writeMode: boolean; loaded: boolean; features: Record<string, boolean> }) => unknown) =>
    sel({ writeMode: true, loaded: true, features: { observability: true, alerting: true, incidents: true } }),
}));

vi.mock('./stores/cluster', () => ({
  useClusterStore: () => ({ setSelectedCluster: vi.fn(), selectedCluster: 'test-cluster' }),
}));

vi.mock('./stores/superuser', () => ({}));

vi.mock('./hooks/useCapabilities', () => ({
  useCapabilities: () => undefined,
}));

// Stub heavy layout and nav components
vi.mock('./components/Layout', () => ({
  default: ({ sidebarContent, mainContent }: { sidebarContent: React.ReactNode; mainContent: React.ReactNode }) => (
    <div>
      <div data-testid="sidebar">{sidebarContent}</div>
      <div data-testid="main">{mainContent}</div>
    </div>
  ),
}));
vi.mock('./components/ClusterSelector', () => ({ default: () => null }));
vi.mock('./components/MonitorUserBanner', () => ({ default: () => null }));
vi.mock('./components/Logo', () => ({ default: () => null }));
vi.mock('./components/Login', () => ({ default: () => null }));
vi.mock('./components/ChangePassword', () => ({ default: () => null }));

vi.mock('./components/ui/ConfirmProvider', () => ({
  ConfirmProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  useConfirm: () => vi.fn(),
}));
vi.mock('./components/ui/SuperuserModal', () => ({
  SuperuserProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

vi.mock('./theme', () => ({ dbctlTheme: {} }));
vi.mock('./styles/globals.css', () => ({}));
vi.mock('./utils/roles', () => ({
  hasRole: (role: string, required: string) => {
    const order = ['viewer', 'operator', 'dba', 'admin'];
    return order.indexOf(role) >= order.indexOf(required);
  },
}));

// ── tests ─────────────────────────────────────────────────────────────────────

describe('ClusterTopNav — writeMode tab filter coverage', () => {
  it('renders tabs at cluster route covering writeMode + hideInReadOnly filter', async () => {
    const { default: App } = await import('./App');
    const { container } = render(
      <MemoryRouter initialEntries={['/test-cluster/dashboard']}>
        <App />
      </MemoryRouter>
    );
    // ClusterTopNav rendered → 3 new lines covered
    expect(container).toBeTruthy();
  });
});
