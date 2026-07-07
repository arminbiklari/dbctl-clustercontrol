import { useEffect } from 'react';
import { useAuthStore } from '../stores/auth';
import { useCapabilitiesStore } from '../stores/capabilities';
import apiClient from '../api/client';

export function useCapabilities() {
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);
  const setCapabilities = useCapabilitiesStore((s) => s.setCapabilities);

  useEffect(() => {
    if (!isAuthenticated) return;
    apiClient
      .get<{ write_mode: boolean; features?: Record<string, boolean> }>('/server/capabilities')
      .then(setCapabilities)
      .catch(() => {
        // Fail open — server is old or unreachable; assume writes are enabled.
        setCapabilities({ write_mode: true });
      });
  }, [isAuthenticated, setCapabilities]);
}
