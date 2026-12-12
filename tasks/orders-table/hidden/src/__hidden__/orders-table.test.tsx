import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { OrdersPage } from '../components/OrdersPage'
import type { Order, OrderStatus } from '../types'

const statuses: OrderStatus[] = ['paid', 'shipped', 'pending', 'refunded', 'cancelled']
const customers = ['Northwind Traders', 'Contoso Retail', 'Fabrikam Outdoor', 'Tailspin Toys']
const totals = [
  '1234.50', '250.00', '9.99', '1000.00', '4.50', '780.25', '2500.00', '35.00', '199.00', '61.10',
  '420.00', '88.00', '1500.00', '310.40', '75.75', '640.00', '2200.00', '150.00', '999.99', '45.00',
  '12,470.90', '3,100.00', '1,050.00',
]
const legacyIds = ['LEG-7728', 'LEG-7725', 'LEG-7722']

function buildOrders(): Order[] {
  return totals.map((total, index) => ({
    id: index < 20 ? `SO-${10500 - index}` : legacyIds[index - 20],
    createdAt: new Date(Date.UTC(2026, 10, 28 - index, 10)).toISOString(),
    customer: customers[index % customers.length],
    status: statuses[index % statuses.length],
    total,
    currency: 'USD',
    items: index + 1,
  }))
}

function setup() {
  const user = userEvent.setup()
  render(<OrdersPage orders={buildOrders()} />)
  return user
}

function bodyRows(): HTMLElement[] {
  return screen
    .getAllByRole('row')
    .filter((row) => within(row).queryAllByRole('columnheader').length === 0)
}

function visibleOrderIds(): string[] {
  return bodyRows()
    .map((row) =>
      within(row)
        .queryAllByRole('cell')
        .map((cell) => cell.textContent?.trim() ?? '')
        .find((text) => /^(?:SO|LEG)-\d+$/.test(text)),
    )
    .filter((id): id is string => Boolean(id))
}

function isDisabled(element: HTMLElement): boolean {
  return element.hasAttribute('disabled') || element.getAttribute('aria-disabled') === 'true'
}

function announcements(): string {
  return Array.from(document.querySelectorAll('[role="status"], [aria-live="polite"], [aria-live="assertive"], output'))
    .map((region) => region.textContent ?? '')
    .join(' ')
}

function sortButton(label: RegExp): HTMLElement {
  return within(screen.getByRole('columnheader', { name: label })).getByRole('button')
}

describe('orders list: existing behaviour', () => {
  it('lists orders in the order the API returns them, newest first', () => {
    setup()
    expect(visibleOrderIds().slice(0, 3)).toEqual(['SO-10500', 'SO-10499', 'SO-10498'])
  })

  it('shows totals as dollars and dates as short dates', () => {
    setup()
    const firstRow = bodyRows()[0]
    expect(firstRow).toHaveTextContent('$1,234.50')
    expect(firstRow).toHaveTextContent('28 Nov 2026')
  })

  it('filters by status', async () => {
    const user = setup()
    await user.selectOptions(screen.getByRole('combobox', { name: /status/i }), 'Refunded')
    const rows = bodyRows()
    expect(rows).toHaveLength(4)
    rows.forEach((row) => expect(row).toHaveTextContent('Refunded'))
  })

  it('searches by customer name', async () => {
    const user = setup()
    await user.type(screen.getByRole('searchbox', { name: /search orders/i }), 'Northwind')
    const rows = bodyRows()
    expect(rows).toHaveLength(6)
    rows.forEach((row) => expect(row).toHaveTextContent('Northwind Traders'))
  })

  it('tells the user when nothing matches', async () => {
    const user = setup()
    await user.type(screen.getByRole('searchbox', { name: /search orders/i }), 'zzz')
    expect(visibleOrderIds()).toHaveLength(0)
    expect(screen.getAllByText(/no orders match your filters/i).length).toBeGreaterThan(0)
  })
})

describe('orders list: OPS-318', () => {
  it('shows ten orders per page', () => {
    setup()
    expect(visibleOrderIds()).toHaveLength(10)
  })

  it('reaches the last partial page and stops at both ends', async () => {
    const user = setup()
    const previous = screen.getByRole('button', { name: /previous page/i })
    const next = screen.getByRole('button', { name: /next page/i })
    expect(isDisabled(previous)).toBe(true)
    expect(isDisabled(next)).toBe(false)
    await user.click(screen.getByRole('button', { name: /next page/i }))
    await user.click(screen.getByRole('button', { name: /next page/i }))
    expect(screen.getByText(/page 3 of 3/i)).toBeInTheDocument()
    expect(visibleOrderIds()).toEqual(['LEG-7728', 'LEG-7725', 'LEG-7722'])
    expect(isDisabled(screen.getByRole('button', { name: /next page/i }))).toBe(true)
    expect(isDisabled(screen.getByRole('button', { name: /previous page/i }))).toBe(false)
  })

  it('pages with the keyboard', async () => {
    const user = setup()
    const next = screen.getByRole('button', { name: /next page/i })
    next.focus()
    await user.keyboard('{Enter}')
    expect(screen.getByText(/page 2 of 3/i)).toBeInTheDocument()
    await user.keyboard(' ')
    expect(screen.getByText(/page 3 of 3/i)).toBeInTheDocument()
  })

  it('sorts totals by amount, including legacy amounts with thousands separators', async () => {
    const user = setup()
    await user.click(sortButton(/total/i))
    expect(visibleOrderIds().slice(0, 3)).toEqual(['SO-10496', 'SO-10498', 'SO-10493'])
    await user.click(sortButton(/total/i))
    expect(visibleOrderIds().slice(0, 3)).toEqual(['LEG-7728', 'LEG-7725', 'SO-10494'])
  })

  it('cycles a column through ascending, descending and back to the original order', async () => {
    const user = setup()
    const header = () => screen.getByRole('columnheader', { name: /total/i })
    await user.click(sortButton(/total/i))
    expect(header()).toHaveAttribute('aria-sort', 'ascending')
    await user.click(sortButton(/total/i))
    expect(header()).toHaveAttribute('aria-sort', 'descending')
    await user.click(sortButton(/total/i))
    expect([null, 'none']).toContain(header().getAttribute('aria-sort'))
    expect(visibleOrderIds().slice(0, 3)).toEqual(['SO-10500', 'SO-10499', 'SO-10498'])
  })

  it('sorts from the keyboard and exposes the sort state on the header', async () => {
    const user = setup()
    sortButton(/customer/i).focus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('columnheader', { name: /customer/i })).toHaveAttribute('aria-sort', 'ascending')
    bodyRows().slice(0, 6).forEach((row) => expect(row).toHaveTextContent('Contoso Retail'))
    expect(screen.getByRole('columnheader', { name: /total/i }).getAttribute('aria-sort')).not.toBe('ascending')
  })

  it('searches order numbers and customers regardless of case and surrounding spaces', async () => {
    const user = setup()
    const search = screen.getByRole('searchbox', { name: /search orders/i })
    await user.type(search, '  northwind ')
    expect(bodyRows()).toHaveLength(6)
    bodyRows().forEach((row) => expect(row).toHaveTextContent('Northwind Traders'))
    await user.clear(search)
    await user.type(search, 'so-10495')
    expect(visibleOrderIds()).toEqual(['SO-10495'])
    await user.clear(search)
    await user.type(search, 'leg-77')
    expect(visibleOrderIds()).toEqual(['LEG-7728', 'LEG-7725', 'LEG-7722'])
  })

  it('returns to the first page when the filters change', async () => {
    const user = setup()
    await user.click(screen.getByRole('button', { name: /next page/i }))
    await user.click(screen.getByRole('button', { name: /next page/i }))
    await user.selectOptions(screen.getByRole('combobox', { name: /status/i }), 'Paid')
    expect(screen.getByText(/page 1 of 1/i)).toBeInTheDocument()
    expect(visibleOrderIds()).toEqual(['SO-10500', 'SO-10495', 'SO-10490', 'SO-10485', 'LEG-7728'])
  })

  it('returns to the first page when the sort changes', async () => {
    const user = setup()
    await user.click(screen.getByRole('button', { name: /next page/i }))
    expect(screen.getByText(/page 2 of 3/i)).toBeInTheDocument()
    await user.click(sortButton(/date/i))
    expect(screen.getByText(/page 1 of 3/i)).toBeInTheDocument()
    expect(visibleOrderIds()[0]).toBe('LEG-7722')
  })

  it('announces how many orders match', async () => {
    const user = setup()
    await user.selectOptions(screen.getByRole('combobox', { name: /status/i }), 'Refunded')
    expect(announcements()).toMatch(/\b4 orders\b/i)
    await user.selectOptions(screen.getByRole('combobox', { name: /status/i }), 'All')
    expect(announcements()).toMatch(/\b23 orders\b/i)
    await user.type(screen.getByRole('searchbox', { name: /search orders/i }), 'SO-10495')
    expect(announcements()).toMatch(/\b1 order(?!s)\b/i)
    await user.type(screen.getByRole('searchbox', { name: /search orders/i }), 'zzz')
    expect(announcements()).toMatch(/no orders match your filters/i)
  })

  it('finds order numbers typed without the dash, as printed on pick slips', async () => {
    const user = setup()
    const search = screen.getByRole('searchbox', { name: /search orders/i })
    await user.type(search, 'so10495')
    expect(visibleOrderIds()).toEqual(['SO-10495'])
    await user.clear(search)
    await user.type(search, 'SO 10495')
    expect(visibleOrderIds()).toEqual(['SO-10495'])
    await user.clear(search)
    await user.type(search, 'leg7725')
    expect(visibleOrderIds()).toEqual(['LEG-7725'])
    await user.clear(search)
    await user.type(search, 'contoso retail')
    expect(bodyRows()).toHaveLength(6)
    bodyRows().forEach((row) => expect(row).toHaveTextContent('Contoso Retail'))
  })

  it('keeps the page and sort when the live feed refreshes the orders', async () => {
    const user = userEvent.setup()
    const orders = buildOrders()
    const { rerender } = render(<OrdersPage orders={orders} />)
    await user.click(sortButton(/total/i))
    await user.click(sortButton(/total/i))
    await user.click(screen.getByRole('button', { name: /next page/i }))
    expect(screen.getByText(/page 2 of 3/i)).toBeInTheDocument()
    const refreshed: Order[] = [
      { id: 'SO-10501', createdAt: new Date(Date.UTC(2026, 10, 29, 9)).toISOString(), customer: 'Tailspin Toys', status: 'pending', total: '0.50', currency: 'USD', items: 1 },
      ...orders.map((entry) => ({ ...entry })),
    ]
    rerender(<OrdersPage orders={refreshed} />)
    expect(screen.getByText(/page 2 of 3/i)).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: /total/i })).toHaveAttribute('aria-sort', 'descending')
    expect(visibleOrderIds()).toEqual(['SO-10485', 'SO-10490', 'SO-10487', 'SO-10499', 'SO-10492', 'SO-10483', 'SO-10489', 'SO-10486', 'SO-10491', 'SO-10481'])
    await user.click(screen.getByRole('button', { name: /next page/i }))
    expect(screen.getByText(/page 3 of 3/i)).toBeInTheDocument()
    rerender(<OrdersPage orders={orders.slice(0, 15).map((entry) => ({ ...entry }))} />)
    expect(screen.getByText(/page 2 of 2/i)).toBeInTheDocument()
    expect(visibleOrderIds()).toEqual(['SO-10486', 'SO-10491', 'SO-10493', 'SO-10498', 'SO-10496'])
  })

  it('shows ERP export dates as short dates', () => {
    render(<OrdersPage orders={datedOrders()} />)
    expect(screen.getByText('11 Oct 2026')).toBeInTheDocument()
    expect(screen.getByText('03 Nov 2026')).toBeInTheDocument()
  })

  it('sorts dates chronologically, including ERP orders exported with day-first dates', async () => {
    const user = userEvent.setup()
    render(<OrdersPage orders={datedOrders()} />)
    await user.click(sortButton(/date/i))
    expect(visibleOrderIds()).toEqual(['LEG-8002', 'SO-20003', 'LEG-8001', 'SO-20004', 'SO-20005'])
    await user.click(sortButton(/date/i))
    expect(visibleOrderIds()).toEqual(['SO-20005', 'SO-20004', 'LEG-8001', 'SO-20003', 'LEG-8002'])
  })

  it('sorts customers alphabetically the way people read names', async () => {
    const user = userEvent.setup()
    render(<OrdersPage orders={namedOrders()} />)
    await user.click(sortButton(/customer/i))
    expect(customerColumn()).toEqual(['adatum Corp', 'Contoso Retail', 'de Vries Bakkerij', 'Émile Dubois Café', 'Fabrikam Outdoor', 'Zephyr Air'])
  })
})

function order(id: string, createdAt: string, customer: string): Order {
  return { id, createdAt, customer, status: 'paid', total: '100.00', currency: 'USD', items: 1 }
}

function datedOrders(): Order[] {
  return [
    order('SO-20005', '2026-11-12T08:00:00.000Z', 'Contoso Retail'),
    order('LEG-8001', '03/11/2026 09:00', 'Contoso Retail'),
    order('SO-20004', '2026-11-05T08:00:00.000Z', 'Contoso Retail'),
    order('LEG-8002', '11/10/2026 14:00', 'Contoso Retail'),
    order('SO-20003', '2026-10-20T08:00:00.000Z', 'Contoso Retail'),
  ]
}

function namedOrders(): Order[] {
  return ['Zephyr Air', 'de Vries Bakkerij', 'Contoso Retail', 'Émile Dubois Café', 'adatum Corp', 'Fabrikam Outdoor'].map(
    (customer, index) => order(`SO-${30000 + index}`, new Date(Date.UTC(2026, 10, 20 - index)).toISOString(), customer),
  )
}

function customerColumn(): string[] {
  const headers = screen.getAllByRole('columnheader')
  const customerIndex = headers.findIndex((header) => /customer/i.test(header.textContent ?? ''))
  return bodyRows().map((row) => within(row).getAllByRole('cell')[customerIndex]?.textContent?.trim() ?? '')
}
