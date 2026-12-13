import { render } from '@testing-library/react'
import { expect, it } from 'vitest'
import { FooterLines } from './FooterLines'

it('splits a two-tab footer into left, centered and right columns', () => {
  render(<FooterLines text={'学院办公室\t第 3 页 共 4 页\t'} />)
  const columns = document.querySelector('.report-document-footer-sides')?.children
  expect(columns).toHaveLength(3)
  expect(columns?.[0]).toHaveTextContent('学院办公室')
  expect(columns?.[1]).toHaveTextContent('第 3 页 共 4 页')
})

it('keeps a line without tabs as a single paragraph', () => {
  const { container } = render(<FooterLines text={'第 3 页 共 4 页'} />)
  expect(container.querySelector('.report-document-footer-sides')).toBeNull()
  expect(container.firstChild).toHaveTextContent('第 3 页 共 4 页')
})
