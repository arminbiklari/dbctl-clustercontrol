import React, { useState } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import RefreshButton from './RefreshButton';
import { usersAPI } from '@/api/endpoints';

interface UserManagementProps {
  cluster: string;
}

export const UserManagement: React.FC<UserManagementProps> = ({ cluster }) => {
  const [expandedUser, setExpandedUser] = useState<string | null>(null);
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [newUser, setNewUser] = useState({ username: '', host: '%', password: '' });
  const [showPasswordChange, setShowPasswordChange] = useState<string | null>(null);
  const [newPassword, setNewPassword] = useState('');

  const { data: users, refetch: refetchUsers } = useQuery({
    queryKey: ['users', cluster],
    queryFn: () => usersAPI.list(cluster),
    enabled: !!cluster,
  });

  const { data: grants } = useQuery({
    queryKey: ['userGrants', cluster, expandedUser],
    queryFn: () => {
      if (!expandedUser) return null;
      const [username, host] = expandedUser.split('@');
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
    onSuccess: () => refetchUsers(),
  });

  const changePasswordMutation = useMutation({
    mutationFn: (data: { username: string; host: string; password: string }) =>
      usersAPI.changePassword(cluster, data.username, data.host, data.password),
    onSuccess: () => {
      setShowPasswordChange(null);
      setNewPassword('');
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
      <div className="overflow-x-auto bg-gray-800 rounded border border-gray-700">
        <table className="w-full text-sm">
          <thead className="bg-gray-900 border-b border-gray-700">
            <tr>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Username</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Host</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Locked</th>
              <th className="px-4 py-2 text-left font-semibold text-gray-200">Pwd Expired</th>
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
                    <td className="px-4 py-2 text-gray-400">{u.host}</td>
                    <td className="px-4 py-2">
                      <span className={u.account_locked ? 'text-red-400' : 'text-green-400'}>
                        {u.account_locked ? '🔒' : '✓'}
                      </span>
                    </td>
                    <td className="px-4 py-2">
                      <span className={u.password_expired ? 'text-red-400' : 'text-green-400'}>
                        {u.password_expired ? '⚠️' : '✓'}
                      </span>
                    </td>
                    <td className="px-4 py-2 text-center">
                      <button
                        onClick={() => setExpandedUser(isExpanded ? null : userKey)}
                        className="text-blue-400 hover:text-blue-300 mr-3"
                      >
                        {isExpanded ? '▼' : '▶'} Expand
                      </button>
                      <button
                        onClick={() => dropMutation.mutate({ username: u.username, host: u.host })}
                        className="text-red-400 hover:text-red-300"
                      >
                        Drop
                      </button>
                    </td>
                  </tr>

                  {isExpanded && (
                    <tr className="bg-gray-700 bg-opacity-50 border-b border-gray-700">
                      <td colSpan={5} className="px-4 py-3">
                        <div className="space-y-3">
                          {/* Grants */}
                          <div>
                            <h4 className="font-semibold text-gray-200 mb-2">Grants:</h4>
                            {grants?.length ? (
                              <div className="space-y-1">
                                {grants.map((g, i) => (
                                  <pre
                                    key={i}
                                    className="bg-gray-900 p-2 rounded text-xs text-gray-300 overflow-auto"
                                  >
                                    {g.grant_sql}
                                  </pre>
                                ))}
                              </div>
                            ) : (
                              <div className="text-gray-400 text-sm">No grants assigned</div>
                            )}
                          </div>

                          {/* Password Change */}
                          {showPasswordChange === userKey ? (
                            <div className="bg-gray-800 p-3 rounded">
                              <input
                                type="password"
                                placeholder="New password"
                                value={newPassword}
                                onChange={(e) => setNewPassword(e.target.value)}
                                className="w-full px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 mb-2"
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
                                  className="flex-1 px-2 py-1 bg-blue-600 hover:bg-blue-700 text-white rounded text-sm"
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
                              🔑 Change Password
                            </button>
                          )}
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

      {!users || users.length === 0 && (
        <div className="text-gray-400 text-center py-8">No users found</div>
      )}
    </div>
  );
};
