import { createContext, useCallback, useContext, useRef, useState, useEffect } from 'react';
import { useSuperuserStore } from '../../stores/superuser';

interface SuperuserCreds {
  username: string;
  password: string;
}

interface SuperuserContextValue {
  prompt: () => Promise<SuperuserCreds | null>;
}

const SuperuserContext = createContext<SuperuserContextValue | null>(null);

interface PendingPrompt {
  resolve: (value: SuperuserCreds | null) => void;
}

function SuperuserDialog({
  onConfirm,
  onCancel,
}: {
  onConfirm: (creds: SuperuserCreds) => void;
  onCancel: () => void;
}) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');

  const canSubmit = username.trim() !== '' && password !== '';

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key === 'Escape') onCancel();
      if (e.key === 'Enter' && canSubmit) onConfirm({ username: username.trim(), password });
    }
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [canSubmit, username, password, onConfirm, onCancel]);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center"
      onClick={(e) => { if (e.target === e.currentTarget) onCancel(); }}
    >
      <div className="absolute inset-0 bg-black/60" />
      <div className="relative z-10 w-full max-w-md mx-4 bg-gray-900 border border-gray-700 rounded-lg shadow-2xl">
        <div className="p-5 space-y-4">
          <div className="flex items-start gap-3">
            <span className="text-2xl flex-shrink-0 mt-0.5">🔑</span>
            <div>
              <h2 className="font-semibold text-base text-yellow-300 leading-tight">
                DB Admin Credentials Required
              </h2>
              <p className="text-xs text-gray-400 mt-1">
                This operation requires a MySQL superuser. Credentials are kept in memory for 15 minutes.
              </p>
            </div>
          </div>

          <div className="space-y-3">
            <div>
              <label className="block text-xs text-gray-400 mb-1">MySQL Username</label>
              <input
                autoFocus
                type="text"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="root"
                className="w-full px-3 py-1.5 bg-gray-800 border border-gray-600 rounded text-sm text-gray-100 focus:outline-none focus:border-yellow-500"
                spellCheck={false}
                autoComplete="off"
              />
            </div>
            <div>
              <label className="block text-xs text-gray-400 mb-1">MySQL Password</label>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••"
                className="w-full px-3 py-1.5 bg-gray-800 border border-gray-600 rounded text-sm text-gray-100 focus:outline-none focus:border-yellow-500"
                autoComplete="current-password"
              />
            </div>
          </div>

          <div className="flex justify-end gap-2 pt-1">
            <button
              onClick={onCancel}
              className="px-4 py-1.5 text-sm rounded border border-gray-600 text-gray-300 hover:bg-gray-800 transition-colors"
            >
              Cancel
            </button>
            <button
              onClick={() => canSubmit && onConfirm({ username: username.trim(), password })}
              disabled={!canSubmit}
              className="px-4 py-1.5 text-sm rounded font-medium bg-yellow-600 hover:bg-yellow-700 text-white transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
            >
              Authenticate
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export function SuperuserProvider({ children }: { children: React.ReactNode }) {
  const [pending, setPending] = useState<PendingPrompt | null>(null);
  const resolveRef = useRef<((v: SuperuserCreds | null) => void) | null>(null);

  const prompt = useCallback((): Promise<SuperuserCreds | null> => {
    return new Promise((resolve) => {
      resolveRef.current = resolve;
      setPending({ resolve });
    });
  }, []);

  const handleConfirm = useCallback((creds: SuperuserCreds) => {
    useSuperuserStore.getState().set(creds.username, creds.password);
    pending?.resolve(creds);
    setPending(null);
  }, [pending]);

  const handleCancel = useCallback(() => {
    pending?.resolve(null);
    setPending(null);
  }, [pending]);

  return (
    <SuperuserContext.Provider value={{ prompt }}>
      {children}
      {pending && (
        <SuperuserDialog onConfirm={handleConfirm} onCancel={handleCancel} />
      )}
    </SuperuserContext.Provider>
  );
}

export function useSuperuserPrompt(): () => Promise<SuperuserCreds | null> {
  const ctx = useContext(SuperuserContext);
  if (!ctx) throw new Error('useSuperuserPrompt must be used inside <SuperuserProvider>');
  return ctx.prompt;
}

// Convenience: ensure superuser creds are valid, prompting if needed.
// Returns true if creds are available after this call, false if user cancelled.
export async function ensureSuperuser(
  prompt: () => Promise<SuperuserCreds | null>
): Promise<boolean> {
  if (useSuperuserStore.getState().isValid()) return true;
  const creds = await prompt();
  return creds !== null;
}
