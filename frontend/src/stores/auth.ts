import { create } from 'zustand';
import { AuthUser } from '@/types';
import apiClient from '@/api/client';

interface LoginResponse {
  access_token: string;
  token_type: string;
  expires_in: number;
  must_change_password: boolean;
  user: AuthUser;
}

interface AuthState {
  isAuthenticated: boolean;
  user: AuthUser | null;
  mustChangePassword: boolean;
  // initializing is true during the silent refresh on app load, so the UI can
  // show a splash instead of flashing the login screen for already-logged-in
  // users (the access token lives in memory and is gone after a reload).
  initializing: boolean;

  login: (username: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  refresh: () => Promise<string | null>;
  initialize: () => Promise<void>;
  setMustChangePassword: (v: boolean) => void;
  hasPermission: (cluster: string, action: string) => boolean;
}

function applyTokens(set: (p: Partial<AuthState>) => void, data: LoginResponse) {
  apiClient.setAccessToken(data.access_token);
  set({
    isAuthenticated: true,
    user: data.user,
    mustChangePassword: data.must_change_password,
  });
}

export const useAuthStore = create<AuthState>((set, get) => ({
  isAuthenticated: false,
  user: null,
  mustChangePassword: false,
  initializing: true,

  login: async (username: string, password: string) => {
    const data = await apiClient.post<LoginResponse>('/auth/login', { username, password });
    applyTokens(set, data);
  },

  logout: async () => {
    try {
      await apiClient.post('/auth/logout');
    } catch {
      // Logout is best-effort; clear local state regardless.
    }
    apiClient.setAccessToken(null);
    set({ isAuthenticated: false, user: null, mustChangePassword: false });
  },

  // refresh exchanges the httpOnly refresh cookie for a new access token.
  // Returns the new token (also wired into the client) or null on failure.
  refresh: async () => {
    try {
      const data = await apiClient.post<LoginResponse>('/auth/refresh');
      applyTokens(set, data);
      return data.access_token;
    } catch {
      apiClient.setAccessToken(null);
      set({ isAuthenticated: false, user: null, mustChangePassword: false });
      return null;
    }
  },

  // initialize attempts a silent refresh once on app load.
  initialize: async () => {
    await get().refresh();
    set({ initializing: false });
  },

  setMustChangePassword: (v: boolean) => set({ mustChangePassword: v }),

  hasPermission: (cluster: string, action: string) => {
    const state = get();
    if (!state.user) return false;
    const inScope = state.user.clusters.includes('*') || state.user.clusters.includes(cluster);
    if (!inScope) return false;

    switch (state.user.role) {
      case 'admin':
      case 'dba':
        return true;
      case 'operator':
        return !action.includes('query');
      case 'viewer':
        return !action.includes('write') && !action.includes('query');
      default:
        return false;
    }
  },
}));

// Wire the client's 401-recovery to the store: on a 401 the client asks the
// store to refresh; if that fails, the store is cleared and the app falls back
// to the login screen.
apiClient.setRefreshHandler(() => useAuthStore.getState().refresh());
apiClient.setOnAuthFailure(() => {
  useAuthStore.setState({ isAuthenticated: false, user: null, mustChangePassword: false });
});
