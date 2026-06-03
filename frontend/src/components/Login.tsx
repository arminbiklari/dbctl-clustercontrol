import React, { useState } from 'react';
import { useAuthStore } from '@/stores/auth';
import Logo from './Logo';

function Login() {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const { login } = useAuthStore();

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError('');

    if (!username.trim() || !password) {
      setError('Username and password are required');
      setLoading(false);
      return;
    }

    try {
      await login(username.trim(), password);
      // On success the auth store flips isAuthenticated; App re-renders.
    } catch (err: any) {
      const status = err?.response?.status;
      if (status === 401) {
        setError('Invalid username or password');
      } else if (status === 403) {
        setError('This account is disabled');
      } else if (err?.code === 'ERR_NETWORK' || err?.code === 'ECONNREFUSED') {
        setError('Cannot reach backend — is dbctld running?');
      } else {
        setError(err?.response?.data?.error || 'Login failed — please try again');
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen bg-db-bg flex items-center justify-center p-4">
      <div className="w-full max-w-md">
        <div className="bg-db-surface border border-db-border rounded-lg shadow-lg p-8">
          <div className="flex flex-col items-center mb-8">
            <Logo size={48} variant="full" />
            <p className="text-db-muted text-sm mt-2">MySQL Cluster Control Panel</p>
          </div>

          {error && (
            <div className="mb-6 p-4 rounded bg-db-danger bg-opacity-20 border border-db-danger text-db-danger text-sm">
              {error}
            </div>
          )}

          <form onSubmit={handleLogin} className="space-y-4">
            <div>
              <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
                Username
              </label>
              <input
                type="text"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="admin"
                className="w-full px-4 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent text-sm"
                disabled={loading}
                autoComplete="username"
                autoFocus
              />
            </div>

            <div>
              <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
                Password
              </label>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Your password"
                className="w-full px-4 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent text-sm"
                disabled={loading}
                autoComplete="current-password"
              />
            </div>

            <button
              type="submit"
              disabled={loading}
              className="w-full mt-6 px-4 py-2 rounded font-semibold text-white bg-db-accent hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              {loading ? (
                <span className="flex items-center justify-center gap-2">
                  <span className="inline-block w-4 h-4 border-2 border-db-border border-t-white rounded-full animate-spin" />
                  Signing in...
                </span>
              ) : (
                'Sign In'
              )}
            </button>
          </form>

          <div className="mt-8 pt-6 border-t border-db-border text-center text-xs text-db-muted">
            <p>🔒 Session secured with a short-lived token + httpOnly refresh cookie</p>
          </div>
        </div>

        <div className="mt-6 p-4 rounded bg-db-surface border border-db-border text-xs text-db-muted space-y-1">
          <p className="font-semibold text-db-text">First time?</p>
          <p>• On first start, dbctld creates an <code className="text-db-accent">admin</code> account.</p>
          <p>• The one-time password is printed in the server log:</p>
          <p className="pl-3"><code className="text-db-accent">INITIAL ADMIN CREATED … password=…</code></p>
          <p>• You'll be asked to change it right after signing in.</p>
        </div>
      </div>
    </div>
  );
}

export default Login;
