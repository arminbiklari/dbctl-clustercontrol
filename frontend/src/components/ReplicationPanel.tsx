import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { replicationAPI, binlogAPI } from '@/api/endpoints';
import { useAuthStore } from '@/stores/auth';
import { useConfirm } from '@/components/ui/ConfirmProvider';
import { useSuperuserPrompt, ensureSuperuser } from '@/components/ui/SuperuserModal';
import { useCapabilitiesStore } from '@/stores/capabilities';
import Warning from '@mui/icons-material/Warning';
import FlashOn from '@mui/icons-material/FlashOn';
import OperationsList from './OperationsList';
import RefreshButton from './RefreshButton';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';

interface ReplicationPanelProps {
  cluster: string;
}

type FailoverMode = 'planned' | 'emergency';

function ReplicationPanel({ cluster }: ReplicationPanelProps) {
  const confirmDialog = useConfirm();
  const promptSuperuser = useSuperuserPrompt();
  const writeMode = useCapabilitiesStore((s) => s.writeMode);
  const [selectedMaster, setSelectedMaster] = useState('');
  const [mode, setMode] = useState<FailoverMode>('planned');
  const [allowBackup, setAllowBackup] = useState(false);
  const [readOnlyTimeout, setReadOnlyTimeout] = useState(30);
  const { user } = useAuthStore();
  const queryClient = useQueryClient();

  const { data: candidates = [], refetch: refetchCandidates, isFetching: candidatesFetching } = useQuery({
    queryKey: ['replication-candidates', cluster],
    queryFn: async () => {
      const response = await replicationAPI.candidates(cluster);
      return response || [];
    },
  });

  // In emergency mode, fetch GTID gap for the selected candidate to warn about data loss.
  const candidateForGap = selectedMaster || candidates.find(c => c.eligible)?.node_status?.hostname || '';
  const { data: gtidGap } = useQuery({
    queryKey: ['gtid-gap', cluster, candidateForGap],
    queryFn: () => binlogAPI.gtidGap(cluster, candidateForGap),
    enabled: mode === 'emergency' && !!candidateForGap,
    retry: false,
  });

  const changeMasterMutation = useMutation({
    mutationFn: async (dryRun: boolean) => {
      const payload = {
        new_master: selectedMaster,
        mode,
        allow_backup_node: allowBackup,
        read_only_timeout_secs: readOnlyTimeout,
        // legacy: planned mode maps to skip_master_check for backward compat
        skip_master_check: mode === 'planned',
      };
      if (dryRun) {
        return await replicationAPI.changeMasterDryRun(cluster, payload);
      } else {
        return await replicationAPI.changeMaster(cluster, payload);
      }
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['jobs'] });
    },
  });

  const handleDryRun = async () => {
    if (!await ensureSuperuser(promptSuperuser)) return;
    changeMasterMutation.mutate(true);
  };

  const handleExecute = async () => {
    const modeLabel = mode === 'planned' ? 'Planned Switchover' : 'Emergency Failover';
    const modeDesc = mode === 'planned'
      ? `Promotes ${selectedMaster || 'the best replica'} to master via a controlled switchover. The current master will be set to read-only and writes will drain before promotion.`
      : `Emergency failover: promotes ${selectedMaster || 'the best replica'} to master immediately. The current master is assumed DOWN.`;
    const ok = await confirmDialog({
      title: `Execute ${modeLabel}`,
      description: modeDesc,
      action: mode === 'planned' ? 'Execute Switchover' : 'Execute Emergency Failover',
      variant: 'destructive',
      confirmPhrase: 'failover',
    });
    if (!ok) return;
    if (!await ensureSuperuser(promptSuperuser)) return;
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

      {/* GTID Gap Warning (emergency mode only) */}
      {mode === 'emergency' && gtidGap?.has_gap && (
        <div className="bg-db-warning bg-opacity-20 border border-db-warning rounded-lg p-4 flex items-start gap-3">
          <Warning className="w-5 h-5 text-db-warning flex-shrink-0 mt-0.5" />
          <div className="min-w-0">
            <p className="font-semibold text-db-warning">GTID Gap Detected — Potential Data Loss</p>
            <p className="text-sm text-db-muted mt-1">
              Transactions committed on the master are missing from the candidate replica.
              Promoting without recovery will lose these transactions.
            </p>
            {gtidGap.gap_gtids && (
              <p className="text-xs font-mono text-db-warning mt-2 break-all">
                Gap: {gtidGap.gap_gtids}
              </p>
            )}
            {gtidGap.master_checkpoint_at && (
              <p className="text-xs text-db-muted mt-1">
                Based on master checkpoint at {new Date(gtidGap.master_checkpoint_at).toLocaleTimeString()}
              </p>
            )}
          </div>
        </div>
      )}

      {/* Change Master Form — hidden in read-only mode */}
      {writeMode && <div className="bg-db-surface border border-db-border rounded-lg p-6">
        <h2 className="text-db-text font-semibold mb-6 flex items-center gap-2">
          <FlashOn className="w-5 h-5 text-db-warning" />
          Change Master / Failover
        </h2>

        <div className="space-y-4">
          {/* Mode Selector */}
          <div>
            <label className="block text-db-muted text-xs font-semibold uppercase mb-2">
              Failover Mode
            </label>
            <div className="flex gap-2">
              <button
                onClick={() => setMode('planned')}
                disabled={!canExecute}
                className={`flex-1 px-4 py-2 rounded border text-sm font-medium transition-colors disabled:opacity-50 ${
                  mode === 'planned'
                    ? 'bg-db-accent border-db-accent text-white'
                    : 'border-db-border text-db-muted hover:border-db-accent hover:text-db-accent'
                }`}
              >
                Planned Switchover
              </button>
              <button
                onClick={() => setMode('emergency')}
                disabled={!canExecute}
                className={`flex-1 px-4 py-2 rounded border text-sm font-medium transition-colors disabled:opacity-50 ${
                  mode === 'emergency'
                    ? 'bg-db-danger border-db-danger text-white'
                    : 'border-db-border text-db-muted hover:border-db-danger hover:text-db-danger'
                }`}
              >
                Emergency Failover
              </button>
            </div>
            <p className="text-xs text-db-muted mt-2">
              {mode === 'planned'
                ? 'Master must be UP. Enables semi-sync, sets read_only, waits for replica to catch up before promoting.'
                : 'For when master is DOWN. Promotes best replica immediately. GTID gap check warns about potential data loss.'}
            </p>
          </div>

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
            {mode === 'planned' && (
              <div>
                <label className="block text-db-muted text-xs font-semibold uppercase mb-1">
                  Read-only Timeout (seconds)
                </label>
                <input
                  type="number"
                  min={5}
                  max={300}
                  value={readOnlyTimeout}
                  onChange={(e) => setReadOnlyTimeout(Number(e.target.value))}
                  disabled={!canExecute}
                  className="w-32 px-3 py-1.5 rounded bg-db-bg border border-db-border text-db-text focus:outline-none focus:border-db-accent disabled:opacity-50"
                />
                <span className="text-xs text-db-muted ml-2">
                  Budget for replica to catch up before rollback
                </span>
              </div>
            )}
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
              className={`flex-1 px-4 py-2 rounded text-white hover:opacity-90 disabled:opacity-50 ${
                mode === 'planned' ? 'bg-db-accent' : 'bg-db-danger'
              }`}
            >
              {changeMasterMutation.isPending
                ? 'Executing...'
                : mode === 'planned'
                ? '⚡ Execute Switchover'
                : '⚠ Execute Emergency Failover'}
            </button>
          </div>
        </div>
      </div>}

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
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">Node</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">Eligibility</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">Score</th>
                  <th className="text-left py-2 px-3 text-db-muted font-semibold text-xs uppercase">Reasons</th>
                </tr>
              </thead>
              <tbody>
                {candidates.map((c) => (
                  <tr key={c.node_status?.hostname} className="border-b border-db-border">
                    <td className="py-2 px-3 font-mono text-db-text">{c.node_status?.hostname || '—'}</td>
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

      {writeMode && changeMasterMutation.isSuccess && (
        <div className="bg-db-success bg-opacity-20 border border-db-success rounded-lg p-3">
          <p className="font-semibold text-db-success text-sm">✓ Job started — live progress below</p>
        </div>
      )}
      {writeMode && changeMasterMutation.isError && (
        <div className="bg-db-danger bg-opacity-20 border border-db-danger rounded-lg p-3">
          <p className="font-semibold text-db-danger text-sm">
            Failed to start job: {String(changeMasterMutation.error)}
          </p>
        </div>
      )}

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
