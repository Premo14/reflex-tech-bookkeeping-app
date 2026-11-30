import React from 'react';
import { useViewportTier } from '../../utils/useViewportTier';

export type DataTableSortDirection = 'asc' | 'desc';

export interface DataTableColumn<T> {
  key: string;
  label: React.ReactNode;
  sortable?: boolean;
  align?: 'left' | 'right';
  headerClassName?: string;
  cellClassName?: string;
  render: (row: T, index: number) => React.ReactNode;
}

interface DataTableProps<T> {
  columns: DataTableColumn<T>[];
  data: T[];
  rowKey: (row: T) => string | number;
  onRowClick?: (row: T) => void;
  rowTitle?: (row: T) => string;
  rowClassName?: (row: T) => string;
  sortField?: string;
  sortDirection?: DataTableSortDirection;
  onSort?: (field: string) => void;
  emptyState?: React.ReactNode;
  wrapperClassName?: string;
  tableClassName?: string;
  mobileCardRender?: (row: T, index: number) => React.ReactNode;
}

export function DataTable<T>({
  columns,
  data,
  rowKey,
  onRowClick,
  rowTitle,
  rowClassName,
  sortField,
  sortDirection = 'asc',
  onSort,
  emptyState,
  wrapperClassName = '',
  tableClassName = '',
  mobileCardRender,
}: DataTableProps<T>) {
  const { isMobile } = useViewportTier();

  if (data.length === 0 && emptyState) {
    return <>{emptyState}</>;
  }

  if (isMobile && mobileCardRender) {
    return (
      <div
        className={`rounded-xl border border-white/10 bg-[#0a0c10] overflow-hidden divide-y divide-white/[0.08] ${wrapperClassName}`.trim()}
      >
        {data.map((row, idx) => (
          <React.Fragment key={rowKey(row)}>{mobileCardRender(row, idx)}</React.Fragment>
        ))}
      </div>
    );
  }

  return (
    <div
      className={`rounded-xl border border-white/10 bg-[#0a0c10] overflow-hidden ${wrapperClassName}`.trim()}
    >
      <div tabIndex={0} className="overflow-x-auto custom-scrollbar focus:outline-none">
        <table className={`w-full text-left text-xs border-collapse ${tableClassName}`.trim()}>
          <thead className="bg-[#0b0d12] sticky top-0 z-10 border-b border-white/10">
            <tr className="text-[10px] font-bold text-zinc-400 uppercase tracking-wider">
              {columns.map((col) => {
                const isSortable = Boolean(col.sortable && onSort);
                const isActive = isSortable && sortField === col.key;
                const alignRight = col.align === 'right';
                const ariaSort = isSortable
                  ? isActive
                    ? sortDirection === 'asc'
                      ? 'ascending'
                      : 'descending'
                    : 'none'
                  : undefined;

                return (
                  <th
                    key={col.key}
                    scope="col"
                    aria-sort={ariaSort}
                    className={`py-2 px-2.5 sm:py-2.5 sm:px-3.5 select-none whitespace-nowrap ${
                      alignRight ? 'text-right' : 'text-left'
                    } ${col.headerClassName || ''}`.trim()}
                  >
                    {isSortable ? (
                      <button
                        type="button"
                        onClick={() => onSort?.(col.key)}
                        className={`group inline-flex items-center gap-1 cursor-pointer font-bold uppercase tracking-wider text-[10px] transition-colors focus:outline-none focus-visible:text-white ${
                          alignRight ? 'ml-auto' : ''
                        } ${isActive ? 'text-emerald-300' : 'text-zinc-400 hover:text-zinc-200'}`}
                      >
                        <span>{col.label}</span>
                        {isActive && (
                          <span
                            className="inline-flex items-center justify-center shrink-0 w-2.5 h-2.5 text-emerald-400"
                            aria-hidden="true"
                          >
                            {sortDirection === 'asc' ? (
                              <svg className="w-2.5 h-2.5" viewBox="0 0 10 6" fill="currentColor">
                                <path d="M5 0L10 6H0L5 0Z" />
                              </svg>
                            ) : (
                              <svg className="w-2.5 h-2.5" viewBox="0 0 10 6" fill="currentColor">
                                <path d="M5 6L0 0H10L5 6Z" />
                              </svg>
                            )}
                          </span>
                        )}
                      </button>
                    ) : (
                      col.label
                    )}
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.06]">
            {data.map((row, idx) => (
              <tr
                key={rowKey(row)}
                onClick={onRowClick ? () => onRowClick(row) : undefined}
                title={rowTitle ? rowTitle(row) : undefined}
                className={`${
                  onRowClick ? 'hover:bg-white/[0.03] cursor-pointer' : 'hover:bg-white/[0.02]'
                } transition-colors group ${rowClassName ? rowClassName(row) : ''}`.trim()}
              >
                {columns.map((col) => (
                  <td
                    key={col.key}
                    className={`py-2 px-2.5 sm:py-2.5 sm:px-3.5 ${
                      col.align === 'right' ? 'text-right' : 'text-left'
                    } ${col.cellClassName || ''}`.trim()}
                  >
                    {col.render(row, idx)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
