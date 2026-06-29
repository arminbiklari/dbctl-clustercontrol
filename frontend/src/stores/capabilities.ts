import { create } from 'zustand';

interface CapabilitiesState {
  writeMode: boolean;
  loaded: boolean;
  setCapabilities: (caps: { write_mode: boolean }) => void;
}

export const useCapabilitiesStore = create<CapabilitiesState>((set) => ({
  writeMode: true, // optimistic default — assume writes allowed until we hear otherwise
  loaded: false,

  setCapabilities: (caps) => set({ writeMode: caps.write_mode, loaded: true }),
}));
