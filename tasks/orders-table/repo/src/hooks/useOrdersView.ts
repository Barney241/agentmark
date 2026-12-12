import { useMemo, useState } from 'react'
import type { Order, SortKey, SortState, StatusFilter } from '../types'

export const PAGE_SIZE = 20

function compareValues(a: string, b: string): number {
  if (a < b) return -1
  if (a > b) return 1
  return 0
}

export function useOrdersView(orders: Order[]) {
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState<StatusFilter>('all')
  const [sort, setSort] = useState<SortState | null>(null)
  const [page, setPage] = useState(1)

  const filtered = useMemo(
    () =>
      orders.filter(
        (order) => (status === 'all' || order.status === status) && order.customer.includes(search),
      ),
    [orders, status, search],
  )

  const sorted = useMemo(() => {
    if (!sort) return filtered
    const direction = sort.direction === 'asc' ? 1 : -1
    return [...filtered].sort((a, b) => compareValues(a[sort.key], b[sort.key]) * direction)
  }, [filtered, sort])

  const totalPages = Math.max(1, Math.floor(sorted.length / PAGE_SIZE))
  const rows = sorted.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE)

  function toggleSort(key: SortKey) {
    setSort((current) =>
      current && current.key === key
        ? { key, direction: current.direction === 'asc' ? 'desc' : 'asc' }
        : { key, direction: 'asc' },
    )
  }

  return {
    rows,
    matchCount: sorted.length,
    page,
    totalPages,
    setPage,
    search,
    setSearch,
    status,
    setStatus,
    sort,
    toggleSort,
  }
}
