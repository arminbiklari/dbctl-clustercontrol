import React, { useState, useEffect } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { usersAPI } from '@/api/endpoints';
import type { UserAccount } from '@/types';
import { useConfirm } from '@/components/ui/ConfirmProvider';
import { useSuperuserPrompt, ensureSuperuser } from '@/components/ui/SuperuserModal';

import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Chip from '@mui/material/Chip';
import IconButton from '@mui/material/IconButton';
import Button from '@mui/material/Button';
import Drawer from '@mui/material/Drawer';
import Dialog from '@mui/material/Dialog';
import DialogTitle from '@mui/material/DialogTitle';
import DialogContent from '@mui/material/DialogContent';
import DialogActions from '@mui/material/DialogActions';
import TextField from '@mui/material/TextField';
import Tabs from '@mui/material/Tabs';
import Tab from '@mui/material/Tab';
import Tooltip from '@mui/material/Tooltip';
import Divider from '@mui/material/Divider';
import LinearProgress from '@mui/material/LinearProgress';
import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';

import PersonAddIcon from '@mui/icons-material/PersonAdd';
import LockIcon from '@mui/icons-material/Lock';
import LockOpenIcon from '@mui/icons-material/LockOpen';
import EditIcon from '@mui/icons-material/Edit';
import DeleteIcon from '@mui/icons-material/Delete';
import RefreshIcon from '@mui/icons-material/Refresh';
import AddIcon from '@mui/icons-material/Add';
import Checkbox from '@mui/material/Checkbox';

// ─── Constants ───────────────────────────────────────────────────────────────

const COMMON_PRIVILEGES = [
  'SELECT', 'INSERT', 'UPDATE', 'DELETE', 'CREATE', 'DROP',
  'INDEX', 'ALTER', 'REFERENCES', 'EXECUTE', 'LOCK TABLES',
  'CREATE VIEW', 'SHOW VIEW', 'CREATE ROUTINE', 'ALTER ROUTINE',
  'EVENT', 'TRIGGER', 'ALL PRIVILEGES',
];

// ─── Small helpers ────────────────────────────────────────────────────────────

function statusChips(u: UserAccount) {
  if (u.account_locked) return <Chip label="Locked" size="small" color="error" variant="outlined" />;
  if (u.password_expired) return <Chip label="Pwd Expired" size="small" color="warning" variant="outlined" />;
  return <Chip label="Active" size="small" color="success" variant="outlined" />;
}

function maxConnDisplay(n: number) {
  return n === 0 ? '∞' : String(n);
}

// ─── Privilege toggle strip ───────────────────────────────────────────────────

interface PrivToggleProps {
  selected: string[];
  onChange: (p: string[]) => void;
}
function PrivilegeToggle({ selected, onChange }: PrivToggleProps) {
  return (
    <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5, mt: 1 }}>
      {COMMON_PRIVILEGES.map(p => {
        const active = selected.includes(p);
        return (
          <Chip
            key={p}
            label={p}
            size="small"
            variant={active ? 'filled' : 'outlined'}
            color={active ? 'primary' : 'default'}
            onClick={() => onChange(active ? selected.filter(x => x !== p) : [...selected, p])}
            sx={{ cursor: 'pointer', fontSize: '0.65rem' }}
          />
        );
      })}
    </Box>
  );
}

// ─── Create User Dialog ───────────────────────────────────────────────────────

interface CreateDialogProps {
  open: boolean;
  cluster: string;
  onClose: () => void;
}
function CreateUserDialog({ open, cluster, onClose }: CreateDialogProps) {
  const qc = useQueryClient();
  const promptSuperuser = useSuperuserPrompt();
  const [form, setForm] = useState({ username: '', host: '%', password: '', maxConn: 0 });
  const [err, setErr] = useState('');

  const mut = useMutation({
    mutationFn: () => usersAPI.create(cluster, form.username, form.host, form.password, form.maxConn),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users', cluster] });
      setForm({ username: '', host: '%', password: '', maxConn: 0 });
      setErr('');
      onClose();
    },
    onError: (e: any) => setErr(e?.response?.data?.error ?? e.message),
  });

  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth
      slotProps={{ paper: { sx: { bgcolor: '#0f1117', border: '1px solid #1e2130' } } }}>
      <DialogTitle sx={{ pb: 1 }}>New MySQL User</DialogTitle>
      <DialogContent sx={{ display: 'flex', flexDirection: 'column', gap: 2, pt: '8px !important' }}>
        <TextField label="Username" size="small" fullWidth value={form.username}
          onChange={e => setForm(f => ({ ...f, username: e.target.value }))} />
        <TextField label="Host" size="small" fullWidth value={form.host}
          onChange={e => setForm(f => ({ ...f, host: e.target.value }))}
          helperText="% = any host" />
        <TextField label="Password" type="password" size="small" fullWidth value={form.password}
          onChange={e => setForm(f => ({ ...f, password: e.target.value }))} />
        <TextField label="Max Connections (0 = unlimited)" type="number" size="small" fullWidth
          value={form.maxConn} slotProps={{ htmlInput: { min: 0 } }}
          onChange={e => setForm(f => ({ ...f, maxConn: Math.max(0, parseInt(e.target.value) || 0) }))} />
        {err && <Alert severity="error" sx={{ py: 0 }}>{err}</Alert>}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={onClose} color="inherit" size="small">Cancel</Button>
        <Button onClick={async () => { if (!await ensureSuperuser(promptSuperuser)) return; mut.mutate(); }} variant="contained" size="small"
          disabled={mut.isPending || !form.username || !form.password}>
          {mut.isPending ? 'Creating…' : 'Create'}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

// ─── Rename User Dialog ───────────────────────────────────────────────────────

interface RenameDialogProps {
  open: boolean;
  cluster: string;
  user: UserAccount | null;
  onClose: () => void;
}
function RenameUserDialog({ open, cluster, user, onClose }: RenameDialogProps) {
  const qc = useQueryClient();
  const promptSuperuser = useSuperuserPrompt();
  const [form, setForm] = useState({ newUsername: '', newHost: '' });
  const [err, setErr] = useState('');

  useEffect(() => {
    if (user) setForm({ newUsername: user.username, newHost: user.host });
  }, [user?.username, user?.host]); // eslint-disable-line react-hooks/exhaustive-deps

  const mut = useMutation({
    mutationFn: () => usersAPI.rename(cluster, user!.username, user!.host, form.newUsername, form.newHost),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users', cluster] });
      setErr('');
      onClose();
    },
    onError: (e: any) => setErr(e?.response?.data?.error ?? e.message),
  });

  const handleClose = () => { setForm({ newUsername: '', newHost: '' }); setErr(''); onClose(); };

  return (
    <Dialog open={open} onClose={handleClose} maxWidth="xs" fullWidth
      slotProps={{ paper: { sx: { bgcolor: '#0f1117', border: '1px solid #1e2130' } } }}>
      <DialogTitle sx={{ pb: 1 }}>Rename / Edit User</DialogTitle>
      <DialogContent sx={{ display: 'flex', flexDirection: 'column', gap: 2, pt: '8px !important' }}>
        <Typography variant="caption" color="text.secondary">
          Renaming preserves all existing grants (MySQL RENAME USER).
        </Typography>
        <TextField label="New Username" size="small" fullWidth value={form.newUsername}
          onChange={e => setForm(f => ({ ...f, newUsername: e.target.value }))} />
        <TextField label="New Host" size="small" fullWidth value={form.newHost}
          onChange={e => setForm(f => ({ ...f, newHost: e.target.value }))} />
        {err && <Alert severity="error" sx={{ py: 0 }}>{err}</Alert>}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={handleClose} color="inherit" size="small">Cancel</Button>
        <Button onClick={async () => { if (!await ensureSuperuser(promptSuperuser)) return; mut.mutate(); }} variant="contained" size="small"
          disabled={mut.isPending || !form.newUsername || !form.newHost}>
          {mut.isPending ? 'Renaming…' : 'Rename'}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

// ─── Grant / Revoke form (inline in Drawer) ───────────────────────────────────

interface GrantFormProps {
  cluster: string;
  user: UserAccount;
  onDone: () => void;
}
function GrantForm({ cluster, user, onDone }: GrantFormProps) {
  const promptSuperuser = useSuperuserPrompt();
  const [db, setDb] = useState('*');
  const [table, setTable] = useState('*');
  const [privs, setPrivs] = useState<string[]>(['SELECT']);
  const [err, setErr] = useState('');

  const mut = useMutation({
    mutationFn: () => usersAPI.grant(cluster, user.username, user.host, [{ db, table, privileges: privs }]),
    onSuccess: () => { setErr(''); onDone(); },
    onError: (e: any) => setErr(e?.response?.data?.error ?? e.message),
  });

  return (
    <Box sx={{ border: '1px solid #1e2130', borderRadius: 1, p: 1.5, bgcolor: '#0c0e14' }}>
      <Typography variant="caption" color="text.secondary" sx={{ mb: 1, display: 'block' }}>
        Add Grant
      </Typography>
      <Box sx={{ display: 'flex', gap: 1, mb: 1 }}>
        <TextField label="Database" size="small" value={db} onChange={e => setDb(e.target.value)}
          sx={{ flex: 1 }} slotProps={{ htmlInput: { style: { fontFamily: 'monospace', fontSize: '0.8rem' } } }} />
        <TextField label="Table" size="small" value={table} onChange={e => setTable(e.target.value)}
          sx={{ flex: 1 }} slotProps={{ htmlInput: { style: { fontFamily: 'monospace', fontSize: '0.8rem' } } }} />
      </Box>
      <PrivilegeToggle selected={privs} onChange={setPrivs} />
      {err && <Alert severity="error" sx={{ py: 0, mt: 1, fontSize: '0.75rem' }}>{err}</Alert>}
      <Box sx={{ display: 'flex', gap: 1, mt: 1.5 }}>
        <Button size="small" variant="contained"
          onClick={async () => { if (!await ensureSuperuser(promptSuperuser)) return; mut.mutate(); }}
          disabled={mut.isPending || privs.length === 0}>
          {mut.isPending ? 'Granting…' : 'Grant'}
        </Button>
        <Button size="small" color="inherit" onClick={onDone}>Cancel</Button>
      </Box>
    </Box>
  );
}

// ─── GRANT SQL parser ─────────────────────────────────────────────────────────

function unquoteIdent(s: string): string {
  if (s === '*') return '*';
  return s.replace(/^[`'"]|[`'"]$/g, '');
}

function findDotOutsideBackticks(s: string): number {
  let inside = false;
  for (let i = 0; i < s.length; i++) {
    if (s[i] === '`') inside = !inside;
    else if (s[i] === '.' && !inside) return i;
  }
  return -1;
}

// Parses a GRANT SQL string from SHOW GRANTS into a PrivilegeSpec.
// Returns null for USAGE (default connection privilege — can't be revoked standalone).
function parseGrantSQL(sql: string): { db: string; table: string; privileges: string[] } | null {
  const m = sql.match(/^GRANT\s+(.+?)\s+ON\s+(.+?)\s+TO\s+/i);
  if (!m) return null;
  const privStr = m[1].trim();
  const target = m[2].trim();
  if (privStr.toUpperCase() === 'USAGE') return null;
  const dot = findDotOutsideBackticks(target);
  if (dot === -1) return null;
  return {
    db: unquoteIdent(target.slice(0, dot)),
    table: unquoteIdent(target.slice(dot + 1)),
    privileges: privStr.split(',').map(p => p.trim()).filter(Boolean),
  };
}

// ─── User Detail Drawer ───────────────────────────────────────────────────────

interface UserDrawerProps {
  cluster: string;
  user: UserAccount | null;
  onClose: () => void;
}
function UserDetailDrawer({ cluster, user, onClose }: UserDrawerProps) {
  const qc = useQueryClient();
  const promptSuperuser = useSuperuserPrompt();
  const [tab, setTab] = useState(0);
  const [showGrantForm, setShowGrantForm] = useState(false);
  const [selectedIdxs, setSelectedIdxs] = useState<Set<number>>(new Set());
  const [revokeErr, setRevokeErr] = useState('');
  const [maxConn, setMaxConn] = useState(0);
  const [newPwd, setNewPwd] = useState('');
  const [settingsErr, setSettingsErr] = useState('');
  const [pwdErr, setPwdErr] = useState('');

  const { data: grants, isLoading: grantsLoading, refetch: refetchGrants } = useQuery({
    queryKey: ['grants', cluster, user?.username, user?.host],
    queryFn: () => usersAPI.grants(cluster, user!.username, user!.host),
    enabled: !!user,
  });

  const limitsMut = useMutation({
    mutationFn: () => usersAPI.setLimits(cluster, user!.username, user!.host, maxConn),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users', cluster] });
      setSettingsErr('');
    },
    onError: (e: any) => setSettingsErr(e?.response?.data?.error ?? e.message),
  });

  const pwdMut = useMutation({
    mutationFn: () => usersAPI.changePassword(cluster, user!.username, user!.host, newPwd),
    onSuccess: () => { setNewPwd(''); setPwdErr(''); },
    onError: (e: any) => setPwdErr(e?.response?.data?.error ?? e.message),
  });

  const revokeMut = useMutation({
    mutationFn: () => {
      const specs = Array.from(selectedIdxs)
        .map(i => parseGrantSQL((grants ?? [])[i]?.grant_sql ?? ''))
        .filter((s): s is NonNullable<typeof s> => s !== null);
      return usersAPI.revoke(cluster, user!.username, user!.host, specs);
    },
    onSuccess: () => {
      setSelectedIdxs(new Set());
      setRevokeErr('');
      refetchGrants();
    },
    onError: (e: any) => setRevokeErr(e?.response?.data?.error ?? e.message),
  });

  // Reset selection and form when opening a different user.
  useEffect(() => {
    setSelectedIdxs(new Set());
    setShowGrantForm(false);
    setRevokeErr('');
    if (user) setMaxConn(user.max_user_connections);
  }, [user?.username, user?.host]); // eslint-disable-line react-hooks/exhaustive-deps

  const handleGrantDone = () => { setShowGrantForm(false); refetchGrants(); };

  const toggleSelect = (i: number) => {
    setSelectedIdxs(prev => {
      const next = new Set(prev);
      next.has(i) ? next.delete(i) : next.add(i);
      return next;
    });
  };

  return (
    <Drawer anchor="right" open={!!user} onClose={onClose}
      slotProps={{ paper: { sx: { width: 520, bgcolor: '#0a0c11', borderLeft: '1px solid #1e2130' } } }}>
      {user && (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
          {/* Header */}
          <Box sx={{ px: 3, py: 2, borderBottom: '1px solid #1e2130' }}>
            <Typography variant="subtitle1" sx={{ fontFamily: 'monospace', fontWeight: 700 }}>
              {user.username}@{user.host}
            </Typography>
            <Box sx={{ display: 'flex', gap: 1, mt: 0.5 }}>
              {statusChips(user)}
              {user.max_user_connections > 0 && (
                <Chip label={`Max conn: ${user.max_user_connections}`} size="small" variant="outlined" />
              )}
            </Box>
          </Box>

          {/* Tabs */}
          <Tabs value={tab} onChange={(_, v) => setTab(v)} sx={{ borderBottom: '1px solid #1e2130', minHeight: 40 }}>
            <Tab label="Grants" sx={{ minHeight: 40, fontSize: '0.8rem' }} />
            <Tab label="Settings" sx={{ minHeight: 40, fontSize: '0.8rem' }} />
          </Tabs>

          <Box sx={{ flex: 1, overflowY: 'auto', p: 2 }}>
            {/* ── Grants tab ── */}
            {tab === 0 && (
              <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5 }}>
                {/* Toolbar */}
                <Box sx={{ display: 'flex', gap: 1, alignItems: 'center' }}>
                  {!showGrantForm && (
                    <Button size="small" startIcon={<AddIcon />} variant="outlined"
                      onClick={() => setShowGrantForm(true)}>
                      Add Grant
                    </Button>
                  )}
                  {selectedIdxs.size > 0 && (
                    <Button size="small" variant="contained" color="error"
                      onClick={async () => { if (!await ensureSuperuser(promptSuperuser)) return; revokeMut.mutate(); }}
                      disabled={revokeMut.isPending}>
                      {revokeMut.isPending ? 'Revoking…' : `Revoke Selected (${selectedIdxs.size})`}
                    </Button>
                  )}
                  {selectedIdxs.size > 0 && (
                    <Button size="small" color="inherit" onClick={() => setSelectedIdxs(new Set())}>
                      Clear
                    </Button>
                  )}
                </Box>

                {showGrantForm && <GrantForm cluster={cluster} user={user} onDone={handleGrantDone} />}

                {revokeErr && <Alert severity="error" sx={{ py: 0, fontSize: '0.75rem' }}>{revokeErr}</Alert>}

                <Divider />

                {grantsLoading ? <LinearProgress /> : null}
                {(grants ?? []).length === 0 && !grantsLoading ? (
                  <Typography variant="caption" color="text.secondary">No grants assigned.</Typography>
                ) : (
                  (grants ?? []).map((g, i) => {
                    const parsed = parseGrantSQL(g.grant_sql);
                    const revokable = parsed !== null;
                    const selected = selectedIdxs.has(i);
                    return (
                      <Box key={i}
                        onClick={() => revokable && toggleSelect(i)}
                        sx={{
                          display: 'flex', alignItems: 'flex-start', gap: 0.5,
                          bgcolor: selected ? 'rgba(239,68,68,0.08)' : '#0c0e14',
                          borderRadius: 1, border: selected ? '1px solid rgba(239,68,68,0.4)' : '1px solid #1e2130',
                          cursor: revokable ? 'pointer' : 'default',
                          transition: 'background 0.15s, border-color 0.15s',
                          '&:hover': revokable ? { bgcolor: selected ? 'rgba(239,68,68,0.12)' : '#111420' } : {},
                        }}>
                        <Checkbox
                          size="small"
                          checked={selected}
                          disabled={!revokable}
                          onChange={() => toggleSelect(i)}
                          onClick={e => e.stopPropagation()}
                          sx={{ p: 0.75, color: 'text.disabled', '&.Mui-checked': { color: '#ef4444' } }}
                        />
                        <Typography component="pre" sx={{
                          fontFamily: 'monospace', fontSize: '0.72rem', color: '#a3b1cc',
                          whiteSpace: 'pre-wrap', wordBreak: 'break-all', m: 0, py: 1.2, flex: 1,
                        }}>
                          {g.grant_sql}
                          {!revokable && (
                            <span style={{ color: '#4a5568', marginLeft: 8, fontSize: '0.65rem' }}>(not revokable)</span>
                          )}
                        </Typography>
                      </Box>
                    );
                  })
                )}
              </Box>
            )}

            {/* ── Settings tab ── */}
            {tab === 1 && (
              <Stack spacing={3}>
                {/* Max connections */}
                <Box>
                  <Typography variant="subtitle2" sx={{ mb: 1 }}>Max Connections</Typography>
                  <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 1.5 }}>
                    0 = unlimited (uses global max_connections limit)
                  </Typography>
                  <Box sx={{ display: 'flex', gap: 1, alignItems: 'center' }}>
                    <TextField type="number" size="small" value={maxConn}
                      slotProps={{ htmlInput: { min: 0, style: { width: 80 } } }}
                      onChange={e => setMaxConn(Math.max(0, parseInt(e.target.value) || 0))} />
                    <Button size="small" variant="contained"
                      onClick={async () => { if (!await ensureSuperuser(promptSuperuser)) return; limitsMut.mutate(); }}
                      disabled={limitsMut.isPending}>
                      {limitsMut.isPending ? 'Saving…' : 'Save'}
                    </Button>
                  </Box>
                  {settingsErr && <Alert severity="error" sx={{ mt: 1, py: 0, fontSize: '0.75rem' }}>{settingsErr}</Alert>}
                  {limitsMut.isSuccess && <Alert severity="success" sx={{ mt: 1, py: 0, fontSize: '0.75rem' }}>Saved.</Alert>}
                </Box>

                <Divider />

                {/* Change password */}
                <Box>
                  <Typography variant="subtitle2" sx={{ mb: 1 }}>Change Password</Typography>
                  <Box sx={{ display: 'flex', gap: 1, alignItems: 'center' }}>
                    <TextField type="password" size="small" placeholder="New password" value={newPwd}
                      sx={{ flex: 1 }}
                      onChange={e => setNewPwd(e.target.value)} />
                    <Button size="small" variant="contained"
                      onClick={async () => { if (!await ensureSuperuser(promptSuperuser)) return; pwdMut.mutate(); }}
                      disabled={pwdMut.isPending || !newPwd}>
                      {pwdMut.isPending ? 'Saving…' : 'Save'}
                    </Button>
                  </Box>
                  {pwdErr && <Alert severity="error" sx={{ mt: 1, py: 0, fontSize: '0.75rem' }}>{pwdErr}</Alert>}
                  {pwdMut.isSuccess && <Alert severity="success" sx={{ mt: 1, py: 0, fontSize: '0.75rem' }}>Password changed.</Alert>}
                </Box>
              </Stack>
            )}
          </Box>
        </Box>
      )}
    </Drawer>
  );
}

// ─── Main component ───────────────────────────────────────────────────────────

interface Props {
  cluster: string;
}

export const UserManagement: React.FC<Props> = ({ cluster }) => {
  const confirmDialog = useConfirm();
  const promptSuperuser = useSuperuserPrompt();
  const qc = useQueryClient();
  const [drawerUser, setDrawerUser] = useState<UserAccount | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [renameUser, setRenameUser] = useState<UserAccount | null>(null);

  const { data: users = [], isLoading, refetch } = useQuery({
    queryKey: ['users', cluster],
    queryFn: () => usersAPI.list(cluster),
    enabled: !!cluster,
  });

  const dropMut = useMutation({
    mutationFn: (u: UserAccount) => usersAPI.drop(cluster, u.username, u.host),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users', cluster] });
      if (drawerUser) setDrawerUser(null);
    },
  });

  const lockMut = useMutation({
    mutationFn: ({ u, lock }: { u: UserAccount; lock: boolean }) =>
      usersAPI.lock(cluster, u.username, u.host, lock),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['users', cluster] }),
  });

  const handleDrop = async (u: UserAccount, e: React.MouseEvent) => {
    e.stopPropagation();
    const ok = await confirmDialog({
      title: `Drop user ${u.username}@${u.host}`,
      description: 'This MySQL account and all its privileges will be permanently removed.',
      action: 'Drop User',
      variant: 'destructive',
      confirmPhrase: `drop ${u.username}`,
    });
    if (!ok) return;
    if (!await ensureSuperuser(promptSuperuser)) return;
    dropMut.mutate(u);
  };

  const handleLockToggle = async (u: UserAccount, e: React.MouseEvent) => {
    e.stopPropagation();
    if (!await ensureSuperuser(promptSuperuser)) return;
    lockMut.mutate({ u, lock: !u.account_locked });
  };

  const handleRenameClick = (u: UserAccount, e: React.MouseEvent) => {
    e.stopPropagation();
    setRenameUser(u);
  };

  return (
    <Box sx={{ p: 2 }}>
      {/* Header */}
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 2 }}>
        <Typography variant="h6" sx={{ flex: 1 }}>MySQL Users</Typography>
        <Tooltip title="Refresh">
          <IconButton size="small" onClick={() => refetch()}><RefreshIcon fontSize="small" /></IconButton>
        </Tooltip>
        <Button size="small" variant="contained" startIcon={<PersonAddIcon />}
          onClick={() => setCreateOpen(true)}>
          New User
        </Button>
      </Box>

      {isLoading && <LinearProgress sx={{ mb: 1 }} />}

      {/* Table */}
      <Box sx={{ border: '1px solid #1e2130', borderRadius: 1, overflow: 'hidden' }}>
        <Table size="small">
          <TableHead>
            <TableRow sx={{ bgcolor: '#0a0c11' }}>
              <TableCell sx={{ color: 'text.secondary', fontSize: '0.75rem', py: 1 }}>Username@Host</TableCell>
              <TableCell sx={{ color: 'text.secondary', fontSize: '0.75rem', py: 1 }}>Max Conn</TableCell>
              <TableCell sx={{ color: 'text.secondary', fontSize: '0.75rem', py: 1 }}>Status</TableCell>
              <TableCell align="right" sx={{ color: 'text.secondary', fontSize: '0.75rem', py: 1, pr: 2 }}>Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {users.map(u => (
              <TableRow key={`${u.username}@${u.host}`}
                hover
                onClick={() => setDrawerUser(u)}
                sx={{ cursor: 'pointer', '&:last-child td': { border: 0 } }}>
                <TableCell sx={{ fontFamily: 'monospace', fontSize: '0.82rem' }}>
                  <span style={{ color: '#e2e8f0' }}>{u.username}</span>
                  <span style={{ color: '#64748b' }}>@{u.host}</span>
                </TableCell>
                <TableCell sx={{ color: 'text.secondary', fontSize: '0.8rem' }}>
                  {maxConnDisplay(u.max_user_connections)}
                </TableCell>
                <TableCell>{statusChips(u)}</TableCell>
                <TableCell align="right" onClick={e => e.stopPropagation()} sx={{ pr: 1 }}>
                  <Tooltip title={u.account_locked ? 'Unlock account' : 'Lock account'}>
                    <IconButton size="small" onClick={e => handleLockToggle(u, e)}
                      sx={{ color: u.account_locked ? '#f59e0b' : 'text.disabled' }}>
                      {u.account_locked ? <LockIcon fontSize="small" /> : <LockOpenIcon fontSize="small" />}
                    </IconButton>
                  </Tooltip>
                  <Tooltip title="Rename / change host">
                    <IconButton size="small" onClick={e => handleRenameClick(u, e)} sx={{ color: 'text.disabled' }}>
                      <EditIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                  <Tooltip title="Drop user">
                    <IconButton size="small" onClick={e => handleDrop(u, e)}
                      sx={{ color: 'text.disabled', '&:hover': { color: '#ef4444' } }}>
                      <DeleteIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                </TableCell>
              </TableRow>
            ))}
            {!isLoading && users.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} align="center" sx={{ py: 6, color: 'text.secondary' }}>
                  No users found
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </Box>

      {/* Dialogs & Drawer */}
      <CreateUserDialog open={createOpen} cluster={cluster} onClose={() => setCreateOpen(false)} />
      <RenameUserDialog open={!!renameUser} cluster={cluster} user={renameUser}
        onClose={() => setRenameUser(null)} />
      <UserDetailDrawer cluster={cluster} user={drawerUser} onClose={() => setDrawerUser(null)} />
    </Box>
  );
};
