interface Props {
  /** Refetch the tab's data. May return a promise; the icon spins while pending. */
  onRefresh: () => void | Promise<unknown>;
  /** Spin the icon (pass the query's isFetching/isLoading when available). */
  busy?: boolean;
  title?: string;
  className?: string;
}

// RefreshButton is the shared per-tab refresh control. It re-runs the tab's
// React Query fetch against PostgreSQL (UI refetch only — it does not trigger
// server-side collection; that lives on the Tasks tab's run-now action).
//
// Tailwind-styled to match the data tabs (gray/db-* theme).
export default function RefreshButton({ onRefresh, busy, title = 'Refresh', className = '' }: Props) {
  return (
    <button
      type="button"
      onClick={() => onRefresh()}
      title={title}
      aria-label="refresh"
      className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-sm bg-db-border text-db-text hover:bg-db-accent hover:bg-opacity-20 transition-colors ${className}`}
    >
      <svg
        xmlns="http://www.w3.org/2000/svg"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        className={`w-4 h-4 ${busy ? 'animate-spin' : ''}`}
      >
        <path d="M21 12a9 9 0 1 1-2.64-6.36" />
        <polyline points="21 3 21 9 15 9" />
      </svg>
      Refresh
    </button>
  );
}
