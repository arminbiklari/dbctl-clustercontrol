import { useState, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { clustersAPI } from '@/api/endpoints';
import { useClusterStore } from '@/stores/cluster';
import { useAuthStore } from '@/stores/auth';
import Search from '@mui/icons-material/Search';

interface ClusterSelectorProps {
  onClusterSelect?: () => void;
}

function ClusterSelector({ onClusterSelect }: ClusterSelectorProps) {
  const [searchTerm, setSearchTerm] = useState('');
  const { data: clusters = [], isLoading } = useQuery({
    queryKey: ['clusters'],
    queryFn: async () => {
      const response = await clustersAPI.list();
      return response || [];
    },
  });

  const { selectedCluster, setSelectedCluster } = useClusterStore();
  const { user } = useAuthStore();

  const accessibleClusters = useMemo(() => {
    // Admins and DBAs can see every cluster; other roles are limited to
    // the clusters explicitly granted to them.
    if (user?.role === 'admin' || user?.role === 'dba') {
      return clusters;
    }
    return clusters.filter((c) => user?.clusters.includes(c.name));
  }, [clusters, user]);

  const filteredClusters = useMemo(() => {
    return accessibleClusters.filter((c) =>
      c.name.toLowerCase().includes(searchTerm.toLowerCase())
    );
  }, [accessibleClusters, searchTerm]);

  const handleClusterSelect = (clusterName: string) => {
    setSelectedCluster(clusterName);
    onClusterSelect?.();
  };

  if (isLoading) {
    return (
      <div className="p-4 text-center">
        <div className="text-db-muted text-sm">Loading clusters...</div>
      </div>
    );
  }

  if (accessibleClusters.length === 0) {
    return (
      <div className="p-4 text-center">
        <div className="text-db-muted text-sm">No clusters available</div>
      </div>
    );
  }

  return (
    <div className="space-y-3">
      {/* Search */}
      <div className="relative px-2">
        <Search className="absolute left-4 top-2.5 w-4 h-4 text-db-muted" />
        <input
          type="text"
          placeholder="Search clusters..."
          value={searchTerm}
          onChange={(e) => setSearchTerm(e.target.value)}
          className="w-full pl-9 pr-3 py-2 rounded text-sm bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
        />
      </div>

      {/* Cluster list */}
      <div className="space-y-1">
        {filteredClusters.map((cluster) => (
          <button
            key={cluster.name}
            onClick={() => handleClusterSelect(cluster.name)}
            className={`w-full text-left p-3 rounded text-sm transition-colors ${
              selectedCluster === cluster.name
                ? 'bg-db-accent bg-opacity-20 border-l-4 border-db-accent text-db-accent'
                : 'hover:bg-db-border border-l-4 border-transparent'
            }`}
          >
            <div className="font-medium">{cluster.name}</div>
            <div className="text-xs text-db-muted mt-1">
              {cluster.node_count} node{cluster.node_count !== 1 ? 's' : ''} • {cluster.cred_backend === 'vault_db_engine' ? 'Vault creds' : 'DBs'}
            </div>
          </button>
        ))}
      </div>

      {filteredClusters.length === 0 && (
        <div className="px-2 text-center text-xs text-db-muted py-4">
          No clusters match your search
        </div>
      )}
    </div>
  );
}

export default ClusterSelector;
