import React, { useState } from 'react';
import { useAuthStore } from '@/stores/auth';
import Logo from './Logo';

function Login() {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const { setAuth } = useAuthStore();

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError('');

    try {
      // For development: mock authentication
      // In production, call actual API endpoint: POST /api/v1/auth/login
      if (!username || !password) {
        setError('Username and password are required');
        setLoading(false);
        return;
      }

      // Mock authentication (for demo purposes)
      // TODO: Replace with actual API call
      const mockToken = 'demo-token-' + Date.now();
      const mockUser = {
        username: username,
        role: 'admin' as const,
        clusters: ['production', 'staging'], // Demo clusters
      };

      // Store auth
      setAuth(mockUser, mockToken);

      // Small delay to show loading state
      await new Promise(resolve => setTimeout(resolve, 500));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Login failed');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen bg-db-bg flex items-center justify-center p-4">
      <div className="w-full max-w-md">
        <div className="bg-db-surface border border-db-border rounded-lg shadow-lg p-8">
          {/* Logo */}
          <div className="flex flex-col items-center mb-8">
            <Logo size={48} variant="full" />
            <p className="text-db-muted text-sm mt-2">MySQL Cluster Control Panel</p>
          </div>

          {/* Error Message */}
          {error && (
            <div className="mb-6 p-4 rounded bg-db-danger bg-opacity-20 border border-db-danger text-db-danger text-sm">
              {error}
            </div>
          )}

          {/* Demo Mode Notice */}
          <div className="mb-6 p-4 rounded bg-db-accent bg-opacity-20 border border-db-accent text-db-accent text-sm">
            <strong>Demo Mode:</strong> Use any username and password to login
          </div>

          {/* Login Form */}
          <form onSubmit={handleLogin} className="space-y-4">
            {/* Username */}
            <div>
              <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
                Username
              </label>
              <input
                type="text"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="Enter your username"
                className="w-full px-4 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
                disabled={loading}
              />
            </div>

            {/* Password */}
            <div>
              <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
                Password
              </label>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Enter your password"
                className="w-full px-4 py-2 rounded bg-db-bg border border-db-border text-db-text placeholder-db-muted focus:outline-none focus:border-db-accent"
                disabled={loading}
              />
            </div>

            {/* Sign In Button */}
            <button
              type="submit"
              disabled={loading}
              className="w-full mt-6 px-4 py-2 rounded font-semibold text-white bg-db-accent hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              {loading ? (
                <span className="flex items-center justify-center gap-2">
                  <span className="inline-block w-4 h-4 border-2 border-db-border border-t-white rounded-full animate-spin"></span>
                  Signing in...
                </span>
              ) : (
                'Sign In'
              )}
            </button>
          </form>

          {/* Footer Info */}
          <div className="mt-8 pt-6 border-t border-db-border text-center text-xs text-db-muted">
            <p className="mb-2">🔒 Secure Connection</p>
            <p>© 2024 dbctl. All rights reserved.</p>
          </div>
        </div>

        {/* Demo Instructions */}
        <div className="mt-6 p-4 rounded bg-db-surface border border-db-border">
          <h3 className="text-sm font-semibold text-db-text mb-2">📝 Demo Credentials</h3>
          <ul className="text-xs text-db-muted space-y-1">
            <li>• <strong>Username:</strong> Any value (e.g., "admin")</li>
            <li>• <strong>Password:</strong> Any value (e.g., "password")</li>
            <li>• Access to: production, staging clusters</li>
            <li>• Role: admin (all permissions)</li>
          </ul>
        </div>
      </div>
    </div>
  );
}

export default Login;
