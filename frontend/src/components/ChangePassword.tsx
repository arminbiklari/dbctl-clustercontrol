import React, { useState } from 'react';
import { useAuthStore } from '@/stores/auth';
import { authAPI } from '@/api/endpoints';
import Logo from './Logo';

interface ChangePasswordProps {
  // forced = first-login mandatory change (no cancel button).
  forced?: boolean;
  onCancel?: () => void;
}

const MIN_LEN = 12;

export const ChangePassword: React.FC<ChangePasswordProps> = ({ forced, onCancel }) => {
  const { logout } = useAuthStore();
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [done, setDone] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (next.length < MIN_LEN) {
      setError(`New password must be at least ${MIN_LEN} characters`);
      return;
    }
    if (next !== confirm) {
      setError('New password and confirmation do not match');
      return;
    }
    setLoading(true);
    try {
      await authAPI.changeMyPassword(current, next);
      // The server revokes all sessions on password change, so the user must
      // sign in again with the new password.
      setDone(true);
      setTimeout(() => logout(), 1500);
    } catch (err: any) {
      const status = err?.response?.status;
      if (status === 401) setError('Current password is incorrect');
      else setError(err?.response?.data?.error || 'Could not change password');
    } finally {
      setLoading(false);
    }
  };

  if (done) {
    return (
      <div className="min-h-screen bg-db-bg flex items-center justify-center p-4">
        <div className="bg-db-surface border border-db-border rounded-lg p-8 text-center max-w-sm">
          <p className="text-db-success text-lg font-semibold mb-2">✓ Password changed</p>
          <p className="text-db-muted text-sm">Signing you out — please log in with your new password.</p>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-db-bg flex items-center justify-center p-4">
      <div className="w-full max-w-md">
        <div className="bg-db-surface border border-db-border rounded-lg shadow-lg p-8">
          <div className="flex flex-col items-center mb-6">
            <Logo size={40} variant="full" />
            <h2 className="text-db-text font-semibold mt-3">
              {forced ? 'Set a new password' : 'Change password'}
            </h2>
            {forced && (
              <p className="text-db-muted text-xs mt-1 text-center">
                Your account requires a new password before you continue.
              </p>
            )}
          </div>

          {error && (
            <div className="mb-4 p-3 rounded bg-db-danger bg-opacity-20 border border-db-danger text-db-danger text-sm">
              {error}
            </div>
          )}

          <form onSubmit={submit} className="space-y-4">
            <Field label="Current password" value={current} onChange={setCurrent} autoFocus disabled={loading} />
            <Field label="New password" value={next} onChange={setNext} disabled={loading} />
            <Field label="Confirm new password" value={confirm} onChange={setConfirm} disabled={loading} />

            <div className="flex gap-2 pt-2">
              {!forced && onCancel && (
                <button
                  type="button"
                  onClick={onCancel}
                  disabled={loading}
                  className="flex-1 px-4 py-2 rounded font-semibold bg-db-border text-db-text hover:bg-opacity-80"
                >
                  Cancel
                </button>
              )}
              <button
                type="submit"
                disabled={loading}
                className="flex-1 px-4 py-2 rounded font-semibold text-white bg-db-accent hover:opacity-90 disabled:opacity-50"
              >
                {loading ? 'Saving…' : 'Update password'}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  );
};

const Field: React.FC<{
  label: string;
  value: string;
  onChange: (v: string) => void;
  autoFocus?: boolean;
  disabled?: boolean;
}> = ({ label, value, onChange, autoFocus, disabled }) => (
  <div>
    <label className="block text-db-muted text-xs font-semibold uppercase mb-2">{label}</label>
    <input
      type="password"
      value={value}
      onChange={(e) => onChange(e.target.value)}
      autoFocus={autoFocus}
      disabled={disabled}
      autoComplete="new-password"
      className="w-full px-4 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent text-sm"
    />
  </div>
);

export default ChangePassword;
