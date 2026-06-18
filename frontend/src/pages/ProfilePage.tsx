import { useQuery } from '@tanstack/react-query';
import { teamsAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';

export default function ProfilePage() {
  const { user } = useAuthStore();

  const { data, isLoading, error } = useQuery({
    queryKey: ['my-teams'],
    queryFn: () => teamsAPI.myTeams(),
  });

  const memberships = data?.memberships ?? [];
  const clusterRoles = data?.cluster_roles ?? {};
  const allowedSchemas = data?.allowed_schemas ?? {};

  const clusterNames = Object.keys(clusterRoles);

  return (
    <div className="p-6 max-w-2xl space-y-6">
      {/* Identity */}
      <div className="space-y-1">
        <h1 className="text-xl font-semibold text-db-text">Profile</h1>
        <div className="text-sm text-db-muted">
          <span className="text-db-text font-medium">{user?.username}</span>
          {' · '}
          <span className="capitalize">{user?.role}</span>
        </div>
      </div>

      {/* Team memberships */}
      <section className="space-y-2">
        <h2 className="text-sm font-semibold text-db-text uppercase tracking-wide">Team Memberships</h2>
        {isLoading && <div className="text-db-muted text-sm">Loading…</div>}
        {error && <div className="text-db-danger text-sm">Failed to load team data.</div>}
        {!isLoading && memberships.length === 0 && (
          <div className="text-db-muted text-sm">Not a member of any team.</div>
        )}
        <div className="space-y-1">
          {memberships.map((m) => (
            <div key={m.team_id} className="flex items-center gap-2 px-3 py-2 rounded bg-db-surface border border-db-border">
              {m.parent_id && <span className="text-db-muted text-xs">↳</span>}
              <span className="text-sm text-db-text">{m.team_name}</span>
              {m.parent_id && (
                <span className="text-xs text-db-muted ml-auto">sub-team</span>
              )}
            </div>
          ))}
        </div>
      </section>

      {/* Effective cluster access */}
      <section className="space-y-2">
        <h2 className="text-sm font-semibold text-db-text uppercase tracking-wide">Effective Cluster Access</h2>
        {!isLoading && clusterNames.length === 0 && (
          <div className="text-db-muted text-sm">
            {memberships.length === 0
              ? 'No team-based cluster grants. Access is determined by your account role.'
              : 'No cluster access grants configured for your teams.'}
          </div>
        )}
        <div className="border border-db-border rounded divide-y divide-db-border">
          {clusterNames.map((clusterName) => {
            const role = clusterRoles[clusterName];
            const schemas = allowedSchemas[clusterName] ?? [];
            return (
              <div key={clusterName} className="px-3 py-2 space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-sm font-medium text-db-text">{clusterName}</span>
                  <RoleBadge role={role} />
                </div>
                {schemas.length > 0 && (
                  <div className="flex flex-wrap gap-1 mt-1">
                    <span className="text-xs text-db-muted mr-1">schemas:</span>
                    {schemas.map((s) => (
                      <span key={s} className="px-1.5 py-0.5 rounded bg-db-border text-xs text-db-text">
                        {s}
                      </span>
                    ))}
                  </div>
                )}
                {schemas.length === 0 && (
                  <div className="text-xs text-db-muted">All schemas accessible</div>
                )}
              </div>
            );
          })}
        </div>
      </section>

      {clusterNames.length > 0 && (
        <p className="text-xs text-db-muted">
          Effective role shown is the ceiling applied by your team grants.
          Your account role may be further capped per cluster.
        </p>
      )}
    </div>
  );
}

function RoleBadge({ role }: { role: string }) {
  const colors: Record<string, string> = {
    admin:    'bg-purple-900 text-purple-200',
    dba:      'bg-blue-900 text-blue-200',
    operator: 'bg-yellow-900 text-yellow-200',
    viewer:   'bg-db-border text-db-muted',
  };
  return (
    <span className={`px-2 py-0.5 rounded text-xs font-medium ${colors[role] ?? 'bg-db-border text-db-muted'}`}>
      {role}
    </span>
  );
}
