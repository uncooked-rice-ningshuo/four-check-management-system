import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DisciplineSealOverlay, normalizeSeal } from './DisciplineSealOverlay'

describe('discipline seal', () => {
  it('clamps out-of-range initial positions', () => {
    expect(normalizeSeal({ xMm: 222, yMm: -16, sizeMm: 42 })).toEqual({ xMm: 210, yMm: -16, sizeMm: 42 })
  })

  it('moves and resizes with arrow keys within the saved limits', () => {
    const onChange = vi.fn()
    render(<DisciplineSealOverlay seal={{ xMm: 210, yMm: 0, sizeMm: 79 }} anchorLeft={0} anchorTop={0} scale={100} readOnly={false} onChange={onChange} onRemove={() => {}} />)
    fireEvent.keyDown(screen.getByRole('group', { name: '电子公章（方向键移动位置）' }), { key: 'ArrowLeft', shiftKey: true })
    expect(onChange).toHaveBeenLastCalledWith({ xMm: 200, yMm: 0, sizeMm: 79 })
    fireEvent.keyDown(screen.getByRole('button', { name: '缩放公章大小' }), { key: 'ArrowUp', shiftKey: true })
    expect(onChange).toHaveBeenLastCalledWith({ xMm: 210, yMm: 0, sizeMm: 80 })
  })
})
