import React, { lazy, Suspense, useEffect } from 'react';
import {
  Routes, Route, Navigate, NavLink,
  useNavigate, useParams, useSearchParams, Outlet,
} from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider, CssBaseline } from '@mui/material';
import { dbctlTheme } from './theme';
import Layout from './components/Layout';
import Login from './components/Login';
import ChangePassword from './components/ChangePassword';
import ClusterSelector from './components/ClusterSelector';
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
function AccessDenied({ required }: { required: Role }) {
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
function ClusterSchema()       { const { cluster } = useParams(); return <SchemaExplorer      cluster={cluster!} />; }
function ClusterAdvisor()      { const { cluster } = useParams(); return <PerformanceAdvisor  cluster={cluster!} />; }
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

// ─── Top navigation (cluster context) ────────────────────────────────────────
function ClusterTopNav({ cluster }: { cluster: string }) {
  const { user } = useAuthStore();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  const navCls = ({ isActive }: { isActive: boolean }) =>
    `px-3 py-1 rounded text-sm ${isActive
      ? 'bg-db-accent text-white'
      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'}`;

  const tabs: { label: string; path: string; minRole: Role; hideInReadOnly?: boolean }[] = [
    { label: 'Dashboard',   path: `/${cluster}/dashboard`,   minRole: 'viewer' },
    { label: 'Nodes',       path: `/${cluster}/nodes`,       minRole: 'viewer' },
    { label: 'Binlog',      path: `/${cluster}/binlog`,      minRole: 'dba' },
    { label: 'Replication', path: `/${cluster}/replication`, minRole: 'operator' },
    { label: 'Tasks',       path: `/${cluster}/jobs`,        minRole: 'operator' },
    { label: 'Schema',      path: `/${cluster}/schema`,      minRole: 'viewer' },
    { label: 'Advisor',     path: `/${cluster}/advisor`,     minRole: 'dba' },
    { label: 'Users',       path: `/${cluster}/users`,       minRole: 'operator', hideInReadOnly: true },
    { label: 'Audit',       path: `/${cluster}/audit`,       minRole: 'admin' },
  ];

  const visibleTabs = tabs.filter(t => hasRole(user?.role, t.minRole) && (writeMode || !t.hideInReadOnly));

  return (
    <div className="flex items-center gap-4 p-4 border-b border-db-border bg-db-surface flex-shrink-0">
      <h1 className="text-lg font-semibold flex-1">{cluster}</h1>
      <div className="flex gap-2 flex-wrap">
        {visibleTabs.map(t => (
          <NavLink key={t.path} to={t.path} className={navCls}>{t.label}</NavLink>
        ))}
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
      <ClusterTopNav cluster={cluster} />
      <MonitorUserBanner cluster={cluster} />
      <div className="flex-1 overflow-y-auto p-6 bg-db-bg">
        <Outlet />
      </div>
    </>
  );
}

// ─── App shell — sidebar layout (wraps all authenticated routes) ─────────────
function AppShell() {
  const { user, logout } = useAuthStore();
  const navigate = useNavigate();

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

          <div className="flex-1 overflow-y-auto p-2">
            <ClusterSelector />
          </div>

          <div className="border-t border-db-border p-3 space-y-2">
            <div className="text-xs text-db-muted">
              {user?.username} • {user?.role}
            </div>
            <NavLink to="/profile" className={({ isActive }) => sidebarNavCls(isActive)}>
              👤 Profile
            </NavLink>
            {hasRole(user?.role, 'admin') && (
              <NavLink to="/settings" className={({ isActive }) => sidebarNavCls(isActive)}>
                ⚙ Settings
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
                <Route path="nodes"       element={<ClusterNodes />} />
                <Route path="binlog"      element={<ClusterBinlog />} />
                <Route path="replication" element={<ClusterReplication />} />
                <Route path="jobs"        element={<ClusterJobs />} />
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
