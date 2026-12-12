import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { StatusBadge } from './StatusBadge'

describe('StatusBadge', () => {
  it('shows a readable label for the status', () => {
    render(<StatusBadge status="refunded" />)
    expect(screen.getByText('Refunded')).toBeInTheDocument()
  })
})
