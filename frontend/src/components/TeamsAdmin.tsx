import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { teamsAPI, accountsAPI, clustersAPI, Team } from '@/api/endpoints';

const ROLES = ['viewer', 'operator', 'dba', 'admin'] as const;

const inputCls =
  'w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text text-sm focus:outline-none focus:border-db-accent';
const btnCls =
  'px-3 py-1.5 rounded text-xs font-medium transition-colors';
const primaryBtn = `${btnCls} bg-db-accent text-white hover:opacity-90`;
const dangerBtn = `${btnCls} bg-db-danger text-white hover:opacity-90`;
const secondaryBtn = `${btnCls} bg-db-border text-db-text hover:bg-db-accent hover:text-white`;

// ── Team list panel ───────────────────────────────────────────────────────────

export function TeamsAdmin() {
  const qc = useQueryClient();

  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');
  const [newParentID, setNewParentID] = useState('');
  const [err, setErr] = useState('');

  const { data, isLoading } = useQuery({
    queryKey: ['teams'],
    queryFn: () => teamsAPI.list(),
  });
  const teams = data ?? [];

  const createMut = useMutation({
    mutationFn: () =>
      teamsAPI.create({ name: newName.trim(), description: newDesc.trim(), parent_id: newParentID || null }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['teams'] });
      setShowCreate(false);
      setNewName('');
      setNewDesc('');
      setNewParentID('');
      setErr('');
    },
    onError: (e: any) => setErr(e?.message ?? 'Create failed'),
  });

  const deleteMut = useMutation({
    mutationFn: (tid: string) => teamsAPI.remove(tid),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['teams'] });
      setSelectedId(null);
    },
    onError: (e: any) => setErr(e?.message ?? 'Delete failed'),
  });

  // Flat list sorted: roots first, then sub-teams grouped under parent
  const rootTeams = teams.filter((t) => !t.parent_id);
  const subTeamsByParent: Record<string, Team[]> = {};
  teams.filter((t) => t.parent_id).forEach((t) => {
    const pid = t.parent_id!;
    subTeamsByParent[pid] = [...(subTeamsByParent[pid] ?? []), t];
  });

  const selectedTeam = selectedId ? teams.find((t) => t.id === selectedId) : null;

  return (
    <div className="flex h-full">
      {/* Left: team tree */}
      <div className="w-64 border-r border-db-border flex flex-col">
        <div className="p-3 border-b border-db-border flex items-center justify-between">
          <span className="text-sm font-semibold text-db-text">Teams</span>
          <button className={primaryBtn} onClick={() => setShowCreate(!showCreate)}>+ New</button>
        </div>

        {showCreate && (
          <div className="p-3 border-b border-db-border space-y-2">
            <input
              className={inputCls}
              placeholder="Team name"
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
            />
            <input
              className={inputCls}
              placeholder="Description (optional)"
              value={newDesc}
              onChange={(e) => setNewDesc(e.target.value)}
            />
            <select
              className={inputCls}
              value={newParentID}
              onChange={(e) => setNewParentID(e.target.value)}
            >
              <option value="">Top-level team</option>
              {rootTeams.map((t) => (
                <option key={t.id} value={t.id}>{t.name}</option>
              ))}
            </select>
            {err && <div className="text-db-danger text-xs">{err}</div>}
            <div className="flex gap-2">
              <button className={primaryBtn} onClick={() => createMut.mutate()} disabled={!newName.trim()}>
                Create
              </button>
              <button className={secondaryBtn} onClick={() => { setShowCreate(false); setErr(''); }}>
                Cancel
              </button>
            </div>
          </div>
        )}

        <div className="flex-1 overflow-y-auto p-2 space-y-1">
          {isLoading && <div className="text-db-muted text-xs p-2">Loading…</div>}
          {rootTeams.map((t) => (
            <div key={t.id}>
              <button
                className={`w-full text-left px-2 py-1.5 rounded text-sm transition-colors ${selectedId === t.id ? 'bg-db-accent text-white' : 'text-db-text hover:bg-db-border'}`}
                onClick={() => setSelectedId(t.id)}
              >
                {t.name}
              </button>
              {(subTeamsByParent[t.id] ?? []).map((sub) => (
                <button
                  key={sub.id}
                  className={`w-full text-left px-4 py-1 rounded text-xs transition-colors ${selectedId === sub.id ? 'bg-db-accent text-white' : 'text-db-muted hover:bg-db-border'}`}
                  onClick={() => setSelectedId(sub.id)}
                >
                  ↳ {sub.name}
                </button>
              ))}
            </div>
          ))}
          {!isLoading && teams.length === 0 && (
            <div className="text-db-muted text-xs p-2">No teams yet.</div>
          )}
        </div>
      </div>

      {/* Right: detail panel */}
      <div className="flex-1 overflow-y-auto p-4">
        {selectedTeam ? (
          <TeamDetail
            team={selectedTeam}
            allTeams={teams}
            onDelete={(tid) => deleteMut.mutate(tid)}
          />
        ) : (
          <div className="text-db-muted text-sm">Select a team to view details.</div>
        )}
      </div>
    </div>
  );
}

// ── Team detail (3 tabs) ──────────────────────────────────────────────────────

function TeamDetail({ team, allTeams, onDelete }: { team: Team; allTeams: Team[]; onDelete: (id: string) => void }) {
  const qc = useQueryClient();
  const [tab, setTab] = useState<'members' | 'clusters' | 'schemas'>('members');
  const [editing, setEditing] = useState(false);
  const [editName, setEditName] = useState(team.name);
  const [editDesc, setEditDesc] = useState(team.description ?? '');
  const [editErr, setEditErr] = useState('');
  const tabCls = (t: string) =>
    `px-4 py-2 text-sm font-medium border-b-2 transition-colors ${tab === t ? 'border-db-accent text-db-accent' : 'border-transparent text-db-muted hover:text-db-text'}`;

  const parentTeam = team.parent_id ? allTeams.find((t) => t.id === team.parent_id) : null;
  const subTeams = allTeams.filter((t) => t.parent_id === team.id);

  const updateMut = useMutation({
    mutationFn: () => teamsAPI.update(team.id, { name: editName.trim(), description: editDesc.trim() }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['teams'] });
      setEditing(false);
      setEditErr('');
    },
    onError: (e: any) => setEditErr(e?.message ?? 'Update failed'),
  });

  return (
    <div className="space-y-4">
      <div className="flex items-start justify-between">
        <div className="flex-1 min-w-0">
          {editing ? (
            <div className="space-y-2 mr-4">
              <input
                className={inputCls}
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
                placeholder="Team name"
              />
              <input
                className={inputCls}
                value={editDesc}
                onChange={(e) => setEditDesc(e.target.value)}
                placeholder="Description (optional)"
              />
              {editErr && <div className="text-db-danger text-xs">{editErr}</div>}
              <div className="flex gap-2">
                <button className={primaryBtn} onClick={() => updateMut.mutate()} disabled={!editName.trim()}>Save</button>
                <button className={secondaryBtn} onClick={() => { setEditing(false); setEditErr(''); setEditName(team.name); setEditDesc(team.description ?? ''); }}>Cancel</button>
              </div>
            </div>
          ) : (
            <div>
              <h2 className="text-lg font-semibold text-db-text">{team.name}</h2>
              {parentTeam && (
                <div className="text-xs text-db-muted">
                  Sub-team of <span className="text-db-text">{parentTeam.name}</span>
                  {' · '}
                  <span className="text-blue-400">Grants visible to {parentTeam.name} members via inheritance</span>
                </div>
              )}
              {subTeams.length > 0 && (
                <div className="text-xs text-db-muted mt-0.5">
                  <span className="text-blue-400">Members inherit grants from {subTeams.length} sub-team{subTeams.length > 1 ? 's' : ''}: </span>
                  {subTeams.map((s) => s.name).join(', ')}
                </div>
              )}
              {team.description && <div className="text-sm text-db-muted mt-1">{team.description}</div>}
            </div>
          )}
        </div>
        {!editing && (
          <div className="flex gap-2 flex-shrink-0">
            <button className={secondaryBtn} onClick={() => setEditing(true)}>Edit</button>
            <button
              className={dangerBtn}
              onClick={() => {
                if (window.confirm(`Delete team "${team.name}"?`)) {
                  onDelete(team.id);
                }
              }}
            >
              Delete
            </button>
          </div>
        )}
      </div>
      <div className="flex border-b border-db-border">
        <button className={tabCls('members')} onClick={() => setTab('members')}>Members</button>
        <button className={tabCls('clusters')} onClick={() => setTab('clusters')}>Cluster Access</button>
        <button className={tabCls('schemas')} onClick={() => setTab('schemas')}>Schema Access</button>
      </div>

      {tab === 'members' && <MemberTab teamId={team.id} />}
      {tab === 'clusters' && <ClusterTab teamId={team.id} parentTeamId={team.parent_id ?? null} subTeams={subTeams} />}
      {tab === 'schemas' && <SchemaTab teamId={team.id} parentTeamId={team.parent_id ?? null} subTeams={subTeams} />}
    </div>
  );
}

// ── Members tab ───────────────────────────────────────────────────────────────

function MemberTab({ teamId }: { teamId: string }) {
  const qc = useQueryClient();
  const [search, setSearch] = useState('');
  const [err, setErr] = useState('');

  const { data: members = [], isLoading } = useQuery({
    queryKey: ['team-members', teamId],
    queryFn: () => teamsAPI.listMembers(teamId),
  });

  const { data: allUsers = [] } = useQuery({
    queryKey: ['accounts'],
    queryFn: () => accountsAPI.list(),
  });

  const addMut = useMutation({
    mutationFn: (userId: string) => teamsAPI.addMember(teamId, userId),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['team-members', teamId] }); setSearch(''); setErr(''); },
    onError: (e: any) => setErr(e?.message ?? 'Add failed'),
  });

  const removeMut = useMutation({
    mutationFn: (userId: string) => teamsAPI.removeMember(teamId, userId),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['team-members', teamId] }),
    onError: (e: any) => setErr(e?.message ?? 'Remove failed'),
  });

  const existingIds = new Set(members.map((m) => m.user_id));
  const suggestions = allUsers
    .filter((u) => !existingIds.has(u.id) && u.username.toLowerCase().includes(search.toLowerCase()))
    .slice(0, 8);

  return (
    <div className="space-y-3">
      <div className="flex gap-2">
        <input
          className={inputCls}
          placeholder="Search user to add…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      </div>
      {search && suggestions.length > 0 && (
        <div className="border border-db-border rounded divide-y divide-db-border">
          {suggestions.map((u) => (
            <div key={u.id} className="flex items-center justify-between px-3 py-2 hover:bg-db-border">
              <span className="text-sm text-db-text">{u.username} <span className="text-db-muted">({u.role})</span></span>
              <button className={primaryBtn} onClick={() => addMut.mutate(u.id)}>Add</button>
            </div>
          ))}
        </div>
      )}
      {err && <div className="text-db-danger text-xs">{err}</div>}
      <div className="border border-db-border rounded divide-y divide-db-border">
        {isLoading && <div className="text-db-muted text-xs p-3">Loading…</div>}
        {!isLoading && members.length === 0 && (
          <div className="text-db-muted text-xs p-3">No members yet.</div>
        )}
        {members.map((m) => (
          <div key={m.user_id} className="flex items-center justify-between px-3 py-2">
            <span className="text-sm text-db-text">{m.username} <span className="text-db-muted">({m.role})</span></span>
            <button className={dangerBtn} onClick={() => removeMut.mutate(m.user_id)}>Remove</button>
          </div>
        ))}
      </div>
    </div>
  );
}

// ── Cluster access tab ────────────────────────────────────────────────────────

function ClusterTab({ teamId, parentTeamId, subTeams }: { teamId: string; parentTeamId: string | null; subTeams: Team[] }) {
  const qc = useQueryClient();
  const [selectedCluster, setSelectedCluster] = useState('');
  const [selectedRole, setSelectedRole] = useState<'viewer' | 'operator' | 'dba' | 'admin'>('viewer');
  const [err, setErr] = useState('');

  const { data: access = [], isLoading } = useQuery({
    queryKey: ['team-cluster-access', teamId],
    queryFn: () => teamsAPI.listClusterAccess(teamId),
  });

  const { data: clusters = [] } = useQuery({
    queryKey: ['clusters'],
    queryFn: () => clustersAPI.list(),
  });

  const grantedIds = new Set(access.map((a) => a.cluster_id));
  const availableClusters = clusters.filter((c: any) => !grantedIds.has(c.id));

  const setMut = useMutation({
    mutationFn: () => teamsAPI.setClusterAccess(teamId, selectedCluster, selectedRole),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['team-cluster-access', teamId] }); setSelectedCluster(''); setErr(''); },
    onError: (e: any) => setErr(e?.message ?? 'Grant failed'),
  });

  const delMut = useMutation({
    mutationFn: (clusterId: string) => teamsAPI.deleteClusterAccess(teamId, clusterId),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['team-cluster-access', teamId] }),
    onError: (e: any) => setErr(e?.message ?? 'Revoke failed'),
  });

  return (
    <div className="space-y-3">
      <div className="flex gap-2">
        <select
          className={inputCls}
          value={selectedCluster}
          onChange={(e) => setSelectedCluster(e.target.value)}
        >
          <option value="">Select cluster…</option>
          {availableClusters.map((c: any) => (
            <option key={c.id} value={c.id}>{c.name}</option>
          ))}
        </select>
        <select
          className="px-2 py-2 rounded bg-db-bg border border-db-border text-db-text text-sm"
          value={selectedRole}
          onChange={(e) => setSelectedRole(e.target.value as any)}
        >
          {ROLES.map((r) => <option key={r} value={r}>{r}</option>)}
        </select>
        <button className={primaryBtn} onClick={() => setMut.mutate()} disabled={!selectedCluster}>
          Grant
        </button>
      </div>
      {err && <div className="text-db-danger text-xs">{err}</div>}
      <div className="border border-db-border rounded divide-y divide-db-border">
        {isLoading && <div className="text-db-muted text-xs p-3">Loading…</div>}
        {!isLoading && access.length === 0 && (
          <div className="text-db-muted text-xs p-3">No cluster access grants yet.</div>
        )}
        {access.map((a) => (
          <div key={a.cluster_id} className="flex items-center justify-between px-3 py-2">
            <span className="text-sm text-db-text">
              {a.cluster_name} <span className="text-xs text-db-muted ml-2">role: {a.role}</span>
            </span>
            <button className={dangerBtn} onClick={() => delMut.mutate(a.cluster_id)}>Revoke</button>
          </div>
        ))}
      </div>

      {/* Sub-team inherited grants — shown on parent teams */}
      {subTeams.length > 0 && (
        <div className="space-y-1">
          <div className="text-xs text-db-muted font-medium uppercase tracking-wide">
            Inherited from sub-teams (visible to members of this team)
          </div>
          {subTeams.map((sub) => (
            <SubTeamClusterGrants key={sub.id} subTeam={sub} />
          ))}
        </div>
      )}

      {/* Parent inheritance note — shown on sub-teams */}
      {parentTeamId && (
        <div className="text-xs text-blue-400 bg-blue-950 border border-blue-900 rounded px-3 py-2">
          Members of the parent team also receive these cluster grants through inheritance.
        </div>
      )}
    </div>
  );
}

function SubTeamClusterGrants({ subTeam }: { subTeam: Team }) {
  const { data: grants = [] } = useQuery({
    queryKey: ['team-cluster-access', subTeam.id],
    queryFn: () => teamsAPI.listClusterAccess(subTeam.id),
  });
  if (grants.length === 0) return null;
  return (
    <div className="border border-db-border rounded px-3 py-2 space-y-1">
      <div className="text-xs text-db-muted font-medium">{subTeam.name}</div>
      {grants.map((g) => (
        <div key={g.cluster_id} className="flex items-center gap-2">
          <span className="text-xs text-db-text">{g.cluster_name}</span>
          <span className="text-xs text-blue-400 bg-blue-950 px-1.5 py-0.5 rounded">inherited · {g.role}</span>
        </div>
      ))}
    </div>
  );
}

// ── Schema access tab ─────────────────────────────────────────────────────────

function SchemaTab({ teamId, parentTeamId, subTeams }: { teamId: string; parentTeamId: string | null; subTeams: Team[] }) {
  const qc = useQueryClient();
  const [selectedCluster, setSelectedCluster] = useState('');
  const [schemasInput, setSchemasInput] = useState('');
  const [err, setErr] = useState('');

  const { data: access = [], isLoading } = useQuery({
    queryKey: ['team-schema-access', teamId],
    queryFn: () => teamsAPI.listSchemaAccess(teamId),
  });

  const { data: clusterAccess = [] } = useQuery({
    queryKey: ['team-cluster-access', teamId],
    queryFn: () => teamsAPI.listClusterAccess(teamId),
  });

  const setMut = useMutation({
    mutationFn: () => {
      const schemas = schemasInput.split(',').map((s) => s.trim()).filter(Boolean);
      return teamsAPI.setSchemaAccess(teamId, selectedCluster, schemas);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['team-schema-access', teamId] }); setSelectedCluster(''); setSchemasInput(''); setErr(''); },
    onError: (e: any) => setErr(e?.message ?? 'Set failed'),
  });

  const delMut = useMutation({
    mutationFn: ({ clusterId, schema }: { clusterId: string; schema: string }) =>
      teamsAPI.deleteSchemaAccess(teamId, clusterId, schema),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['team-schema-access', teamId] }),
    onError: (e: any) => setErr(e?.message ?? 'Delete failed'),
  });

  return (
    <div className="space-y-3">
      <div className="text-xs text-db-muted">
        Restrict which MySQL schemas this team can access on a cluster.
        Leave empty (no rows) for unrestricted access. Use <code>*</code> to explicitly allow all schemas.
      </div>
      <div className="flex gap-2">
        <select
          className={inputCls}
          value={selectedCluster}
          onChange={(e) => setSelectedCluster(e.target.value)}
        >
          <option value="">Select cluster…</option>
          {clusterAccess.map((a) => (
            <option key={a.cluster_id} value={a.cluster_id}>{a.cluster_name}</option>
          ))}
        </select>
        <input
          className={inputCls}
          placeholder="schemas (comma-separated, e.g. payments,orders)"
          value={schemasInput}
          onChange={(e) => setSchemasInput(e.target.value)}
        />
        <button className={primaryBtn} onClick={() => setMut.mutate()} disabled={!selectedCluster}>
          Set
        </button>
      </div>
      {err && <div className="text-db-danger text-xs">{err}</div>}
      <div className="border border-db-border rounded divide-y divide-db-border">
        {isLoading && <div className="text-db-muted text-xs p-3">Loading…</div>}
        {!isLoading && access.length === 0 && (
          <div className="text-db-muted text-xs p-3">No schema restrictions — all schemas visible on granted clusters.</div>
        )}
        {access.map((a) => (
          <div key={`${a.cluster_id}`} className="px-3 py-2">
            <div className="flex items-center justify-between mb-1">
              <span className="text-sm font-medium text-db-text">{a.cluster_name}</span>
            </div>
            <div className="flex flex-wrap gap-1">
              {a.schemas.map((s) => (
                <span key={s} className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-db-border text-xs text-db-text">
                  {s}
                  <button
                    className="text-db-muted hover:text-db-danger"
                    onClick={() => delMut.mutate({ clusterId: a.cluster_id, schema: s })}
                  >
                    ×
                  </button>
                </span>
              ))}
            </div>
          </div>
        ))}
      </div>

      {subTeams.length > 0 && (
        <div className="space-y-1">
          <div className="text-xs text-db-muted font-medium uppercase tracking-wide">
            Inherited schema restrictions from sub-teams
          </div>
          {subTeams.map((sub) => (
            <SubTeamSchemaGrants key={sub.id} subTeam={sub} />
          ))}
        </div>
      )}

      {parentTeamId && (
        <div className="text-xs text-blue-400 bg-blue-950 border border-blue-900 rounded px-3 py-2">
          Members of the parent team also receive these schema restrictions through inheritance.
        </div>
      )}
    </div>
  );
}

function SubTeamSchemaGrants({ subTeam }: { subTeam: Team }) {
  const { data: grants = [] } = useQuery({
    queryKey: ['team-schema-access', subTeam.id],
    queryFn: () => teamsAPI.listSchemaAccess(subTeam.id),
  });
  if (grants.length === 0) return null;
  return (
    <div className="border border-db-border rounded px-3 py-2 space-y-1">
      <div className="text-xs text-db-muted font-medium">{subTeam.name}</div>
      {grants.map((g) => (
        <div key={g.cluster_id} className="space-y-0.5">
          <div className="text-xs text-db-text">{g.cluster_name}</div>
          <div className="flex flex-wrap gap-1">
            {g.schemas.map((s) => (
              <span key={s} className="px-1.5 py-0.5 rounded text-xs text-blue-200 bg-blue-950 border border-blue-900">
                {s} <span className="text-blue-500">inherited</span>
              </span>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
