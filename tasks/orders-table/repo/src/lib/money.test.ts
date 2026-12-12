import { describe, expect, it } from 'vitest'
import { formatMoney, parseAmount } from './money'

describe('money', () => {
  it('parses plain decimal strings', () => {
    expect(parseAmount('1234.50')).toBe(1234.5)
  })

  it('treats unparseable amounts as zero', () => {
    expect(parseAmount('n/a')).toBe(0)
  })

  it('formats amounts as US dollars', () => {
    expect(formatMoney('1234.5')).toBe('$1,234.50')
  })
})
