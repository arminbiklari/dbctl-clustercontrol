import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { replicationAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import { useConfirm } from '@/components/ui/ConfirmProvider';
import Warning from '@mui/icons-material/Warning';
import FlashOn from '@mui/icons-material/FlashOn';
import OperationsList from './OperationsList';
import RefreshButton from './RefreshButton';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';

interface ReplicationPanelProps {
  cluster: string;
}

function ReplicationPanel({ cluster }: ReplicationPanelProps) {
  const confirmDialog = useConfirm();
  const [selectedMaster, setSelectedMaster] = useState('');
  const [skipCheck, setSkipCheck] = useState(false);
  const [allowBackup, setAllowBackup] = useState(false);
  const { user } = useAuthStore();
  const queryClient = useQueryClient();

  const { data: candidates = [], refetch: refetchCandidates, isFetching: candidatesFetching } = useQuery({
    queryKey: ['replication-candidates', cluster],
    queryFn: async () => {
      const response = await replicationAPI.candidates(cluster);
      return response || [];
    },
  });

  const changeMasterMutation = useMutation({
    mutationFn: async (dryRun: boolean) => {
      if (dryRun) {
        return await replicationAPI.changeMasterDryRun(cluster, {
          new_master: selectedMaster,
          skip_master_check: skipCheck,
          allow_backup_node: allowBackup,
        });
      } else {
        return await replicationAPI.changeMaster(cluster, {
          new_master: selectedMaster,
          skip_master_check: skipCheck,
          allow_backup_node: allowBackup,
        });
      }
    },
    onSuccess: () => {
      // Refresh the inline jobs list so the new job appears immediately.
      queryClient.invalidateQueries({ queryKey: ['jobs'] });
    },
  });

  const handleDryRun = () => {
    changeMasterMutation.mutate(true);
  };

  const handleExecute = async () => {
    const ok = await confirmDialog({
      title: 'Execute Change Master',
      description: `Promotes ${selectedMaster || 'the selected replica'} to master. The current master will stop accepting writes immediately.`,
      action: 'Execute Failover',
      variant: 'destructive',
      confirmPhrase: 'failover',
    });
    if (!ok) return;
    changeMasterMutation.mutate(false);
  };

  const canExecute = user?.role === 'admin' || user?.role === 'operator';

  const eligibleCandidates = candidates.filter((c) => c.eligible);

  return (
    <div className="space-y-6">
      {!canExecute && (
        <div className="bg-db-danger bg-opacity-20 border border-db-danger rounded-lg p-4 flex items-start gap-3">
          <Warning className="w-5 h-5 text-db-danger flex-shrink-0 mt-0.5" />
          <div>
            <p className="font-semibold text-db-danger">Permission Denied</p>
            <p className="text-sm text-db-muted mt-1">
              Only Admin and Operator roles can execute replication operations.
            </p>
          </div>
        </div>
      )}

      {/* Change Master Form */}
      <div className="bg-db-surface border border-db-border rounded-lg p-6">
        <h2 className="text-db-text font-semibold mb-6 flex items-center gap-2">
          <FlashOn className="w-5 h-5 text-db-warning" />
          Change Master / Failover
        </h2>

        <div className="space-y-4">
          {/* New Master Selection */}
          <div>
            <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
              New Master Node
            </label>
            <select
              value={selectedMaster}
              onChange={(e) => setSelectedMaster(e.target.value)}
              disabled={!canExecute}
              className="w-full px-3 py-2 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent disabled:opacity-50"
            >
              <option value="">Auto-select (Recommended)</option>
              {eligibleCandidates.map((c) => (
                <option key={c.node_status?.hostname} value={c.node_status?.hostname || ''}>
                  {c.node_status?.hostname} (score: {c.score})
                </option>
              ))}
            </select>
          </div>

          {/* Options */}
          <div className="space-y-3">
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={skipCheck}
                onChange={(e) => setSkipCheck(e.target.checked)}
                disabled={!canExecute}
                className="w-4 h-4"
              />
              <span className="text-db-text text-sm">Skip master check</span>
            </label>
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={allowBackup}
                onChange={(e) => setAllowBackup(e.target.checked)}
                disabled={!canExecute}
                className="w-4 h-4"
              />
              <span className="text-db-text text-sm">Allow backup nodes</span>
            </label>
          </div>

          {/* Action Buttons */}
          <div className="flex gap-3 pt-4">
            <button
              onClick={handleDryRun}
              disabled={!canExecute || changeMasterMutation.isPending}
              className="flex-1 px-4 py-2 rounded border border-db-border text-db-accent hover:bg-db-border disabled:opacity-50"
            >
              {changeMasterMutation.isPending ? 'Running...' : '▶ Dry Run'}
            </button>
            <button
              onClick={handleExecute}
              disabled={!canExecute || changeMasterMutation.isPending}
              className="flex-1 px-4 py-2 rounded bg-db-danger text-white hover:opacity-90 disabled:opacity-50"
            >
              {changeMasterMutation.isPending ? 'Executing...' : '⚡ Execute Change Master'}
            </button>
          </div>
        </div>
      </div>

      {/* Candidate Ranking */}
      <div className="bg-db-surface border border-db-border rounded-lg p-6">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-db-muted text-xs font-semibold uppercase">Candidate Ranking</h3>
          <RefreshButton onRefresh={() => refetchCandidates()} busy={candidatesFetching} />
        </div>
        {candidates.length === 0 ? (
          <div className="text-center py-8 text-db-muted">No candidates available</div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-db-border">
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">
                    Node
                  </th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">
                    Eligibility
                  </th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">
                    Score
                  </th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">
                    Reasons
                  </th>
                </tr>
              </thead>
              <tbody>
                {candidates.map((c) => (
                  <tr key={c.node_status?.hostname} className="border-b border-db-border">
                    <td className="py-2 px-3 font-mono text-db-text">
                      {c.node_status?.hostname || '—'}
                    </td>
                    <td className="py-2 px-3">
                      <span
                        className={`px-2 py-1 rounded text-xs font-semibold ${
                          c.eligible
                            ? 'bg-db-success bg-opacity-20 text-db-success'
                            : 'bg-db-danger bg-opacity-20 text-db-danger'
                        }`}
                      >
                        {c.eligible ? 'Eligible' : 'Disqualified'}
                      </span>
                    </td>
                    <td className="py-2 px-3 font-bold text-db-text">{c.score}</td>
                    <td className="py-2 px-3 text-xs text-db-muted">
                      {[...(c.reasons || []), ...(c.disqualifications || [])].join('; ') || '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Job started / error notice */}
      {changeMasterMutation.isSuccess && (
        <div className="bg-db-success bg-opacity-20 border border-db-success rounded-lg p-3">
          <p className="font-semibold text-db-success text-sm">
            ✓ Job started — live progress below
          </p>
        </div>
      )}
      {changeMasterMutation.isError && (
        <div className="bg-db-danger bg-opacity-20 border border-db-danger rounded-lg p-3">
          <p className="font-semibold text-db-danger text-sm">
            Failed to start job: {String(changeMasterMutation.error)}
          </p>
        </div>
      )}

      {/* Inline operations (live, auto-polling every 3s) */}
      <Card>
        <CardContent sx={{ p: '0 !important' }}>
          <OperationsList
            cluster={cluster}
            jobTypes={['change_master', 'set_replication_delay', 'stop_replica', 'start_replica']}
          />
        </CardContent>
      </Card>
    </div>
  );
}

export default ReplicationPanel;
