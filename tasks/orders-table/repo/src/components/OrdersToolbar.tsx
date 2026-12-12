import type { StatusFilter } from '../types'
import { statusLabel } from './StatusBadge'

const statusOptions: StatusFilter[] = ['all', 'pending', 'paid', 'shipped', 'refunded', 'cancelled']

interface OrdersToolbarProps {
  search: string
  onSearchChange: (value: string) => void
  status: StatusFilter
  onStatusChange: (value: StatusFilter) => void
}

export function OrdersToolbar({ search, onSearchChange, status, onStatusChange }: OrdersToolbarProps) {
  return (
    <div className="toolbar">
      <input
        type="search"
        aria-label="Search orders"
        placeholder="Search…"
        value={search}
        onChange={(event) => onSearchChange(event.target.value)}
      />
      <label className="toolbar__status">
        Status
        <select value={status} onChange={(event) => onStatusChange(event.target.value as StatusFilter)}>
          {statusOptions.map((option) => (
            <option key={option} value={option}>
              {option === 'all' ? 'All' : statusLabel(option)}
            </option>
          ))}
        </select>
      </label>
    </div>
  )
}
