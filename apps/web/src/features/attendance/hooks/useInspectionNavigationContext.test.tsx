import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useInspectionNavigationContext } from './useInspectionNavigationContext'

const { navigationContextOptionsMock } = vi.hoisted(() => ({ navigationContextOptionsMock: vi.fn() }))
vi.mock('../../../shared/api/inspectionOptionsApi', () => ({ navigationContextOptions: navigationContextOptionsMock }))

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}

describe('useInspectionNavigationContext', () => {
  beforeEach(() => navigationContextOptionsMock.mockReset())

  it('loads navigation metadata for the requested inspection type', async () => {
    navigationContextOptionsMock.mockResolvedValue({ items: [], inspectionTypeId: 'type-attendance' })
    const { result } = renderHook(() => useInspectionNavigationContext('ATTENDANCE_RATE'), { wrapper })

    await waitFor(() => expect(result.current.data?.inspectionTypeId).toBe('type-attendance'))
    expect(navigationContextOptionsMock).toHaveBeenCalledTimes(1)
    expect(navigationContextOptionsMock).toHaveBeenCalledWith('ATTENDANCE_RATE')
  })
})
