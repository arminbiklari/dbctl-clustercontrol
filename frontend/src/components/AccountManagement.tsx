import React, { useState, useRef, useEffect, CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { accountsAPI, DbctlAccount, clustersAPI, teamsAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import RefreshButton from './RefreshButton';
import { useConfirm } from './ui/ConfirmProvider';

const ROLES = ['viewer', 'operator', 'dba', 'admin'] as const;

const inputCls =
  'w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text text-sm focus:outline-none focus:border-db-accent';

// ── Error banner ─────────────────────────────────────────────────────────────

const ErrorBanner: React.FC<{ msg: string }> = ({ msg }) =>
  msg ? (
    <div className="p-3 rounded bg-db-danger bg-opacity-20 border border-db-danger text-db-danger text-sm">
      {msg}
    </div>
  ) : null;

// ── Cluster picker ────────────────────────────────────────────────────────────
// Shows a dropdown with `* (all)` + each named cluster as checkboxes.
// When `*` is selected it overrides individual selections.

const ClusterPicker: React.FC<{
  value: string[];
  onChange: (v: string[]) => void;
  availableClusters: string[];
}> = ({ value, onChange, availableClusters }) => {
  const [open, setOpen] = useState(false);
  const [dropStyle, setDropStyle] = useState<CSSProperties>({});
  const btnRef = useRef<HTMLButtonElement>(null);
  const dropRef = useRef<HTMLDivElement>(null);

  const isAll = value.includes('*');

  const toggle = (name: string) => {
    if (name === '*') {
      onChange(isAll ? [] : ['*']);
      return;
    }
    if (isAll) {
      const specific = availableClusters.filter((c) => c !== name);
      onChange(specific.length ? specific : [name]);
      return;
    }
    const next = value.includes(name)
      ? value.filter((c) => c !== name)
      : [...value, name];
    onChange(next.length ? next : []);
  };

  const openDropdown = () => {
    if (!btnRef.current) return;
    const r = btnRef.current.getBoundingClientRect();
    // Flip upward if there isn't enough room below (200 px = max-h of list).
    const spaceBelow = window.innerHeight - r.bottom;
    const top = spaceBelow >= 210 ? r.bottom + 4 : r.top - 4;
    const translateY = spaceBelow >= 210 ? '0' : '-100%';
    setDropStyle({
      position: 'fixed',
      top,
      left: r.left,
      width: r.width,
      transform: `translateY(${translateY})`,
      zIndex: 9999,
    });
    setOpen(true);
  };

  // Close when clicking outside both the button and the portal dropdown.
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => {
      const t = e.target as Node;
      if (
        btnRef.current && !btnRef.current.contains(t) &&
        dropRef.current && !dropRef.current.contains(t)
      ) {
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', h);
    return () => document.removeEventListener('mousedown', h);
  }, [open]);

  const display = isAll
    ? '* (all clusters)'
    : value.length
    ? value.join(', ')
    : '— select clusters —';

  const dropdown = open
    ? createPortal(
        <div
          ref={dropRef}
          style={dropStyle}
          className="bg-db-surface border border-db-border rounded shadow-xl max-h-52 overflow-y-auto"
        >
          <CheckRow label="* (all clusters)" checked={isAll} onChange={() => toggle('*')} bold />
          {availableClusters.map((c) => (
            <CheckRow
              key={c}
              label={c}
              checked={isAll || value.includes(c)}
              onChange={() => toggle(c)}
            />
          ))}
          {availableClusters.length === 0 && (
            <p className="px-3 py-2 text-xs text-db-muted">No clusters found</p>
          )}
        </div>,
        document.body
      )
    : null;

  return (
    <div>
      <button
        ref={btnRef}
        type="button"
        onClick={() => (open ? setOpen(false) : openDropdown())}
        className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text text-sm text-left focus:outline-none focus:border-db-accent flex justify-between items-center"
      >
        <span className={value.length ? 'text-db-text' : 'text-db-muted'}>{display}</span>
        <span className="text-db-muted ml-2 text-xs">{open ? '▴' : '▾'}</span>
      </button>
      {dropdown}
    </div>
  );
};

const CheckRow: React.FC<{
  label: string;
  checked: boolean;
  onChange: () => void;
  bold?: boolean;
}> = ({ label, checked, onChange, bold }) => (
  <label className="flex items-center gap-2 px-3 py-2 cursor-pointer hover:bg-db-bg text-sm">
    <input type="checkbox" checked={checked} onChange={onChange} className="accent-db-accent" />
    <span className={bold ? 'font-semibold' : ''}>{label}</span>
  </label>
);

// ── Main component ────────────────────────────────────────────────────────────

export const AccountManagement: React.FC = () => {
  const confirmDialog = useConfirm();
  const { user } = useAuthStore();
  const isAdmin = user?.role === 'admin';

  const { data: accounts, refetch, isLoading, error: listError } = useQuery({
    queryKey: ['dbctl-accounts'],
    queryFn: () => accountsAPI.list(),
    enabled: isAdmin,
  });

  // Fetch cluster names for the pickers.
  const { data: clusterList = [] } = useQuery({
    queryKey: ['clusters'],
    queryFn: () => clustersAPI.list(),
    enabled: isAdmin,
  });
  const clusterNames = clusterList.map((c) => c.name);

  const [showCreate, setShowCreate] = useState(false);
  const [resetFor, setResetFor] = useState<DbctlAccount | null>(null);
  const [pageError, setPageError] = useState('');

  const deleteMut = useMutation({
    mutationFn: (id: string) => accountsAPI.remove(id),
    onSuccess: () => { setPageError(''); refetch(); },
    onError: (e: any) => setPageError(e?.response?.data?.error || 'Delete failed'),
  });

  const updateMut = useMutation({
    mutationFn: (v: { id: string; role: string; clusters: string[]; is_active: boolean }) =>
      accountsAPI.update(v.id, { role: v.role, clusters: v.clusters, is_active: v.is_active }),
    onSuccess: () => { setPageError(''); refetch(); },
  });

  if (!isAdmin) {
    return (
      <div className="p-6 text-db-muted text-sm">
        Account management is available to administrators only.
      </div>
    );
  }

  return (
    <div className="p-6 space-y-4">
      <div className="flex items-center gap-3">
        <h2 className="text-lg font-semibold flex-1">Login Accounts</h2>
        <RefreshButton onRefresh={() => refetch()} busy={isLoading} />
        <button
          onClick={() => setShowCreate(true)}
          className="px-3 py-1.5 rounded text-sm font-medium bg-db-accent text-white hover:opacity-90"
        >
          + New account
        </button>
      </div>

      <p className="text-xs text-db-muted">
        These accounts sign in to dbctl. Roles map to API permissions; cluster
        scope limits which clusters an account can act on (<code>*</code> = all).
      </p>

      {/* Page-level errors (delete only — create/update errors live inside their modals/rows) */}
      <ErrorBanner msg={pageError} />
      {listError && <div className="text-db-danger text-sm">Failed to load accounts.</div>}
      {isLoading && <div className="text-db-muted text-sm">Loading…</div>}

      <div className="overflow-x-auto border border-db-border rounded">
        <table className="w-full text-sm">
          <thead className="bg-db-bg text-db-muted text-xs uppercase">
            <tr>
              <th className="text-left px-3 py-2">Username</th>
              <th className="text-left px-3 py-2">Role</th>
              <th className="text-left px-3 py-2">Clusters</th>
              <th className="text-left px-3 py-2">Status</th>
              <th className="text-left px-3 py-2">Last login</th>
              <th className="text-right px-3 py-2">Actions</th>
            </tr>
          </thead>
          <tbody>
            {accounts?.map((a) => (
              <AccountRow
                key={a.id}
                account={a}
                isSelf={a.username === user?.username}
                clusterNames={clusterNames}
                onSave={(role, clusters, is_active) =>
                  updateMut.mutateAsync({ id: a.id, role, clusters, is_active })
                }
                onReset={() => setResetFor(a)}
                onDelete={() => {
                  void (async () => {
                    const ok = await confirmDialog({
                      title: `Delete account "${a.username}"`,
                      description: 'This dbctl login account will be permanently deleted.',
                      action: 'Delete Account',
                      variant: 'destructive',
                      confirmPhrase: a.username,
                    });
                    if (ok) deleteMut.mutate(a.id);
                  })();
                }}
              />
            ))}
            {accounts?.length === 0 && (
              <tr>
                <td colSpan={6} className="px-3 py-6 text-center text-db-muted">
                  No accounts.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {showCreate && (
        <CreateAccountModal
          clusterNames={clusterNames}
          onClose={() => setShowCreate(false)}
          onCreated={() => { setShowCreate(false); refetch(); }}
        />
      )}
      {resetFor && (
        <ResetPasswordModal
          account={resetFor}
          onClose={() => setResetFor(null)}
        />
      )}
    </div>
  );
};

// ── Account row (inline edit) ─────────────────────────────────────────────────

const AccountRow: React.FC<{
  account: DbctlAccount;
  isSelf: boolean;
  clusterNames: string[];
  onSave: (role: string, clusters: string[], isActive: boolean) => Promise<any>;
  onReset: () => void;
  onDelete: () => void;
}> = ({ account, isSelf, clusterNames, onSave, onReset, onDelete }) => {
  const [editing, setEditing] = useState(false);
  const [role, setRole] = useState<typeof ROLES[number]>(account.role);
  const [clusters, setClusters] = useState<string[]>(account.clusters);
  const [active, setActive] = useState(account.is_active);
  const [rowError, setRowError] = useState('');
  const [saving, setSaving] = useState(false);

  const isLastAdminRisk =
    isSelf && account.role === 'admin' && (role !== 'admin' || !active);

  const save = async () => {
    setRowError('');
    setSaving(true);
    try {
      await onSave(role, clusters, active);
      setEditing(false);
    } catch (e: any) {
      setRowError(e?.response?.data?.error || 'Save failed');
    } finally {
      setSaving(false);
    }
  };

  const cancelEdit = () => {
    setRole(account.role);
    setClusters(account.clusters);
    setActive(account.is_active);
    setRowError('');
    setEditing(false);
  };

  return (
    <>
      <tr className="border-t border-db-border">
        <td className="px-3 py-2 font-mono">
          {account.username}
          {isSelf && <span className="ml-2 text-xs text-db-accent">(you)</span>}
          {account.must_change_password && (
            <span className="ml-2 text-xs text-db-warning">must change pw</span>
          )}
        </td>
        <td className="px-3 py-2">
          {editing ? (
            <select
              value={role}
              onChange={(e) => setRole(e.target.value as typeof ROLES[number])}
              className="bg-db-bg border border-db-border rounded px-2 py-1 text-sm"
            >
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {r}
                </option>
              ))}
            </select>
          ) : (
            <span className="capitalize">{account.role}</span>
          )}
        </td>
        <td className="px-3 py-2 text-xs" style={{ minWidth: 200 }}>
          {editing ? (
            <ClusterPicker
              value={clusters}
              onChange={setClusters}
              availableClusters={clusterNames}
            />
          ) : (
            <span className="font-mono">{account.clusters.join(', ') || '—'}</span>
          )}
        </td>
        <td className="px-3 py-2">
          {editing ? (
            <label className="flex items-center gap-1 text-xs cursor-pointer">
              <input
                type="checkbox"
                checked={active}
                onChange={(e) => setActive(e.target.checked)}
                className="accent-db-accent"
              />
              active
            </label>
          ) : (
            <span className={account.is_active ? 'text-db-success' : 'text-db-muted'}>
              {account.is_active ? 'active' : 'disabled'}
            </span>
          )}
        </td>
        <td className="px-3 py-2 text-xs text-db-muted">
          {account.last_login_at
            ? new Date(account.last_login_at).toLocaleString()
            : 'never'}
        </td>
        <td className="px-3 py-2 text-right whitespace-nowrap">
          {editing ? (
            <>
              <button
                onClick={save}
                disabled={saving}
                className="text-db-accent text-xs mr-2 disabled:opacity-50"
              >
                {saving ? 'Saving…' : 'Save'}
              </button>
              <button onClick={cancelEdit} className="text-db-muted text-xs">
                Cancel
              </button>
            </>
          ) : (
            <>
              <button
                onClick={() => setEditing(true)}
                className="text-db-accent text-xs mr-2"
              >
                Edit
              </button>
              <button onClick={onReset} className="text-db-accent text-xs mr-2">
                Reset pw
              </button>
              <button
                onClick={onDelete}
                disabled={isSelf}
                title={isSelf ? 'Cannot delete your own account' : undefined}
                className="text-db-danger text-xs disabled:opacity-30 disabled:cursor-not-allowed"
              >
                Delete
              </button>
            </>
          )}
        </td>
      </tr>

      {/* Inline edit error + last-admin warning — shown as a full-width row */}
      {editing && (isLastAdminRisk || rowError) && (
        <tr className="border-t-0">
          <td colSpan={6} className="px-3 pb-2">
            {isLastAdminRisk && !rowError && (
              <p className="text-xs text-db-warning">
                ⚠ You are the account you are editing. Demoting or disabling
                yourself will remove admin access — make sure another admin
                exists first.
              </p>
            )}
            {rowError && (
              <p className="text-xs text-db-danger">✕ {rowError}</p>
            )}
          </td>
        </tr>
      )}
    </>
  );
};

// ── Create modal ──────────────────────────────────────────────────────────────

const CreateAccountModal: React.FC<{
  clusterNames: string[];
  onClose: () => void;
  onCreated: () => void;
}> = ({ clusterNames, onClose, onCreated }) => {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<typeof ROLES[number]>('viewer');
  const [clusters, setClusters] = useState<string[]>(['*']);
  const [teamIds, setTeamIds] = useState<string[]>([]);
  const [localError, setLocalError] = useState('');

  // Teams to optionally assign the new account to on creation.
  const { data: teams = [] } = useQuery({
    queryKey: ['teams'],
    queryFn: () => teamsAPI.list(),
  });
  const rootTeams = teams.filter((t) => !t.parent_id);
  const subTeamsByParent = teams.reduce<Record<string, typeof teams>>((acc, t) => {
    if (t.parent_id) (acc[t.parent_id] ||= []).push(t);
    return acc;
  }, {});

  const toggleTeam = (id: string) =>
    setTeamIds((prev) => (prev.includes(id) ? prev.filter((t) => t !== id) : [...prev, id]));

  const mut = useMutation({
    // Create the account, then assign it to any selected teams. The account id
    // is required for membership, so these run sequentially.
    mutationFn: async () => {
      const acct = await accountsAPI.create({
        username: username.trim(),
        password,
        role,
        clusters,
      });
      if (teamIds.length > 0) {
        await Promise.all(teamIds.map((tid) => teamsAPI.addMember(tid, acct.id)));
      }
      return acct;
    },
    onSuccess: onCreated,
    onError: (e: any) =>
      setLocalError(e?.response?.data?.error || 'Could not create account'),
  });

  return (
    <Modal title="New login account" onClose={onClose}>
      <div className="space-y-3">
        {/* Error is INSIDE the modal, above the form */}
        <ErrorBanner msg={localError} />

        <ModalField label="Username">
          <input
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            className={inputCls}
            placeholder="jane.doe"
            autoFocus
          />
        </ModalField>

        <ModalField label="Temporary password (≥12 chars — leave blank for SSO-only)">
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            className={inputCls}
            placeholder="Blank = user signs in via SSO only"
          />
          <p className="mt-1 text-xs text-db-muted">
            Leave empty to create an SSO-only account: local password login is
            disabled and the user must sign in through SSO.
          </p>
        </ModalField>

        <ModalField label="Role">
          <select
            value={role}
            onChange={(e) => setRole(e.target.value as typeof ROLES[number])}
            className={inputCls}
          >
            {ROLES.map((r) => (
              <option key={r} value={r}>
                {r}
              </option>
            ))}
          </select>
        </ModalField>

        <ModalField label="Cluster access">
          <ClusterPicker
            value={clusters}
            onChange={setClusters}
            availableClusters={clusterNames}
          />
        </ModalField>

        <ModalField label="Teams (optional)">
          {teams.length === 0 ? (
            <p className="text-xs text-db-muted">No teams defined yet.</p>
          ) : (
            <div className="max-h-40 overflow-y-auto rounded border border-db-border divide-y divide-db-border">
              {rootTeams.map((t) => (
                <div key={t.id}>
                  <CheckRow
                    label={t.name}
                    checked={teamIds.includes(t.id)}
                    onChange={() => toggleTeam(t.id)}
                    bold
                  />
                  {(subTeamsByParent[t.id] ?? []).map((sub) => (
                    <div key={sub.id} className="pl-4">
                      <CheckRow
                        label={`↳ ${sub.name}`}
                        checked={teamIds.includes(sub.id)}
                        onChange={() => toggleTeam(sub.id)}
                      />
                    </div>
                  ))}
                </div>
              ))}
            </div>
          )}
          <p className="mt-1 text-xs text-db-muted">
            Team membership grants cluster/schema access via the team's policy.
          </p>
        </ModalField>

        <div className="flex gap-2 pt-2">
          <button
            onClick={onClose}
            className="flex-1 px-3 py-2 rounded bg-db-border text-db-text text-sm"
          >
            Cancel
          </button>
          <button
            onClick={() => { setLocalError(''); mut.mutate(); }}
            disabled={mut.isPending}
            className="flex-1 px-3 py-2 rounded bg-db-accent text-white text-sm disabled:opacity-50"
          >
            {mut.isPending ? 'Creating…' : 'Create'}
          </button>
        </div>
      </div>
    </Modal>
  );
};

// ── Reset-password modal ──────────────────────────────────────────────────────

const ResetPasswordModal: React.FC<{
  account: DbctlAccount;
  onClose: () => void;
}> = ({ account, onClose }) => {
  const [password, setPassword] = useState('');
  const [done, setDone] = useState(false);
  const [localError, setLocalError] = useState('');

  const mut = useMutation({
    mutationFn: () => accountsAPI.resetPassword(account.id, password),
    onSuccess: () => setDone(true),
    onError: (e: any) =>
      setLocalError(e?.response?.data?.error || 'Reset failed'),
  });

  return (
    <Modal title={`Reset password — ${account.username}`} onClose={onClose}>
      {done ? (
        <div className="space-y-3">
          <p className="text-db-success text-sm">
            ✓ Password reset. The user must change it on next login.
          </p>
          <button
            onClick={onClose}
            className="w-full px-3 py-2 rounded bg-db-accent text-white text-sm"
          >
            Done
          </button>
        </div>
      ) : (
        <div className="space-y-3">
          <ErrorBanner msg={localError} />
          <ModalField label="New temporary password (≥12 chars)">
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className={inputCls}
              autoFocus
            />
          </ModalField>
          <div className="flex gap-2 pt-2">
            <button
              onClick={onClose}
              className="flex-1 px-3 py-2 rounded bg-db-border text-db-text text-sm"
            >
              Cancel
            </button>
            <button
              onClick={() => { setLocalError(''); mut.mutate(); }}
              disabled={mut.isPending}
              className="flex-1 px-3 py-2 rounded bg-db-accent text-white text-sm disabled:opacity-50"
            >
              {mut.isPending ? 'Resetting…' : 'Reset'}
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
};

// ── Shared layout ─────────────────────────────────────────────────────────────

const Modal: React.FC<{
  title: string;
  onClose: () => void;
  children: React.ReactNode;
}> = ({ title, onClose, children }) => (
  <div
    className="fixed inset-0 bg-black bg-opacity-60 flex items-center justify-center p-4 z-50"
    onClick={onClose}
  >
    <div
      className="bg-db-surface border border-db-border rounded-lg p-6 w-full max-w-sm"
      onClick={(e) => e.stopPropagation()}
    >
      <h3 className="font-semibold mb-4">{title}</h3>
      {children}
    </div>
  </div>
);

const ModalField: React.FC<{ label: string; children: React.ReactNode }> = ({
  label,
  children,
}) => (
  <div>
    <label className="block text-db-muted text-xs font-semibold uppercase mb-1">
      {label}
    </label>
    {children}
  </div>
);

export default AccountManagement;
