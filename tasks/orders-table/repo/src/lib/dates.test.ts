import { describe, expect, it } from 'vitest'
import { formatOrderDate } from './dates'

describe('formatOrderDate', () => {
  it('formats API timestamps', () => {
    expect(formatOrderDate('2026-11-28T10:00:00.000Z')).toBe('28 Nov 2026')
  })

  it('formats ERP export dates', () => {
    expect(formatOrderDate('03/11/2026 09:30')).toBe('03 Nov 2026')
  })
})
