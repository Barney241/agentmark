import type { OrderStatus } from '../types'

const labels: Record<OrderStatus, string> = {
  pending: 'Pending',
  paid: 'Paid',
  shipped: 'Shipped',
  refunded: 'Refunded',
  cancelled: 'Cancelled',
}

export function statusLabel(status: OrderStatus): string {
  return labels[status]
}

export function StatusBadge({ status }: { status: OrderStatus }) {
  return <span className={`badge badge--${status}`}>{labels[status]}</span>
}
