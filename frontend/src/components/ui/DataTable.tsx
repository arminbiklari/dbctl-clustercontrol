import React from 'react';

export interface ColumnDef<T> {
  key: string;
  label: string;
  render?: (row: T, idx: number) => React.ReactNode;
  align?: 'left' | 'right' | 'center';
  sortable?: boolean;
  className?: string;
  thClassName?: string;
  tdClassName?: string;
}

interface DataTableProps<T> {
  columns: ColumnDef<T>[];
  data: T[];
  rowKey: (row: T, idx: number) => string;
  isLoading?: boolean;
  error?: string | null;
  emptyMessage?: string;
  onRowClick?: (row: T) => void;
  expandedRowKey?: string | null;
  renderExpanded?: (row: T) => React.ReactNode;
  sortKey?: string | null;
  sortDir?: 'asc' | 'desc';
  onSort?: (key: string) => void;
  rowClassName?: (row: T) => string;
  containerClassName?: string;
  stickyHeader?: boolean;
  footer?: React.ReactNode;
}

const alignClass: Record<string, string> = {
  left: 'text-left',
  right: 'text-right',
  center: 'text-center',
};

function SortIndicator({ active, dir }: { active: boolean; dir: 'asc' | 'desc' }) {
  if (!active) return <span className="ml-1 opacity-30 text-xs">↕</span>;
  return <span className="ml-1 text-xs">{dir === 'desc' ? '▼' : '▲'}</span>;
}

export function DataTable<T>({
  columns,
  data,
  rowKey,
  isLoading,
  error,
  emptyMessage = 'No data',
  onRowClick,
  expandedRowKey,
  renderExpanded,
  sortKey,
  sortDir = 'desc',
  onSort,
  rowClassName,
  containerClassName,
  stickyHeader = true,
  footer,
}: DataTableProps<T>) {
  const colSpan = columns.length;

  return (
    <div className={containerClassName}>
      <table className="w-full text-sm">
        <thead className={stickyHeader ? 'sticky top-0 z-10' : ''}>
          <tr className="border-b border-db-border bg-db-bg text-db-muted text-xs uppercase">
            {columns.map((col) => {
              const isActive = col.sortable && sortKey === col.key;
              const alignCls = alignClass[col.align ?? 'left'] ?? 'text-left';
              return (
                <th
                  key={col.key}
                  className={[
                    'py-2 px-3 font-semibold whitespace-nowrap select-none',
                    alignCls,
                    col.sortable ? 'cursor-pointer hover:text-db-text' : '',
                    col.className ?? '',
                    col.thClassName ?? '',
                  ].filter(Boolean).join(' ')}
                  onClick={col.sortable && onSort ? () => onSort(col.key) : undefined}
                >
                  {col.label}
                  {col.sortable && (
                    <SortIndicator active={!!isActive} dir={isActive ? sortDir : 'desc'} />
                  )}
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {isLoading && (
            <tr>
              <td colSpan={colSpan} className="py-8 text-center text-db-muted text-sm">
                Loading…
              </td>
            </tr>
          )}
          {!isLoading && !!error && (
            <tr>
              <td colSpan={colSpan} className="py-8 text-center text-db-danger text-sm">
                {error}
              </td>
            </tr>
          )}
          {!isLoading && !error && data.length === 0 && (
            <tr>
              <td colSpan={colSpan} className="py-8 text-center text-db-muted text-sm">
                {emptyMessage}
              </td>
            </tr>
          )}
          {!isLoading && !error && data.map((row, idx) => {
            const key = rowKey(row, idx);
            const isExpanded = expandedRowKey === key;
            const extraClass = rowClassName ? rowClassName(row) : '';
            const clickable = !!onRowClick;
            return (
              <React.Fragment key={key}>
                <tr
                  className={[
                    'border-b border-db-border hover:bg-db-surface',
                    clickable ? 'cursor-pointer' : '',
                    isExpanded ? 'bg-db-surface' : '',
                    extraClass,
                  ].filter(Boolean).join(' ')}
                  onClick={clickable ? () => onRowClick(row) : undefined}
                >
                  {columns.map((col) => {
                    const alignCls = alignClass[col.align ?? 'left'] ?? 'text-left';
                    const value = col.render
                      ? col.render(row, idx)
                      : String((row as Record<string, unknown>)[col.key] ?? '');
                    return (
                      <td
                        key={col.key}
                        className={[
                          'py-2 px-3 align-middle',
                          alignCls,
                          col.className ?? '',
                          col.tdClassName ?? '',
                        ].filter(Boolean).join(' ')}
                      >
                        {value}
                      </td>
                    );
                  })}
                </tr>
                {isExpanded && renderExpanded && (
                  <tr className="bg-db-bg border-b border-db-border">
                    <td colSpan={colSpan} className="px-4 py-3">
                      {renderExpanded(row)}
                    </td>
                  </tr>
                )}
              </React.Fragment>
            );
          })}
        </tbody>
      </table>
      {footer && (
        <div className="px-3 py-2 text-xs text-db-muted border-t border-db-border">
          {footer}
        </div>
      )}
    </div>
  );
}
