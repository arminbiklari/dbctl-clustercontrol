import { useState, useEffect } from 'react';

export type ConfirmVariant = 'standard' | 'destructive';

export interface ConfirmOptions {
  title: string;
  description: string;
  action: string;
  variant: ConfirmVariant;
  confirmPhrase?: string;
}

interface ConfirmDialogProps extends ConfirmOptions {
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDialog({
  title,
  description,
  action,
  variant,
  confirmPhrase,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  const [typed, setTyped] = useState('');

  const isDestructive = variant === 'destructive';
  const canConfirm = isDestructive && confirmPhrase
    ? typed === confirmPhrase
    : true;

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key === 'Escape') onCancel();
      if (e.key === 'Enter' && canConfirm) onConfirm();
    }
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [canConfirm, onCancel, onConfirm]);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center"
      onClick={(e) => { if (e.target === e.currentTarget) onCancel(); }}
    >
      <div className="absolute inset-0 bg-black/60" />
      <div className="relative z-10 w-full max-w-md mx-4 bg-gray-900 border border-gray-700 rounded-lg shadow-2xl">
        <div className="p-5 space-y-4">
          {/* Icon + Title */}
          <div className="flex items-start gap-3">
            <span className="text-2xl flex-shrink-0 mt-0.5">
              {isDestructive ? '☠' : '⚠'}
            </span>
            <h2 className={`font-semibold text-base leading-tight ${isDestructive ? 'text-red-300' : 'text-yellow-300'}`}>
              {title}
            </h2>
          </div>

          {/* Description */}
          <p className="text-sm text-gray-300 leading-relaxed">{description}</p>

          {/* Type-to-confirm input (destructive only) */}
          {isDestructive && confirmPhrase && (
            <div className="space-y-1.5">
              <label className="text-xs text-gray-400">
                Type <code className="px-1 py-0.5 bg-gray-800 rounded text-red-300 font-mono">{confirmPhrase}</code> to confirm:
              </label>
              <input
                autoFocus
                type="text"
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
                className="w-full px-3 py-1.5 bg-gray-800 border border-gray-600 rounded text-sm text-gray-100 font-mono focus:outline-none focus:border-red-500"
                placeholder={confirmPhrase}
                spellCheck={false}
              />
            </div>
          )}

          {/* Buttons */}
          <div className="flex justify-end gap-2 pt-1">
            <button
              onClick={onCancel}
              className="px-4 py-1.5 text-sm rounded border border-gray-600 text-gray-300 hover:bg-gray-800 transition-colors"
            >
              Cancel
            </button>
            <button
              onClick={onConfirm}
              disabled={!canConfirm}
              className={`px-4 py-1.5 text-sm rounded font-medium transition-colors disabled:opacity-40 disabled:cursor-not-allowed ${
                isDestructive
                  ? 'bg-red-600 hover:bg-red-700 text-white'
                  : 'bg-yellow-600 hover:bg-yellow-700 text-white'
              }`}
            >
              {action}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
