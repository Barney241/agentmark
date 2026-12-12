const shortDate = new Intl.DateTimeFormat('en-GB', {
  day: '2-digit',
  month: 'short',
  year: 'numeric',
  timeZone: 'UTC',
})

const erpExportDate = /^(\d{2})\/(\d{2})\/(\d{4}) (\d{2}):(\d{2})$/

export function parseOrderDate(raw: string): Date {
  const erp = erpExportDate.exec(raw.trim())
  if (erp) {
    const [, day, month, year, hour, minute] = erp
    return new Date(Date.UTC(Number(year), Number(month) - 1, Number(day), Number(hour), Number(minute)))
  }
  return new Date(raw)
}

export function formatOrderDate(raw: string): string {
  return shortDate.format(parseOrderDate(raw))
}
