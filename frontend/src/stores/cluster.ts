import { create } from 'zustand';
import { ClusterConfig } from '@/types';

interface ClusterState {
  clusters: ClusterConfig[];
  selectedCluster: string | null;
  loading: boolean;
  error: string | null;
  setClusters: (clusters: ClusterConfig[]) => void;
  setSelectedCluster: (cluster: string | null) => void;
  setLoading: (loading: boolean) => void;
  setError: (error: string | null) => void;
}

export const useClusterStore = create<ClusterState>((set) => ({
  clusters: [],
  selectedCluster: localStorage.getItem('selectedCluster'),
  loading: false,
  error: null,

  setClusters: (clusters) => set({ clusters }),
  setSelectedCluster: (cluster) => {
    if (cluster) {
      localStorage.setItem('selectedCluster', cluster);
    } else {
      localStorage.removeItem('selectedCluster');
    }
    set({ selectedCluster: cluster });
  },
  setLoading: (loading) => set({ loading }),
  setError: (error) => set({ error }),
}));
