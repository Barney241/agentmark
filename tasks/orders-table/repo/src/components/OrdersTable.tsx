import type { ReactNode } from 'react'
import { formatOrderDate } from '../lib/dates'
import { formatMoney } from '../lib/money'
import type { Order, SortKey, SortState } from '../types'
import { StatusBadge } from './StatusBadge'

interface Column {
  label: string
  sortKey?: SortKey
  align?: 'right'
  render: (order: Order) => ReactNode
}

const columns: Column[] = [
  { label: 'Order', sortKey: 'id', render: (order) => order.id },
  { label: 'Date', sortKey: 'createdAt', render: (order) => formatOrderDate(order.createdAt) },
  { label: 'Customer', sortKey: 'customer', render: (order) => order.customer },
  { label: 'Status', render: (order) => <StatusBadge status={order.status} /> },
  { label: 'Items', align: 'right', render: (order) => order.items },
  { label: 'Total', sortKey: 'total', align: 'right', render: (order) => formatMoney(order.total) },
]

interface OrdersTableProps {
  rows: Order[]
  sort: SortState | null
  onSort: (key: SortKey) => void
}

function sortIndicator(column: Column, sort: SortState | null): string {
  if (!column.sortKey || sort?.key !== column.sortKey) return ''
  return sort.direction === 'asc' ? ' ▲' : ' ▼'
}

export function OrdersTable({ rows, sort, onSort }: OrdersTableProps) {
  return (
    <table className="orders-table">
      <thead>
        <tr>
          {columns.map((column) => (
            <th
              key={column.label}
              className={column.sortKey ? 'sortable' : undefined}
              style={column.align ? { textAlign: column.align } : undefined}
              onClick={column.sortKey ? () => onSort(column.sortKey as SortKey) : undefined}
            >
              {column.label}
              {sortIndicator(column, sort)}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.length === 0 ? (
          <tr>
            <td colSpan={columns.length} className="orders-table__empty">
              No orders match your filters.
            </td>
          </tr>
        ) : (
          rows.map((order) => (
            <tr key={order.id}>
              {columns.map((column) => (
                <td key={column.label} style={column.align ? { textAlign: column.align } : undefined}>
                  {column.render(order)}
                </td>
              ))}
            </tr>
          ))
        )}
      </tbody>
    </table>
  )
}
