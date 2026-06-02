import { useEffect, useState } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider, CssBaseline } from '@mui/material';
import { dbctlTheme } from './theme';
import Layout from './components/Layout';
import Login from './components/Login';
import ClusterSelector from './components/ClusterSelector';
import StatusDashboard from './components/StatusDashboard';
import NodeManagement from './components/NodeManagement';
import BinlogViewer from './components/BinlogViewer';
import QueryExecutor from './components/QueryExecutor';
import ReplicationPanel from './components/ReplicationPanel';
import TasksPanel from './components/TasksPanel';
import { VariablesEditor } from './components/VariablesEditor';
import { ProcessList } from './components/ProcessList';
import { SchemaExplorer } from './components/SchemaExplorer';
import { SlowQueryAnalyzer } from './components/SlowQueryAnalyzer';
import { PerformanceAdvisor } from './components/PerformanceAdvisor';
import { UserManagement } from './components/UserManagement';
import { AuditLog } from './components/AuditLog';
import SettingsPage from './pages/SettingsPage';
import Logo from './components/Logo';
import { useAuthStore } from './stores/auth';
import { useClusterStore } from './stores/cluster';
import './styles/globals.css';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10 * 1000,
      refetchInterval: 30 * 1000,
    },
  },
});

type ViewType = 'dashboard' | 'nodes' | 'binlog' | 'query' | 'replication' | 'jobs' | 'variables' | 'processlist' | 'schema' | 'slowqueries' | 'advisor' | 'users' | 'audit' | 'settings';

function App() {
  const [currentView, setCurrentView] = useState<ViewType>('dashboard');
  const { isAuthenticated, user, clearAuth } = useAuthStore();
  const { selectedCluster } = useClusterStore();

  useEffect(() => {
    const token = localStorage.getItem('authToken');
    if (token) {
      // Token present — auth state already initialized from localStorage in Zustand store
    }
  }, []);

  useEffect(() => {
    const handler = (e: Event) => {
      const view = (e as CustomEvent<ViewType>).detail;
      setCurrentView(view);
    };
    window.addEventListener('dbctl:navigate', handler);
    return () => window.removeEventListener('dbctl:navigate', handler);
  }, []);

  if (!isAuthenticated) {
    return <Login />;
  }

  return (
    <ThemeProvider theme={dbctlTheme}>
      <CssBaseline enableColorScheme />
    <QueryClientProvider client={queryClient}>
      <Layout
        sidebarContent={
          <div className="flex flex-col h-full">
            <div className="logo p-4 border-b border-db-border">
              <Logo size={28} variant="full" />
              <p className="text-xs text-db-muted mt-1">MySQL Cluster Control</p>
            </div>

            <div className="flex-1 overflow-y-auto p-2">
              <ClusterSelector onClusterSelect={() => setCurrentView('dashboard')} />
            </div>

            <div className="border-t border-db-border p-3 space-y-2">
              <button
                onClick={() => setCurrentView('settings')}
                className={`w-full px-3 py-1 rounded text-xs font-medium transition-colors flex items-center gap-1.5 ${
                  currentView === 'settings'
                    ? 'bg-db-accent text-white'
                    : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                }`}
              >
                ⚙ Settings
              </button>
              <div className="text-xs text-db-muted">
                {user?.username} • {user?.role}
              </div>
              <button
                onClick={() => clearAuth()}
                className="w-full px-3 py-1 rounded text-xs font-medium bg-db-border text-db-text hover:bg-db-danger hover:text-white transition-colors"
              >
                Sign Out
              </button>
            </div>
          </div>
        }
        mainContent={
          <div className="flex flex-col h-full">
            {/* Top navigation (hidden in settings view) */}
            {currentView !== 'settings' && <div className="flex items-center gap-4 p-4 border-b border-db-border bg-db-surface">
              <h1 className="text-lg font-semibold flex-1">
                {selectedCluster || 'Select a cluster'}
              </h1>
              <div className="flex gap-2">
                <button
                  onClick={() => setCurrentView('dashboard')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'dashboard'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Dashboard
                </button>
                <button
                  onClick={() => setCurrentView('nodes')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'nodes'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Nodes
                </button>
                <button
                  onClick={() => setCurrentView('binlog')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'binlog'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Binlog
                </button>
                <button
                  onClick={() => setCurrentView('query')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'query'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Query
                </button>
                <button
                  onClick={() => setCurrentView('replication')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'replication'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Replication
                </button>
                <button
                  onClick={() => setCurrentView('jobs')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'jobs'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Tasks
                </button>
                <button
                  onClick={() => setCurrentView('variables')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'variables'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Variables
                </button>
                <button
                  onClick={() => setCurrentView('processlist')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'processlist'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Process
                </button>
                <button
                  onClick={() => setCurrentView('schema')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'schema'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Schema
                </button>
                <button
                  onClick={() => setCurrentView('slowqueries')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'slowqueries'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Slow Queries
                </button>
                <button
                  onClick={() => setCurrentView('advisor')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'advisor'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Advisor
                </button>
                <button
                  onClick={() => setCurrentView('users')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'users'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Users
                </button>
                <button
                  onClick={() => setCurrentView('audit')}
                  className={`px-3 py-1 rounded text-sm ${
                    currentView === 'audit'
                      ? 'bg-db-accent text-white'
                      : 'bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20'
                  }`}
                >
                  Audit
                </button>
              </div>
            </div>}

            {/* Content area */}
            <div className="flex-1 overflow-y-auto p-6 bg-db-bg">
              {currentView === 'settings' ? (
                <SettingsPage />
              ) : !selectedCluster ? (
                <div className="flex items-center justify-center h-full text-center">
                  <div>
                    <p className="text-3xl mb-4">⚡</p>
                    <p className="text-db-muted">Select a cluster from the sidebar to begin</p>
                    <p className="text-xs text-db-muted mt-2">
                      No clusters? Go to{' '}
                      <button
                        onClick={() => setCurrentView('settings')}
                        className="text-db-accent underline"
                      >
                        Settings → Clusters
                      </button>{' '}
                      to add one.
                    </p>
                  </div>
                </div>
              ) : (
                <>
                  {currentView === 'dashboard' && <StatusDashboard cluster={selectedCluster} />}
                  {currentView === 'nodes' && <NodeManagement cluster={selectedCluster} />}
                  {currentView === 'binlog' && <BinlogViewer cluster={selectedCluster} />}
                  {currentView === 'query' && <QueryExecutor cluster={selectedCluster} />}
                  {currentView === 'replication' && <ReplicationPanel cluster={selectedCluster} />}
                  {currentView === 'jobs' && <TasksPanel cluster={selectedCluster} />}
                  {currentView === 'variables' && <VariablesEditor cluster={selectedCluster} />}
                  {currentView === 'processlist' && <ProcessList cluster={selectedCluster} />}
                  {currentView === 'schema' && <SchemaExplorer cluster={selectedCluster} />}
                  {currentView === 'slowqueries' && <SlowQueryAnalyzer cluster={selectedCluster} />}
                  {currentView === 'advisor' && <PerformanceAdvisor cluster={selectedCluster} />}
                  {currentView === 'users' && <UserManagement cluster={selectedCluster} />}
                  {currentView === 'audit' && <AuditLog />}
                </>
              )}
            </div>
          </div>
        }
      />
    </QueryClientProvider>
    </ThemeProvider>
  );
}

export default App;
