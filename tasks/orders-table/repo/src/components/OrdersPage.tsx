import { useOrdersView } from '../hooks/useOrdersView'
import type { Order } from '../types'
import { OrdersTable } from './OrdersTable'
import { OrdersToolbar } from './OrdersToolbar'
import { Pagination } from './Pagination'

export function OrdersPage({ orders }: { orders: Order[] }) {
  const view = useOrdersView(orders)

  return (
    <main className="orders-page">
      <header className="orders-page__header">
        <h1>Orders</h1>
      </header>
      <OrdersToolbar
        search={view.search}
        onSearchChange={view.setSearch}
        status={view.status}
        onStatusChange={view.setStatus}
      />
      <OrdersTable rows={view.rows} sort={view.sort} onSort={view.toggleSort} />
      <Pagination page={view.page} totalPages={view.totalPages} onPageChange={view.setPage} />
    </main>
  )
}
