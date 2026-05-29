import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { clustersAPI } from '@/api/endpoints';
import { LineChart, Line, XAxis, YAxis, CartesianGrid, Tooltip, ResponsiveContainer } from 'recharts';
import { Activity, Clock, Users, Zap } from 'lucide-react';

interface StatusDashboardProps {
  cluster: string;
}

function StatusDashboard({ cluster }: StatusDashboardProps) {
  // Fetch cluster status and metrics
  const { data: status, isLoading: statusLoading } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: async () => {
      const response = await clustersAPI.status(cluster);
      return response.data;
    },
    refetchInterval: 10000, // Auto-refresh every 10s
  });

  const { data: metrics, isLoading: metricsLoading } = useQuery({
    queryKey: ['cluster-metrics', cluster],
    queryFn: async () => {
      const response = await clustersAPI.metrics(cluster);
      return response.data;
    },
    refetchInterval: 30000,
  });

  // Sample data for lag timeline (would be populated from real data)
  const lagData = [
    { time: '00:00', lag: 0 },
    { time: '05:00', lag: 2 },
    { time: '10:00', lag: 1 },
    { time: '15:00', lag: 3 },
    { time: '20:00', lag: 0 },
  ];

  if (statusLoading || metricsLoading) {
    return (
      <div className="flex items-center justify-center h-full">
        <div className="text-db-muted">Loading cluster status...</div>
      </div>
    );
  }

  if (!status || !metrics) {
    return (
      <div className="flex items-center justify-center h-full">
        <div className="text-db-muted">Failed to load cluster data</div>
      </div>
    );
  }

  const healthyNodes = status.nodes.filter((n) => n.reachable).length;
  const totalNodes = status.nodes.length;
  const healthPercentage = Math.round((healthyNodes / totalNodes) * 100);

  return (
    <div className="space-y-6">
      {/* KPI Cards */}
      <div className="grid grid-cols-4 gap-4">
        {/* Master Uptime */}
        <div className="bg-db-surface border border-db-border rounded-lg p-4">
          <div className="flex items-center justify-between mb-2">
            <span className="text-db-muted text-xs font-semibold uppercase">Master Uptime</span>
            <Clock className="w-4 h-4 text-db-warning" />
          </div>
          <div className="text-2xl font-bold text-db-text">
            {metrics.master_uptime ? `${Math.floor(metrics.master_uptime / 86400)}d` : '—'}
          </div>
          <div className="text-xs text-db-muted mt-1">Replication running</div>
        </div>

        {/* Avg Replica Lag */}
        <div className="bg-db-surface border border-db-border rounded-lg p-4">
          <div className="flex items-center justify-between mb-2">
            <span className="text-db-muted text-xs font-semibold uppercase">Avg Lag</span>
            <Zap
              className={`w-4 h-4 ${
                metrics.avg_replica_lag < 5 ? 'text-db-success' : 'text-db-warning'
              }`}
            />
          </div>
          <div className="text-2xl font-bold text-db-text">
            {metrics.avg_replica_lag.toFixed(1)}s
          </div>
          <div className="text-xs text-db-muted mt-1">Max: {metrics.max_replica_lag}s</div>
        </div>

        {/* Connections */}
        <div className="bg-db-surface border border-db-border rounded-lg p-4">
          <div className="flex items-center justify-between mb-2">
            <span className="text-db-muted text-xs font-semibold uppercase">Connections</span>
            <Users className="w-4 h-4 text-db-accent" />
          </div>
          <div className="text-2xl font-bold text-db-text">{metrics.connection_count}</div>
          <div className="text-xs text-db-muted mt-1">Total active</div>
        </div>

        {/* QPS */}
        <div className="bg-db-surface border border-db-border rounded-lg p-4">
          <div className="flex items-center justify-between mb-2">
            <span className="text-db-muted text-xs font-semibold uppercase">QPS</span>
            <Activity className="w-4 h-4 text-db-success" />
          </div>
          <div className="text-2xl font-bold text-db-text">{metrics.qps.toFixed(0)}</div>
          <div className="text-xs text-db-muted mt-1">Queries per sec</div>
        </div>
      </div>

      {/* Health Status */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <div className="mb-4">
          <h3 className="text-db-muted text-xs font-semibold uppercase mb-3">Cluster Health</h3>
          <div className="flex items-center gap-4">
            <div className="flex-1">
              <div className="w-full bg-db-border rounded-full h-2">
                <div
                  className={`h-2 rounded-full ${
                    healthPercentage >= 80
                      ? 'bg-db-success'
                      : healthPercentage >= 50
                        ? 'bg-db-warning'
                        : 'bg-db-danger'
                  }`}
                  style={{ width: `${healthPercentage}%` }}
                />
              </div>
            </div>
            <div className="text-right">
              <div className="text-2xl font-bold text-db-text">{healthPercentage}%</div>
              <div className="text-xs text-db-muted">
                {healthyNodes}/{totalNodes} nodes healthy
              </div>
            </div>
          </div>
        </div>
      </div>

      {/* Replication Lag Timeline */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4">
        <h3 className="text-db-muted text-xs font-semibold uppercase mb-4">Replication Lag (24h)</h3>
        <ResponsiveContainer width="100%" height={300}>
          <LineChart data={lagData}>
            <CartesianGrid strokeDasharray="3 3" stroke="#2a2d3a" />
            <XAxis dataKey="time" stroke="#64748b" />
            <YAxis stroke="#64748b" />
            <Tooltip
              contentStyle={{ backgroundColor: '#1a1d27', border: '1px solid #2a2d3a' }}
              labelStyle={{ color: '#e2e8f0' }}
            />
            <Line
              type="monotone"
              dataKey="lag"
              stroke="#4f8ef7"
              dot={false}
              strokeWidth={2}
            />
          </LineChart>
        </ResponsiveContainer>
      </div>

      {/* Nodes Status Table */}
      <div className="bg-db-surface border border-db-border rounded-lg p-4 overflow-x-auto">
        <h3 className="text-db-muted text-xs font-semibold uppercase mb-4">Node Status</h3>
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-db-border">
              <th className="text-left py-2 text-db-muted font-semibold text-xs uppercase px-3">
                Node
              </th>
              <th className="text-left py-2 text-db-muted font-semibold text-xs uppercase px-3">
                Role
              </th>
              <th className="text-left py-2 text-db-muted font-semibold text-xs uppercase px-3">
                Status
              </th>
              <th className="text-left py-2 text-db-muted font-semibold text-xs uppercase px-3">
                Lag
              </th>
              <th className="text-left py-2 text-db-muted font-semibold text-xs uppercase px-3">
                Version
              </th>
            </tr>
          </thead>
          <tbody>
            {status.nodes.map((node) => (
              <tr key={node.hostname} className="border-b border-db-border hover:bg-db-bg">
                <td className="py-3 px-3 font-mono text-db-text">{node.hostname}</td>
                <td className="py-3 px-3">
                  <span
                    className={`px-2 py-1 rounded text-xs font-semibold ${
                      node.is_master
                        ? 'bg-db-accent bg-opacity-20 text-db-accent'
                        : 'bg-db-muted bg-opacity-20 text-db-muted'
                    }`}
                  >
                    {node.is_master ? 'Master' : 'Replica'}
                  </span>
                </td>
                <td className="py-3 px-3">
                  <span
                    className={`inline-block w-2 h-2 rounded-full mr-2 ${
                      node.reachable ? 'bg-db-success' : 'bg-db-danger'
                    }`}
                  />
                  {node.reachable ? 'Up' : 'Down'}
                </td>
                <td className="py-3 px-3 text-db-muted">
                  {node.replica_status?.seconds_behind_source !== undefined
                    ? `${node.replica_status.seconds_behind_source}s`
                    : '—'}
                </td>
                <td className="py-3 px-3 text-db-muted text-xs">{node.server_version}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export default StatusDashboard;
