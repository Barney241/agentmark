export type OrderStatus = 'pending' | 'paid' | 'shipped' | 'refunded' | 'cancelled'

export interface Order {
  id: string
  createdAt: string
  customer: string
  status: OrderStatus
  total: string
  currency: 'USD'
  items: number
}

export type StatusFilter = OrderStatus | 'all'

export type SortKey = 'id' | 'createdAt' | 'customer' | 'total'

export type SortDirection = 'asc' | 'desc'

export interface SortState {
  key: SortKey
  direction: SortDirection
}
