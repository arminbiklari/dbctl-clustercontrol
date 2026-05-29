import { create } from 'zustand';
import { AuthUser } from '@/types';

interface AuthState {
  isAuthenticated: boolean;
  user: AuthUser | null;
  token: string | null;
  setAuth: (user: AuthUser, token: string) => void;
  clearAuth: () => void;
  hasPermission: (cluster: string, action: string) => boolean;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  isAuthenticated: !!localStorage.getItem('authToken'),
  user: localStorage.getItem('user') ? JSON.parse(localStorage.getItem('user') || '') : null,
  token: localStorage.getItem('authToken'),

  setAuth: (user: AuthUser, token: string) => {
    localStorage.setItem('user', JSON.stringify(user));
    localStorage.setItem('authToken', token);
    set({ isAuthenticated: true, user, token });
  },

  clearAuth: () => {
    localStorage.removeItem('user');
    localStorage.removeItem('authToken');
    set({ isAuthenticated: false, user: null, token: null });
  },

  hasPermission: (cluster: string, action: string) => {
    const state = get();
    if (!state.user) return false;

    // Admin/DBA can do anything
    if (state.user.role === 'admin' || state.user.role === 'dba') {
      return state.user.clusters.includes(cluster);
    }

    // Operator can read and write (except queries)
    if (state.user.role === 'operator') {
      return (
        state.user.clusters.includes(cluster) &&
        !action.includes('query')
      );
    }

    // Viewer can only read
    if (state.user.role === 'viewer') {
      return state.user.clusters.includes(cluster) && !action.includes('write');
    }

    return false;
  },
}));
