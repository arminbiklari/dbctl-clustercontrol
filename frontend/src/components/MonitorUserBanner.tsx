import { useQuery } from '@tanstack/react-query';
import { NavLink } from 'react-router-dom';
import apiClient from '@/api/client';
import type { ClusterFull } from '@/types';

/**
 * Warns when a store-backed cluster has no monitor user configured. As of the
 * three-tier credential model, monitoring runs under a dedicated least-privilege
 * account with no fallback to management/replication creds — so an unconfigured
 * cluster fails closed and every monitoring view stops working until an admin
 * sets a monitor user under Settings → Credentials.
 */
function MonitorUserBanner({ cluster }: { cluster: string }) {
  const { data } = useQuery({
    queryKey: ['cluster-detail', cluster],
    queryFn: () => apiClient.get<ClusterFull>(`/clusters/${cluster}`),
    staleTime: 60_000,
  });

  // Vault-backed clusters resolve monitor creds via their dynamic role, so the
  // store-only "monitor user not configured" failure does not apply.
  if (!data || data.cred_backend !== 'store') return null;
  if (data.monitor_user) return null;

  return (
    <div className="px-4 py-2 bg-red-900/40 border-b border-red-700 text-red-300 text-xs text-center">
      No monitor user configured for this cluster — monitoring is disabled until one is set.{' '}
      <NavLink to="/settings" className="underline font-medium">
        Settings → Clusters → Credentials
      </NavLink>{' '}
      to add a monitor user and password.
    </div>
  );
}

export default MonitorUserBanner;
