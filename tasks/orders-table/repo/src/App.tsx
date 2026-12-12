import { OrdersPage } from './components/OrdersPage'
import { orders } from './data/orders'
import './styles.css'

export function App() {
  return <OrdersPage orders={orders} />
}
