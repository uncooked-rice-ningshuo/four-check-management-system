// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import { OptionTree } from './OptionTree'
import { classPath, type Option } from '../features/inspection/optionsApi'

afterEach(() => {
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

it('orders grades newest first while preserving configured major and class order', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const items: Option[] = [
    { id: 'c25-1', label: '计算机一班', grade: '2025级', facultyName: '计算机学院', majorName: '计算机科学与技术', className: '计算机一班' },
    { id: 'c26-cs-1', label: '计算机一班', grade: '2026级', facultyName: '计算机学院', majorName: '计算机科学与技术', className: '计算机一班' },
    { id: 'c26-sec-1', label: '信息安全一班', grade: '2026级', facultyName: '计算机学院', majorName: '信息安全', className: '信息安全一班' },
    { id: 'c26-sec-2', label: '信息安全二班', grade: '2026级', facultyName: '计算机学院', majorName: '信息安全', className: '信息安全二班' },
    { id: 'c26-sec-3', label: '信息安全三班', grade: '2026级', facultyName: '计算机学院', majorName: '信息安全', className: '信息安全三班' },
    { id: 'c26-sec-4', label: '信息安全四班', grade: '2026级', facultyName: '计算机学院', majorName: '信息安全', className: '信息安全四班' },
    { id: 'c26-iot-1', label: '物联网工程一班', grade: '2026级', facultyName: '计算机学院', majorName: '物联网工程', className: '物联网工程一班' },
    { id: 'c26-se-1', label: '软件工程一班', grade: '2026级', facultyName: '计算机学院', majorName: '软件工程', className: '软件工程一班' },
  ]
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  await act(async () =>
    root.render(
      <OptionTree
        items={items}
        path={classPath}
        value=""
        searching={true}
        render={(item) => (
          <button key={item.id} type="button">
            {item.className}
          </button>
        )}
      />,
    ),
  )

  const topSummaries = Array.from(container.querySelectorAll(':scope > .option-tree > details > summary')).map(
    (el) => el.childNodes[0]?.textContent?.trim(),
  )
  expect(topSummaries).toEqual(['2026级', '2025级'])

  const firstGradeDetails = container.querySelector(':scope > .option-tree > details')
  const majorSummaries = Array.from(
    firstGradeDetails?.querySelectorAll(':scope > .option-tree > details > summary') ?? [],
  ).map((el) => el.childNodes[0]?.textContent?.trim())
  expect(majorSummaries).toEqual([
    '计算机学院 · 计算机科学与技术',
    '计算机学院 · 信息安全',
    '计算机学院 · 物联网工程',
    '计算机学院 · 软件工程',
  ])

  const secMajorDetails = firstGradeDetails?.querySelectorAll(':scope > .option-tree > details')[1]
  const secClasses = Array.from(secMajorDetails?.querySelectorAll('button') ?? []).map((el) =>
    el.textContent?.trim(),
  )
  expect(secClasses).toEqual(['信息安全一班', '信息安全二班', '信息安全三班', '信息安全四班'])

  await act(async () => root.unmount())
})

it('places non-numeric grades and fallback "其他" below numeric cohorts', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const items: Option[] = [
    { id: 'c-other', label: '未分组班', grade: '', facultyName: '计算机学院', majorName: '公共课', className: '未分组班' },
    { id: 'c-nonnum', label: '预科班', grade: '预科', facultyName: '计算机学院', majorName: '预科', className: '预科班' },
    { id: 'c25', label: '计算机一班', grade: '2025级', facultyName: '计算机学院', majorName: '计算机科学与技术', className: '计算机一班' },
    { id: 'c26', label: '计算机一班', grade: '2026级', facultyName: '计算机学院', majorName: '计算机科学与技术', className: '计算机一班' },
  ]
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  await act(async () =>
    root.render(
      <OptionTree
        items={items}
        path={classPath}
        value=""
        searching={false}
        render={(item) => (
          <button key={item.id} type="button">
            {item.className}
          </button>
        )}
      />,
    ),
  )

  const topSummaries = Array.from(container.querySelectorAll(':scope > .option-tree > details > summary')).map(
    (el) => el.childNodes[0]?.textContent?.trim(),
  )
  expect(topSummaries).toEqual(['2026级', '2025级', '预科级', '其他年级'])

  // Also verify OptionTree's own empty-path fallback "其他" sorts below numeric cohorts.
  await act(async () =>
    root.render(
      <OptionTree
        items={[
          { id: '1', label: '未分组' },
          { id: '2', label: '2025级' },
          { id: '3', label: '2026级' },
        ]}
        path={(item) => [item.id === '1' ? '' : item.label]}
        value=""
        searching={false}
        render={(item) => <button key={item.id} type="button">{item.label}</button>}
      />,
    ),
  )
  const fallbackSummaries = Array.from(container.querySelectorAll(':scope > .option-tree > details > summary')).map(
    (el) => el.childNodes[0]?.textContent?.trim(),
  )
  expect(fallbackSummaries).toEqual(['2026级', '2025级', '其他'])

  await act(async () => root.unmount())
})
