import React, { useState } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import RefreshButton from './RefreshButton';
import { usersAPI } from '@/api/endpoints';

interface UserManagementProps {
  cluster: string;
}

const COMMON_PRIVILEGES = [
  'SELECT', 'INSERT', 'UPDATE', 'DELETE', 'CREATE', 'DROP',
  'INDEX', 'ALTER', 'REFERENCES', 'EXECUTE', 'LOCK TABLES',
  'CREATE VIEW', 'SHOW VIEW', 'CREATE ROUTINE', 'ALTER ROUTINE',
  'EVENT', 'TRIGGER',
];

export const UserManagement: React.FC<UserManagementProps> = ({ cluster }) => {
  const [expandedUser, setExpandedUser] = useState<string | null>(null);
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [newUser, setNewUser] = useState({ username: '', host: '%', password: '' });
  const [showPasswordChange, setShowPasswordChange] = useState<string | null>(null);
  const [newPassword, setNewPassword] = useState('');
  const [showGrantForm, setShowGrantForm] = useState<string | null>(null);
  const [grantForm, setGrantForm] = useState({ database: '*', privileges: 'SELECT' });

  const { data: users, refetch: refetchUsers } = useQuery({
    queryKey: ['users', cluster],
    queryFn: () => usersAPI.list(cluster),
    enabled: !!cluster,
  });

  const { data: grants, refetch: refetchGrants } = useQuery({
    queryKey: ['userGrants', cluster, expandedUser],
    queryFn: () => {
      if (!expandedUser) return null;
      const atIdx = expandedUser.lastIndexOf('@');
      const username = expandedUser.slice(0, atIdx);
      const host = expandedUser.slice(atIdx + 1);
      return usersAPI.grants(cluster, username, host);
    },
    enabled: !!cluster && !!expandedUser,
  });

  const createMutation = useMutation({
    mutationFn: () =>
      usersAPI.create(cluster, newUser.username, newUser.host, newUser.password),
    onSuccess: () => {
      refetchUsers();
      setShowCreateForm(false);
      setNewUser({ username: '', host: '%', password: '' });
    },
  });

  const dropMutation = useMutation({
    mutationFn: (data: { username: string; host: string }) =>
      usersAPI.drop(cluster, data.username, data.host),
    onSuccess: () => {
      refetchUsers();
      setExpandedUser(null);
    },
  });

  const changePasswordMutation = useMutation({
    mutationFn: (data: { username: string; host: string; password: string }) =>
      usersAPI.changePassword(cluster, data.username, data.host, data.password),
    onSuccess: () => {
      setShowPasswordChange(null);
      setNewPassword('');
    },
  });

  const grantMutation = useMutation({
    mutationFn: (data: { username: string; host: string; database: string; privileges: string }) =>
      usersAPI.grant(cluster, data.username, data.host, data.privileges, data.database),
    onSuccess: () => {
      setShowGrantForm(null);
      setGrantForm({ database: '*', privileges: 'SELECT' });
      refetchGrants();
    },
  });


  return (
    <div className="space-y-4 p-4">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-100">User Management</h2>
        <div className="flex gap-2">
          <button
            onClick={() => setShowCreateForm(!showCreateForm)}
            className="px-3 py-1 bg-green-600 hover:bg-green-700 text-white rounded text-sm"
          >
            + New User
          </button>
          <RefreshButton onRefresh={() => refetchUsers()} />
        </div>
      </div>

      {/* Create Form */}
      {showCreateForm && (
        <div className="bg-gray-800 border border-gray-700 p-4 rounded">
          <h3 className="font-semibold text-gray-100 mb-3">Create New User</h3>
          <div className="space-y-3">
            <input
              type="text"
              placeholder="Username"
              value={newUser.username}
              onChange={(e) => setNewUser({ ...newUser, username: e.target.value })}
              className="w-full px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
            />
            <input
              type="text"
              placeholder="Host (default: %)"
              value={newUser.host}
              onChange={(e) => setNewUser({ ...newUser, host: e.target.value })}
              className="w-full px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
            />
            <input
              type="password"
              placeholder="Password"
              value={newUser.password}
              onChange={(e) => setNewUser({ ...newUser, password: e.target.value })}
              className="w-full px-3 py-2 bg-gray-700 border border-gray-600 rounded text-gray-100"
            />
            <div className="flex gap-2">
              <button
                onClick={() => createMutation.mutate()}
                className="flex-1 px-3 py-2 bg-green-600 hover:bg-green-700 text-white rounded"
              >
                Create
              </button>
              <button
                onClick={() => setShowCreateForm(false)}
                className="flex-1 px-3 py-2 bg-gray-600 hover:bg-gray-700 text-white rounded"
              >
                Cancel
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Users Table */}
      <div className="bg-gray-800 rounded border border-gray-700">
        <table className="w-full text-sm">
          <thead className="bg-gray-900 border-b border-gray-700">
            <tr>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Username</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Host</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Status</th>
              <th className="px-4 py-2 text-center font-semibold text-gray-200">Actions</th>
            </tr>
          </thead>
          <tbody>
            {users?.map(u => {
              const userKey = `${u.username}@${u.host}`;
              const isExpanded = expandedUser === userKey;

              return (
                <React.Fragment key={userKey}>
                  <tr className="border-b border-gray-700 hover:bg-gray-750">
                    <td className="px-4 py-2 text-gray-300 font-mono">{u.username}</td>
                    <td className="px-4 py-2 text-gray-400 font-mono text-xs">{u.host}</td>
                    <td className="px-4 py-2">
                      <div className="flex gap-1 flex-wrap">
                        {u.account_locked ? (
                          <span className="px-1.5 py-0.5 text-xs rounded bg-red-900/50 text-red-300 border border-red-700">
                            Locked
                          </span>
                        ) : null}
                        {u.password_expired ? (
                          <span className="px-1.5 py-0.5 text-xs rounded bg-orange-900/50 text-orange-300 border border-orange-700">
                            Pwd Expired
                          </span>
                        ) : null}
                        {!u.account_locked && !u.password_expired ? (
                          <span className="text-xs text-gray-500">Active</span>
                        ) : null}
                      </div>
                    </td>
                    <td className="px-4 py-2 text-center whitespace-nowrap">
                      <button
                        onClick={() => setExpandedUser(isExpanded ? null : userKey)}
                        className="text-blue-400 hover:text-blue-300 mr-3 text-xs"
                      >
                        {isExpanded ? '▼ Collapse' : '▶ Expand'}
                      </button>
                      <button
                        onClick={() => {
                          if (confirm(`Drop user ${u.username}@${u.host}?`)) {
                            dropMutation.mutate({ username: u.username, host: u.host });
                          }
                        }}
                        disabled={dropMutation.isPending}
                        className="text-red-400 hover:text-red-300 text-xs disabled:opacity-50"
                      >
                        Drop
                      </button>
                    </td>
                  </tr>

                  {isExpanded && (
                    <tr className="bg-gray-700/40 border-b border-gray-700">
                      <td colSpan={4} className="px-4 py-4">
                        <div className="space-y-4 max-w-full">

                          {/* Grants section */}
                          <div>
                            <div className="flex items-center justify-between mb-2">
                              <h4 className="font-semibold text-gray-200 text-sm">Privileges</h4>
                              <button
                                onClick={() => setShowGrantForm(showGrantForm === userKey ? null : userKey)}
                                className="px-2 py-1 bg-blue-700 hover:bg-blue-600 text-white rounded text-xs"
                              >
                                + Grant
                              </button>
                            </div>

                            {/* Grant form */}
                            {showGrantForm === userKey && (
                              <div className="bg-gray-800 border border-gray-600 p-3 rounded mb-3 space-y-2">
                                <div className="grid grid-cols-2 gap-2">
                                  <div>
                                    <label className="text-xs text-gray-400 block mb-1">Database</label>
                                    <input
                                      type="text"
                                      placeholder="database or *.*"
                                      value={grantForm.database}
                                      onChange={(e) => setGrantForm({ ...grantForm, database: e.target.value })}
                                      className="w-full px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs"
                                    />
                                  </div>
                                  <div>
                                    <label className="text-xs text-gray-400 block mb-1">Privileges (comma-separated)</label>
                                    <input
                                      type="text"
                                      placeholder="SELECT, INSERT, UPDATE"
                                      value={grantForm.privileges}
                                      onChange={(e) => setGrantForm({ ...grantForm, privileges: e.target.value })}
                                      className="w-full px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-xs"
                                    />
                                  </div>
                                </div>
                                <div className="flex flex-wrap gap-1 mt-1">
                                  {COMMON_PRIVILEGES.map(p => (
                                    <button
                                      key={p}
                                      onClick={() => {
                                        const current = grantForm.privileges.split(',').map(s => s.trim()).filter(Boolean);
                                        const idx = current.indexOf(p);
                                        if (idx >= 0) {
                                          current.splice(idx, 1);
                                        } else {
                                          current.push(p);
                                        }
                                        setGrantForm({ ...grantForm, privileges: current.join(', ') });
                                      }}
                                      className={`px-1.5 py-0.5 text-xs rounded border transition-colors ${
                                        grantForm.privileges.split(',').map(s => s.trim()).includes(p)
                                          ? 'bg-blue-700 border-blue-500 text-white'
                                          : 'bg-gray-700 border-gray-600 text-gray-300 hover:border-blue-500'
                                      }`}
                                    >
                                      {p}
                                    </button>
                                  ))}
                                </div>
                                {grantMutation.isError && (
                                  <p className="text-xs text-red-400">{String((grantMutation.error as any)?.message)}</p>
                                )}
                                <div className="flex gap-2">
                                  <button
                                    onClick={() => grantMutation.mutate({
                                      username: u.username,
                                      host: u.host,
                                      database: grantForm.database,
                                      privileges: grantForm.privileges,
                                    })}
                                    disabled={grantMutation.isPending}
                                    className="px-3 py-1 bg-blue-600 hover:bg-blue-700 text-white rounded text-xs disabled:opacity-50"
                                  >
                                    {grantMutation.isPending ? 'Granting…' : 'Grant'}
                                  </button>
                                  <button
                                    onClick={() => setShowGrantForm(null)}
                                    className="px-3 py-1 bg-gray-600 hover:bg-gray-700 text-white rounded text-xs"
                                  >
                                    Cancel
                                  </button>
                                </div>
                              </div>
                            )}

                            {grants?.length ? (
                              <div className="space-y-1">
                                {grants.map((g, i) => (
                                  <div key={i} className="bg-gray-900 p-2 rounded flex items-start gap-2">
                                    <pre className="text-xs text-gray-300 whitespace-pre-wrap break-all flex-1 min-w-0">
                                      {g.grant_sql}
                                    </pre>
                                  </div>
                                ))}
                              </div>
                            ) : (
                              <div className="text-gray-400 text-sm">No grants assigned</div>
                            )}
                          </div>

                          {/* Password Change */}
                          <div>
                            <h4 className="font-semibold text-gray-200 text-sm mb-2">Change Password</h4>
                            {showPasswordChange === userKey ? (
                              <div className="bg-gray-800 border border-gray-600 p-3 rounded space-y-2">
                                <input
                                  type="password"
                                  placeholder="New password"
                                  value={newPassword}
                                  onChange={(e) => setNewPassword(e.target.value)}
                                  className="w-full px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
                                />
                                <div className="flex gap-2">
                                  <button
                                    onClick={() =>
                                      changePasswordMutation.mutate({
                                        username: u.username,
                                        host: u.host,
                                        password: newPassword,
                                      })
                                    }
                                    disabled={changePasswordMutation.isPending}
                                    className="flex-1 px-2 py-1 bg-blue-600 hover:bg-blue-700 text-white rounded text-sm disabled:opacity-50"
                                  >
                                    Save
                                  </button>
                                  <button
                                    onClick={() => setShowPasswordChange(null)}
                                    className="flex-1 px-2 py-1 bg-gray-600 hover:bg-gray-700 text-white rounded text-sm"
                                  >
                                    Cancel
                                  </button>
                                </div>
                              </div>
                            ) : (
                              <button
                                onClick={() => setShowPasswordChange(userKey)}
                                className="px-3 py-1 bg-orange-600 hover:bg-orange-700 text-white rounded text-sm"
                              >
                                Change Password
                              </button>
                            )}
                          </div>

                        </div>
                      </td>
                    </tr>
                  )}
                </React.Fragment>
              );
            })}
          </tbody>
        </table>
      </div>

      {(!users || users.length === 0) && (
        <div className="text-gray-400 text-center py-8">No users found</div>
      )}
    </div>
  );
};
