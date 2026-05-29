import React, { useEffect, useState } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import Layout from './components/Layout';
import ClusterSelector from './components/ClusterSelector';
import StatusDashboard from './components/StatusDashboard';
import NodeManagement from './components/NodeManagement';
import BinlogViewer from './components/BinlogViewer';
import QueryExecutor from './components/QueryExecutor';
import ReplicationPanel from './components/ReplicationPanel';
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

type ViewType = 'dashboard' | 'nodes' | 'binlog' | 'query' | 'replication';

function App() {
  const [currentView, setCurrentView] = useState<ViewType>('dashboard');
  const { isAuthenticated, user } = useAuthStore();
  const { selectedCluster } = useClusterStore();

  useEffect(() => {
    // Check authentication on mount
    const token = localStorage.getItem('authToken');
    if (token) {
      // Validate token with server
    }
  }, []);

  if (!isAuthenticated) {
    return (
      <div className="flex items-center justify-center h-screen bg-db-bg">
        <div className="text-center">
          <h1 className="text-3xl font-bold text-db-accent mb-4">dbctl</h1>
          <p className="text-db-muted mb-8">MySQL Cluster Control Panel</p>
          <button
            onClick={() => {
              // Open login modal/page
              window.location.href = '/login';
            }}
            className="px-4 py-2 bg-db-accent text-white rounded hover:opacity-90"
          >
            Sign In
          </button>
        </div>
      </div>
    );
  }

  return (
    <QueryClientProvider client={queryClient}>
      <Layout
        sidebarContent={
          <div className="flex flex-col h-full">
            <div className="logo p-4 border-b border-db-border">
              <h2 className="font-bold text-lg text-db-accent">dbctl</h2>
              <p className="text-xs text-db-muted">Cluster Manager</p>
            </div>

            <div className="flex-1 overflow-y-auto p-2">
              <ClusterSelector onClusterSelect={() => setCurrentView('dashboard')} />
            </div>

            <div className="border-t border-db-border p-2 text-xs text-db-muted">
              {user?.username} • {user?.role}
            </div>
          </div>
        }
        mainContent={
          <div className="flex flex-col h-full">
            {/* Top navigation */}
            <div className="flex items-center gap-4 p-4 border-b border-db-border bg-db-surface">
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
              </div>
            </div>

            {/* Content area */}
            <div className="flex-1 overflow-y-auto p-6 bg-db-bg">
              {!selectedCluster ? (
                <div className="flex items-center justify-center h-full text-center">
                  <div>
                    <p className="text-3xl mb-4">⚡</p>
                    <p className="text-db-muted">Select a cluster from the sidebar to begin</p>
                  </div>
                </div>
              ) : (
                <>
                  {currentView === 'dashboard' && <StatusDashboard cluster={selectedCluster} />}
                  {currentView === 'nodes' && <NodeManagement cluster={selectedCluster} />}
                  {currentView === 'binlog' && <BinlogViewer cluster={selectedCluster} />}
                  {currentView === 'query' && <QueryExecutor cluster={selectedCluster} />}
                  {currentView === 'replication' && <ReplicationPanel cluster={selectedCluster} />}
                </>
              )}
            </div>
          </div>
        }
      />
    </QueryClientProvider>
  );
}

export default App;
