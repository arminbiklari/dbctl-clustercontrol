import { create } from 'zustand';
import apiClient from '../api/client';

const TTL_MS = 15 * 60 * 1000; // 15 minutes

interface SuperuserState {
  username: string | null;
  // Password held in memory only — never persisted to localStorage or sessionStorage.
  password: string | null;
  expiresAt: number | null;

  set: (username: string, password: string) => void;
  clear: () => void;
  isValid: () => boolean;
}

export const useSuperuserStore = create<SuperuserState>((set, get) => ({
  username: null,
  password: null,
  expiresAt: null,

  set: (username, password) => {
    set({ username, password, expiresAt: Date.now() + TTL_MS });
  },

  clear: () => set({ username: null, password: null, expiresAt: null }),

  isValid: () => {
    const { username, password, expiresAt } = get();
    return !!username && !!password && !!expiresAt && Date.now() < expiresAt;
  },
}));

// Register the creds getter with the API client so write requests carry the headers.
apiClient.setSuperuserCredsGetter(() => {
  const s = useSuperuserStore.getState();
  if (!s.isValid()) return null;
  return { username: s.username!, password: s.password! };
});
