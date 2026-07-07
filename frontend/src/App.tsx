import React, { lazy, Suspense, useEffect } from 'react';
import {
  Routes, Route, Navigate, NavLink,
  useNavigate, useParams, useSearchParams, Outlet, useLocation,
} from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider, CssBaseline } from '@mui/material';
import {
  Activity, BarChart3, Bell, ClipboardList, Database, FileClock,
  Gauge, GitBranch, HardDrive, History, ListChecks, ScrollText,
  SearchCode, Settings, Shield, TerminalSquare, UserCog, UserRound,
  type LucideIcon,
} from 'lucide-react';
import { dbctlTheme } from './theme';
import Layout from './components/Layout';
import Login from './components/Login';
import ChangePassword from './components/ChangePassword';
import TopClusterPicker from './components/TopClusterPicker';
import MonitorUserBanner from './components/MonitorUserBanner';
import Logo from './components/Logo';
import { useAuthStore } from './stores/auth';
import { useClusterStore } from './stores/cluster';
import { PrivateRoute } from './routes/PrivateRoute';
import { ConfirmProvider } from './components/ui/ConfirmProvider';
import { SuperuserProvider } from './components/ui/SuperuserModal';
import { useCapabilities } from './hooks/useCapabilities';
import { useCapabilitiesStore } from './stores/capabilities';
import './styles/globals.css';
import { hasRole, type Role } from './utils/roles';
// Register superuser store getter with API client on import.
import './stores/superuser';

// ─── Lazy pages ──────────────────────────────────────────────────────────────
const StatusDashboard   = lazy(() => import('./components/StatusDashboard'));
const NodeManagement    = lazy(() => import('./components/NodeManagement'));
const BinlogViewer      = lazy(() => import('./components/BinlogViewer'));
const QueryExecutor     = lazy(() => import('./components/QueryExecutor'));
const ReplicationPanel  = lazy(() => import('./components/ReplicationPanel'));
const TasksPanel        = lazy(() => import('./components/TasksPanel'));
const InsightDashboard  = lazy(() => import('./components/InsightDashboard'));
const ReportsPanel      = lazy(() => import('./components/ReportsPanel'));
const IncidentsPanel    = lazy(() => import('./components/IncidentsPanel'));
const AlertingPanel     = lazy(() => import('./components/AlertingPanel'));
const VariablesEditor   = lazy(() => import('./components/VariablesEditor').then(m => ({ default: m.VariablesEditor })));
const ProcessList       = lazy(() => import('./components/ProcessList').then(m => ({ default: m.ProcessList })));
const SchemaExplorer    = lazy(() => import('./components/SchemaExplorer').then(m => ({ default: m.SchemaExplorer })));
const PerformanceAdvisor= lazy(() => import('./components/PerformanceAdvisor').then(m => ({ default: m.PerformanceAdvisor })));
const UserManagement    = lazy(() => import('./components/UserManagement').then(m => ({ default: m.UserManagement })));
const AuditLog          = lazy(() => import('./components/AuditLog').then(m => ({ default: m.AuditLog })));
const SettingsPage      = lazy(() => import('./pages/SettingsPage'));
const ProfilePage       = lazy(() => import('./pages/ProfilePage'));

// ─── QueryClient ─────────────────────────────────────────────────────────────
const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10 * 1000,
      refetchInterval: 30 * 1000,
    },
  },
});

// ─── Access denied placeholder ───────────────────────────────────────────────
function AccessDenied({ required }: { required: string }) {
  return (
    <div className="flex items-center justify-center h-full">
      <div className="text-center">
        <p className="text-2xl mb-2">🔒</p>
        <p className="text-db-muted text-sm">Access denied. Requires <code>{required}</code> role.</p>
      </div>
    </div>
  );
}

// ─── Cluster-page route wrappers ─────────────────────────────────────────────
// Each wrapper extracts the cluster param and any optional search params,
// then passes them as props to the real component.

function ClusterDashboard()    { const { cluster } = useParams(); return <StatusDashboard    cluster={cluster!} />; }
function ClusterNodes()        { const { cluster } = useParams(); return <NodeManagement      cluster={cluster!} />; }
function ClusterBinlog()       { const { cluster } = useParams(); return <BinlogViewer        cluster={cluster!} />; }
function ClusterReplication() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  if (!hasRole(user?.role, 'operator')) return <AccessDenied required="operator" />;
  return <ReplicationPanel cluster={cluster!} />;
}

function ClusterJobs() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  if (!hasRole(user?.role, 'operator')) return <AccessDenied required="operator" />;
  return <TasksPanel cluster={cluster!} />;
}
function ClusterInsights() {
  const { cluster } = useParams();
  const features = useCapabilitiesStore((s) => s.features);
  if (!features.observability) return <AccessDenied required="observability module" />;
  return <InsightDashboard cluster={cluster!} />;
}
function ClusterReports() {
  const { cluster } = useParams();
  const features = useCapabilitiesStore((s) => s.features);
  if (!features.observability) return <AccessDenied required="observability module" />;
  return <ReportsPanel cluster={cluster!} />;
}
function ClusterIncidents() {
  const { cluster } = useParams();
  const features = useCapabilitiesStore((s) => s.features);
  if (!features.incidents) return <AccessDenied required="incidents module" />;
  return <IncidentsPanel cluster={cluster!} />;
}
function ClusterAlerting() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  const features = useCapabilitiesStore((s) => s.features);
  if (!features.alerting) return <AccessDenied required="alerting module" />;
  if (!hasRole(user?.role, 'viewer')) return <AccessDenied required="viewer" />;
  return <AlertingPanel cluster={cluster!} />;
}
function ClusterSchema()       { const { cluster } = useParams(); return <SchemaExplorer      cluster={cluster!} />; }
function ClusterAdvisor() {
  const { cluster } = useParams();
  const [searchParams] = useSearchParams();
  return <PerformanceAdvisor cluster={cluster!} initialHostname={searchParams.get('hostname') ?? undefined} />;
}
function ClusterUsers() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  if (!hasRole(user?.role, 'operator')) return <AccessDenied required="operator" />;
  return <UserManagement cluster={cluster!} />;
}

function ClusterAudit() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  if (!hasRole(user?.role, 'admin')) return <AccessDenied required="admin" />;
  return <AuditLog cluster={cluster} />;
}

function ClusterQuery() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  const [searchParams] = useSearchParams();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  if (!writeMode) return <AccessDenied required="write mode" />;
  if (!hasRole(user?.role, 'dba')) return <AccessDenied required="dba" />;
  return <QueryExecutor cluster={cluster!} initialHostname={searchParams.get('hostname') ?? undefined} />;
}

function ClusterVariables() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  const [searchParams] = useSearchParams();
  if (!hasRole(user?.role, 'dba')) return <AccessDenied required="dba" />;
  return <VariablesEditor cluster={cluster!} initialHostname={searchParams.get('hostname') ?? undefined} />;
}

function ClusterProcessList() {
  const { cluster } = useParams();
  const { user } = useAuthStore();
  const [searchParams] = useSearchParams();
  if (!hasRole(user?.role, 'operator')) return <AccessDenied required="operator" />;
  return <ProcessList cluster={cluster!} initialHostname={searchParams.get('hostname') ?? undefined} />;
}

type ClusterNavItem = {
  label: string;
  path: string;
  minRole: Role;
  icon: LucideIcon;
  hideInReadOnly?: boolean;
  feature?: string;
};

type ClusterNavGroup = {
  label: string;
  items: ClusterNavItem[];
};

const clusterNavGroups = (cluster: string): ClusterNavGroup[] => [
  {
    label: 'Overview',
    items: [
      { label: 'Dashboard', path: `/${cluster}/dashboard`, minRole: 'viewer', icon: Gauge },
    ],
  },
  {
    label: 'Insights',
    items: [
      { label: 'Statistics', path: `/${cluster}/insights`, minRole: 'viewer', icon: BarChart3, feature: 'observability' },
      { label: 'Advisor', path: `/${cluster}/advisor`, minRole: 'dba', icon: Activity },
      { label: 'Alerting', path: `/${cluster}/alerting`, minRole: 'viewer', icon: Bell, feature: 'alerting' },
      { label: 'Reports', path: `/${cluster}/reports`, minRole: 'viewer', icon: FileClock, feature: 'observability' },
      { label: 'Incidents', path: `/${cluster}/incidents`, minRole: 'viewer', icon: Shield, feature: 'incidents' },
    ],
  },
  {
    label: 'Operations',
    items: [
      { label: 'Nodes', path: `/${cluster}/nodes`, minRole: 'viewer', icon: HardDrive },
      { label: 'Replication', path: `/${cluster}/replication`, minRole: 'operator', icon: GitBranch },
      { label: 'Binlog', path: `/${cluster}/binlog`, minRole: 'dba', icon: History },
      { label: 'Jobs', path: `/${cluster}/jobs`, minRole: 'operator', icon: ListChecks },
      { label: 'Schema', path: `/${cluster}/schema`, minRole: 'viewer', icon: Database },
      { label: 'Processlist', path: `/${cluster}/processlist`, minRole: 'operator', icon: ClipboardList },
      { label: 'Variables', path: `/${cluster}/variables`, minRole: 'dba', icon: TerminalSquare },
      { label: 'Query', path: `/${cluster}/query`, minRole: 'dba', icon: SearchCode, hideInReadOnly: true },
    ],
  },
  {
    label: 'Access',
    items: [
      { label: 'Users', path: `/${cluster}/users`, minRole: 'operator', icon: UserCog, hideInReadOnly: true },
      { label: 'Audit', path: `/${cluster}/audit`, minRole: 'admin', icon: ScrollText },
    ],
  },
];

function ClusterSideNav({ cluster }: { cluster: string }) {
  const { user } = useAuthStore();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  const features = useCapabilitiesStore((s) => s.features);
  const visibleGroups = clusterNavGroups(cluster)
    .map((group) => ({
      ...group,
      items: group.items.filter((item) =>
        hasRole(user?.role, item.minRole) &&
        (writeMode || !item.hideInReadOnly) &&
        (!item.feature || !!features?.[item.feature])
      ),
    }))
    .filter((group) => group.items.length > 0);

  return (
    <div className="px-2 pb-3 space-y-4">
      <div className="px-2">
        <div className="text-[10px] uppercase tracking-wide text-db-muted">Cluster Modules</div>
        <div className="text-sm font-semibold text-db-text truncate mt-1" title={cluster}>{cluster}</div>
      </div>
      {visibleGroups.map((group) => (
        <div key={group.label}>
          <div className="px-2 mb-1 text-[10px] uppercase tracking-wide text-db-muted">{group.label}</div>
          <div className="space-y-1">
            {group.items.map((item) => {
              const Icon = item.icon;
              return (
                <NavLink
                  key={item.path}
                  to={item.path}
                  className={({ isActive }) =>
                    `flex items-center gap-2 px-2.5 py-2 rounded text-xs font-medium transition-colors ${
                      isActive
                        ? 'bg-db-accent/20 text-db-accent border-l-2 border-db-accent'
                        : 'text-db-text hover:bg-db-border border-l-2 border-transparent'
                    }`
                  }
                >
                  <Icon size={15} strokeWidth={1.8} />
                  <span className="truncate">{item.label}</span>
                </NavLink>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

function visibleClusterSections(userRole: Role | undefined, writeMode: boolean, features: Record<string, boolean>) {
  return clusterNavGroups('__cluster__')
    .flatMap((group) => group.items)
    .filter((item) =>
      hasRole(userRole, item.minRole) &&
      (writeMode || !item.hideInReadOnly) &&
      (!item.feature || !!features?.[item.feature])
    )
    .map((item) => item.path.split('/')[2])
    .filter(Boolean);
}

function AppTopBar() {
  const { cluster } = useParams<{ cluster?: string }>();
  const location = useLocation();
  const { user } = useAuthStore();
  const features = useCapabilitiesStore((s) => s.features);
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  const title = cluster || (location.pathname.startsWith('/settings') ? 'Settings' : location.pathname.startsWith('/profile') ? 'Profile' : 'dbctl');
  const allowedSections = visibleClusterSections(user?.role, writeMode, features);

  return (
    <div className="flex items-center gap-3 px-4 py-2 border-b border-db-border bg-db-surface flex-shrink-0 flex-wrap">
      <div className="min-w-0 flex-1">
        <div className="text-[11px] text-db-muted">Database Control Plane</div>
        <div className="text-base font-semibold text-db-text truncate">{title}</div>
      </div>
      <TopClusterPicker allowedSections={allowedSections} />
      <div className="hidden md:flex items-center gap-2">
        <span className={`px-2 py-1 rounded text-[11px] border ${writeMode ? 'border-green-800 text-green-300 bg-green-900/20' : 'border-yellow-800 text-yellow-300 bg-yellow-900/20'}`}>
          {writeMode ? 'write enabled' : 'read only'}
        </span>
        {features?.observability && <span className="px-2 py-1 rounded text-[11px] border border-blue-900 text-blue-300 bg-blue-900/20">observability</span>}
      </div>
    </div>
  );
}

// ─── Cluster shell — scope guard + top nav + child outlet ────────────────────
function ClusterShell() {
  const { cluster } = useParams<{ cluster: string }>();
  const { user } = useAuthStore();
  const { setSelectedCluster } = useClusterStore();

  const inScope = user?.clusters.includes('*') || user?.clusters.includes(cluster ?? '');

  useEffect(() => {
    if (cluster && inScope) setSelectedCluster(cluster);
  }, [cluster, inScope, setSelectedCluster]);

  if (!cluster || !inScope) {
    return <Navigate to="/" replace />;
  }

  return (
    <>
      <MonitorUserBanner cluster={cluster} />
      <div className="flex-1 overflow-y-auto p-4 md:p-6 bg-db-bg">
        <Outlet />
      </div>
    </>
  );
}

// ─── App shell — sidebar layout (wraps all authenticated routes) ─────────────
function AppShell() {
  const { user, logout } = useAuthStore();
  const { cluster } = useParams<{ cluster?: string }>();
  const { selectedCluster } = useClusterStore();
  const navigate = useNavigate();
  const activeCluster = cluster ?? selectedCluster;

  const sidebarNavCls = (active: boolean) =>
    `w-full px-3 py-1 rounded text-xs font-medium transition-colors flex items-center gap-1.5 ${
      active
        ? 'bg-db-accent text-white'
        : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
    }`;

  return (
    <Layout
      sidebarContent={
        <div className="flex flex-col h-full">
          <div className="logo p-4 border-b border-db-border">
            <Logo size={28} variant="full" />
            <p className="text-xs text-db-muted mt-1">MySQL Cluster Control</p>
          </div>

          <div className="flex-1 overflow-y-auto p-2 pt-4">
            {activeCluster && (
              <div>
                <ClusterSideNav cluster={activeCluster} />
              </div>
            )}
          </div>

          <div className="border-t border-db-border p-3 space-y-2">
            <div className="text-xs text-db-muted">
              {user?.username} • {user?.role}
            </div>
            <NavLink to="/profile" className={({ isActive }) => sidebarNavCls(isActive)}>
              <UserRound size={14} /> Profile
            </NavLink>
            {hasRole(user?.role, 'admin') && (
              <NavLink to="/settings" className={({ isActive }) => sidebarNavCls(isActive)}>
                <Settings size={14} /> Settings
              </NavLink>
            )}
            <button
              id="logout-btn"
              onClick={() => logout().then(() => navigate('/login'))}
              className="w-full px-3 py-1 rounded text-xs font-medium bg-db-border text-db-text hover:bg-db-danger hover:text-white transition-colors"
            >
              Sign Out
            </button>
          </div>
        </div>
      }
      mainContent={
        <div className="flex flex-col h-full">
          <AppTopBar />
          <Suspense fallback={<div className="flex items-center justify-center h-full"><div className="text-db-muted text-sm">Loading…</div></div>}>
            <Outlet />
          </Suspense>
        </div>
      }
    />
  );
}

// ─── Admin-only route wrapper ─────────────────────────────────────────────────
function AdminRoute({ children }: { children: React.ReactNode }) {
  const { user } = useAuthStore();
  return hasRole(user?.role, 'admin') ? <>{children}</> : <AccessDenied required="admin" />;
}

// ─── Index redirect — go to last cluster or welcome ───────────────────────────
function IndexRedirect() {
  const { selectedCluster } = useClusterStore();
  if (selectedCluster) {
    return <Navigate to={`/${selectedCluster}/dashboard`} replace />;
  }
  return (
    <div className="flex items-center justify-center h-full text-center">
      <div>
        <p className="text-3xl mb-4">⚡</p>
        <p className="text-db-muted">Select a cluster from the sidebar to begin</p>
        <p className="text-xs text-db-muted mt-2">
          No clusters?{' '}
          <NavLink to="/settings" className="text-db-accent underline">
            Settings → Clusters
          </NavLink>{' '}
          to add one.
        </p>
      </div>
    </div>
  );
}

// ─── Login route (redirect away if already authenticated) ────────────────────
function LoginRoute() {
  const { isAuthenticated, initializing } = useAuthStore();
  const navigate = useNavigate();

  useEffect(() => {
    if (!initializing && isAuthenticated) {
      navigate('/', { replace: true });
    }
  }, [isAuthenticated, initializing, navigate]);

  // Render the login form immediately — even while the auth store is still
  // initializing — so the form is always present in the DOM (a blank page here
  // made the DAST browser scanner report "login form not found"). Once init
  // resolves, the effect above redirects an already-authenticated user away.
  if (isAuthenticated) return null;
  return <Login />;
}

// ─── Change-password route ────────────────────────────────────────────────────
function ChangePasswordRoute() {
  const { isAuthenticated, initializing } = useAuthStore();
  if (initializing) return null;
  if (!isAuthenticated) return <Navigate to="/login" replace />;
  return <ChangePassword forced />;
}

// ─── Root component ───────────────────────────────────────────────────────────
function AppInit() {
  useCapabilities();
  return null;
}

export default function App() {
  useEffect(() => {
    useAuthStore.getState().initialize();
  }, []);

  return (
    <ThemeProvider theme={dbctlTheme}>
      <CssBaseline enableColorScheme />
      <QueryClientProvider client={queryClient}>
        <ConfirmProvider>
        <SuperuserProvider>
        <AppInit />
        <Routes>
          {/* Public routes */}
          <Route path="/login" element={<LoginRoute />} />
          <Route path="/change-password" element={<ChangePasswordRoute />} />

          {/* Authenticated routes */}
          <Route element={<PrivateRoute />}>
            <Route element={<AppShell />}>
              <Route index element={<IndexRedirect />} />
              <Route path="settings" element={<AdminRoute><SettingsPage /></AdminRoute>} />
              <Route path="profile" element={<ProfilePage />} />
              {/* Accounts & Teams are now tabs inside Settings. Redirect old paths. */}
              <Route path="accounts" element={<Navigate to="/settings" replace />} />
              <Route path="teams" element={<Navigate to="/settings" replace />} />
              <Route path="teams/:id" element={<Navigate to="/settings" replace />} />

              {/* Cluster-scoped routes */}
              <Route path=":cluster" element={<ClusterShell />}>
                <Route index element={<Navigate to="dashboard" replace />} />
                <Route path="dashboard"   element={<ClusterDashboard />} />
                <Route path="insights"    element={<ClusterInsights />} />
                <Route path="nodes"       element={<ClusterNodes />} />
                <Route path="binlog"      element={<ClusterBinlog />} />
                <Route path="replication" element={<ClusterReplication />} />
                <Route path="jobs"        element={<ClusterJobs />} />
                <Route path="reports"     element={<ClusterReports />} />
                <Route path="alerting"    element={<ClusterAlerting />} />
                <Route path="incidents"   element={<ClusterIncidents />} />
                <Route path="schema"      element={<ClusterSchema />} />
                <Route path="advisor"     element={<ClusterAdvisor />} />
                <Route path="users"       element={<ClusterUsers />} />
                <Route path="audit"       element={<ClusterAudit />} />
                <Route path="query"       element={<ClusterQuery />} />
                <Route path="variables"   element={<ClusterVariables />} />
                <Route path="processlist" element={<ClusterProcessList />} />
              </Route>
            </Route>
          </Route>
        </Routes>
        </SuperuserProvider>
        </ConfirmProvider>
      </QueryClientProvider>
    </ThemeProvider>
  );
}
