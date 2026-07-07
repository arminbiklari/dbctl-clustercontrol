import { create } from 'zustand';

interface CapabilitiesState {
  writeMode: boolean;
  features: Record<string, boolean>;
  loaded: boolean;
  setCapabilities: (caps: { write_mode: boolean; features?: Record<string, boolean> }) => void;
}

export const useCapabilitiesStore = create<CapabilitiesState>((set) => ({
  writeMode: true, // optimistic default — assume writes allowed until we hear otherwise
  features: { observability: true },
  loaded: false,

  setCapabilities: (caps) => set({
    writeMode: caps.write_mode,
    features: caps.features ?? { observability: true },
    loaded: true,
  }),
}));
