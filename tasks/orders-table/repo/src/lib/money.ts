export function parseAmount(raw: string): number {
  const normalized = raw.replace(/,/g, '').trim()
  const value = Number(normalized)
  return Number.isFinite(value) ? value : 0
}

const usd = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })

export function formatMoney(raw: string): string {
  return usd.format(parseAmount(raw))
}
