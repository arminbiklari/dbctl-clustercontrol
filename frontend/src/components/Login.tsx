import React, { useState, useEffect } from 'react';
import { useAuthStore } from '@/stores/auth';
import Logo from './Logo';

function Login() {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [oidcEnabled, setOidcEnabled] = useState(false);
  const { login } = useAuthStore();

  useEffect(() => {
    // Surface SSO callback errors with specific messages per error code.
    const params = new URLSearchParams(window.location.search);
    const ssoError = params.get('sso_error');
    if (ssoError) {
      const SSO_ERRORS: Record<string, string> = {
        not_provisioned: 'Your SSO account is not authorized — ask an admin to create your account in dbctl',
        invalid_token:   'SSO authentication failed — please try again',
        internal:        'SSO login error — please try again or use username/password',
      };
      setError(SSO_ERRORS[ssoError] ?? 'SSO login failed — please try again');
      window.history.replaceState({}, '', window.location.pathname);
    }

    // Ask the backend whether Keycloak is configured.
    fetch('/api/v1/health')
      .then((r) => r.json())
      .then((data) => setOidcEnabled(!!data.oidc_enabled))
      .catch(() => {});
  }, []);

  const handleSSOLogin = () => {
    // The backend always sends prompt=login to Keycloak, so SSO re-authenticates
    // the user on every login (including right after a logout).
    window.location.href = '/api/v1/auth/oidc/begin';
  };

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
            <Logo size={48} variant="full" showVersion />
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
                id="login-username"
                name="username"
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
                id="login-password"
                name="password"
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
              id="login-submit"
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

          {oidcEnabled && (
            <>
              <div className="mt-6 flex items-center gap-3">
                <div className="flex-1 border-t border-db-border" />
                <span className="text-db-muted text-xs">or</span>
                <div className="flex-1 border-t border-db-border" />
              </div>
              <button
                type="button"
                onClick={handleSSOLogin}
                className="mt-4 w-full px-4 py-2 rounded font-semibold border border-db-border text-db-text hover:bg-db-border transition-colors"
              >
                Login with SSO
              </button>
            </>
          )}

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
