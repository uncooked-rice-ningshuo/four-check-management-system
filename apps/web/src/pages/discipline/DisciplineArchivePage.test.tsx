import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { searchArchivedDecisions, type ArchivedDecision } from '../../shared/api/disciplineArchiveApi'
import { DisciplineArchivePage } from './DisciplineArchivePage'

vi.mock('../../shared/api/disciplineArchiveApi', () => ({
  searchArchivedDecisions: vi.fn(),
  exportArchivedDecisions: vi.fn(),
  issueDisciplineNumbers: vi.fn(),
}))

vi.mock('../../features/attendance/hooks/useAttendancePermissions', () => ({
  useAttendancePermissions: () => ({
    data: {
      permissions: [{ action: 'DISCIPLINE_ARCHIVE_VIEW', effect: 'ALLOW' }],
    },
  }),
}))

const sampleItems: ArchivedDecision[] = [
  {
    id: 'case-1',
    studentNumber: '20230001',
    studentName: '张三',
    semester: '2025-2026-2',
    group: 'evening',
    groupName: '晚自习累计',
    tier: '警告',
    status: 'APPROVED',
    amount: 4,
    actualAmount: 4,
    decidedAt: '2026-05-01T10:00:00Z',
    decisionSource: 'TEACHER',
    sources: [{ record: 'rec-1', week: 5, version: 1, amount: 4 }],
  },
  {
    id: 'case-2',
    studentNumber: '20230002',
    studentName: '',
    semester: '2025-2026-2',
    group: 'evening',
    groupName: '晚自习累计',
    tier: '严重警告',
    status: 'VOID',
    amount: 6,
    actualAmount: 6,
    decidedAt: '2026-05-02T10:00:00Z',
    decisionSource: 'RULE',
  },
]

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <MemoryRouter>
      <QueryClientProvider client={client}>
        <DisciplineArchivePage />
      </QueryClientProvider>
    </MemoryRouter>,
  )
}

describe('DisciplineArchivePage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(searchArchivedDecisions).mockImplementation(async filter => {
      if (filter.caseId) {
        const found = sampleItems.find(item => item.id === filter.caseId)
        return { items: found ? [found] : [], total: found ? 1 : 0 }
      }
      return { items: sampleItems, total: sampleItems.length }
    })
  })

  it('displays student name in archive table and detail drawer', async () => {
    renderPage()

    expect(await screen.findByText('张三')).toBeInTheDocument()
    expect(screen.getByText('20230001')).toBeInTheDocument()
    expect(screen.getByText('20230002')).toBeInTheDocument()

    const firstRow = screen.getByText('20230001').closest('tr')
    expect(firstRow).not.toBeNull()
    expect(within(firstRow!).getByText('张三')).toBeInTheDocument()

    fireEvent.click(within(firstRow!).getByRole('button', { name: '详情' }))

    const drawer = await screen.findByRole('dialog')
    await waitFor(() => {
      expect(within(drawer).getByText('张三')).toBeInTheDocument()
      expect(within(drawer).getByText('20230001')).toBeInTheDocument()
    })
  })
})
