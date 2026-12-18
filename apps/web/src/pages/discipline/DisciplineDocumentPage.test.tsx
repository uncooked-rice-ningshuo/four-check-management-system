import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { disciplineDocumentApi, type DisciplineTemplate } from '../../shared/api/disciplineDocumentApi'
import type { WordTemplateDocument } from '../../shared/api/reportOutputApi'
import { DisciplineDocumentPage } from './DisciplineDocumentPage'

vi.mock('../../shared/api/disciplineDocumentApi', () => ({
  disciplineDocumentApi: {
    list: vi.fn(),
    save: vi.fn(),
    preview: vi.fn(),
    download: vi.fn(),
  },
}))

vi.mock('../../features/reporting/ui/WordTemplateEditor', () => ({
  WordTemplateEditor: ({ value, onChange }: { value: WordTemplateDocument; onChange: (doc: WordTemplateDocument) => void }) => (
    <div data-testid="mock-word-editor">
      <div data-testid="editor-content">{JSON.stringify(value)}</div>
      <button
        type="button"
        onClick={() =>
          onChange({
            ...value,
            content: [...value.content, { type: 'paragraph', content: [{ type: 'text', text: '追加内容' }] }],
          })
        }
      >
        模拟编辑
      </button>
    </div>
  ),
}))

const docA: WordTemplateDocument = {
  type: 'doc',
  schemaVersion: 2,
  orientation: 'portrait',
  content: [{ type: 'paragraph', content: [{ type: 'text', text: '第一档模板正文' }] }],
}

const docB: WordTemplateDocument = {
  type: 'doc',
  schemaVersion: 2,
  orientation: 'portrait',
  content: [{ type: 'paragraph', content: [{ type: 'text', text: '第二档旧模板正文' }] }],
}

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <DisciplineDocumentPage />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(disciplineDocumentApi.save).mockResolvedValue({ saved: true })
})

describe('DisciplineDocumentPage', () => {
  it('待配置档位复用已有模板后无需修改即可直接保存并启用', async () => {
    const items: DisciplineTemplate[] = [
      {
        ruleId: 'rule-1',
        groupKey: 'evening',
        name: '晚自习累计',
        tierCode: 'A',
        tierName: '警告',
        templateId: 'tpl-a-1',
        revision: 1,
        document: docA,
      },
      {
        ruleId: 'rule-1',
        groupKey: 'evening',
        name: '晚自习累计',
        tierCode: 'B',
        tierName: '严重警告',
        revision: 0,
      },
    ]
    vi.mocked(disciplineDocumentApi.list).mockResolvedValue({ items })
    renderPage()

    const tierBRow = (await screen.findByRole('rowheader', { name: '严重警告' })).closest('tr')!
    fireEvent.click(within(tierBRow).getByRole('button', { name: '配置模板' }))

    fireEvent.click(screen.getByRole('radio', { name: '复用已有模板' }))
    const enterButton = screen.getByRole('button', { name: '进入编辑' })
    expect(enterButton).toBeDisabled()

    fireEvent.mouseDown(screen.getByRole('combobox', { name: '基于已有模板编辑' }))
    fireEvent.click(await screen.findByText('晚自习累计 · 警告 · 第 1 版'))
    expect(enterButton).toBeEnabled()
    fireEvent.click(enterButton)

    expect(await screen.findByTestId('editor-content')).toHaveTextContent('第一档模板正文')
    expect(screen.queryByText(/请先修改/)).not.toBeInTheDocument()

    const saveButton = screen.getByRole('button', { name: '保存并启用' })
    expect(saveButton).toBeEnabled()
    fireEvent.click(saveButton)
    fireEvent.click(await screen.findByRole('button', { name: /^启\s*用$/ }))

    await waitFor(() => {
      expect(disciplineDocumentApi.save).toHaveBeenCalledWith(
        expect.objectContaining({
          ruleId: 'rule-1',
          groupKey: 'evening',
          tierCode: 'B',
          revision: 0,
          sourceTemplateId: 'tpl-a-1',
          document: docA,
        }),
        expect.anything(),
      )
    })
  })

  it('已配置档位编辑时支持复用其他模板覆盖并保存为新版本', async () => {
    const items: DisciplineTemplate[] = [
      {
        ruleId: 'rule-1',
        groupKey: 'evening',
        name: '晚自习累计',
        tierCode: 'A',
        tierName: '警告',
        templateId: 'tpl-a-2',
        revision: 2,
        document: docA,
      },
      {
        ruleId: 'rule-1',
        groupKey: 'evening',
        name: '晚自习累计',
        tierCode: 'B',
        tierName: '严重警告',
        templateId: 'tpl-b-1',
        revision: 1,
        document: docB,
      },
    ]
    vi.mocked(disciplineDocumentApi.list).mockResolvedValue({ items })
    renderPage()

    const tierBRow = (await screen.findByRole('rowheader', { name: '严重警告' })).closest('tr')!
    fireEvent.click(within(tierBRow).getByRole('button', { name: '编辑模板' }))

    expect(await screen.findByTestId('editor-content')).toHaveTextContent('第二档旧模板正文')

    const reuseBtn = screen.getByRole('button', { name: '复用其他模板' })
    expect(reuseBtn).toBeEnabled()
    fireEvent.click(reuseBtn)

    const loadBtn = screen.getByRole('button', { name: '载入模板' })
    expect(loadBtn).toBeDisabled()

    fireEvent.mouseDown(screen.getByRole('combobox', { name: '选择要复用的模板' }))
    fireEvent.click(await screen.findByText('晚自习累计 · 警告 · 第 2 版'))
    expect(loadBtn).toBeEnabled()
    fireEvent.click(loadBtn)

    await waitFor(() => {
      expect(screen.getByTestId('editor-content')).toHaveTextContent('第一档模板正文')
    })

    fireEvent.click(screen.getByRole('button', { name: '保存并启用' }))
    fireEvent.click(await screen.findByRole('button', { name: /^启\s*用$/ }))

    await waitFor(() => {
      expect(disciplineDocumentApi.save).toHaveBeenCalledWith(
        expect.objectContaining({
          ruleId: 'rule-1',
          groupKey: 'evening',
          tierCode: 'B',
          revision: 1,
          sourceTemplateId: 'tpl-a-2',
          document: docA,
        }),
        expect.anything(),
      )
    })
  })

  it('无其他已配置档位时，“复用其他模板”按钮禁用', async () => {
    const items: DisciplineTemplate[] = [
      {
        ruleId: 'rule-1',
        groupKey: 'evening',
        name: '晚自习累计',
        tierCode: 'A',
        tierName: '警告',
        templateId: 'tpl-a-1',
        revision: 1,
        document: docA,
      },
      {
        ruleId: 'rule-1',
        groupKey: 'evening',
        name: '晚自习累计',
        tierCode: 'B',
        tierName: '严重警告',
        revision: 0,
      },
    ]
    vi.mocked(disciplineDocumentApi.list).mockResolvedValue({ items })
    renderPage()

    const tierARow = (await screen.findByRole('rowheader', { name: '警告' })).closest('tr')!
    fireEvent.click(within(tierARow).getByRole('button', { name: '编辑模板' }))

    expect(await screen.findByRole('button', { name: '复用其他模板' })).toBeDisabled()
  })
})
