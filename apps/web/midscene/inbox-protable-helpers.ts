import type { Page } from '@playwright/test'

// 新版消息中心卡片列表与工具栏的共享定位器（基于可访问角色与语义名称）。
export const records = (page: Page) => page.getByRole('list', { name: '消息列表' }).getByRole('listitem')

export const searchForm = (page: Page) => page.locator('.inbox-toolbar')

const categoryTabLabel: Record<'全部类别' | '部门与角色' | '个人授权' | '处分事项', string> = {
  全部类别: '全部',
  部门与角色: '组织变更',
  个人授权: '个人授权',
  处分事项: '处分事项',
}

export async function chooseOption(page: Page, field: string, option: string) {
  await page.getByRole('combobox', { name: field }).click()
  await page.getByText(option, { exact: true }).last().click()
}

export async function applySearch(page: Page) {
  // 新版消息中心筛选即时生效，无需点击单独的查询提交按钮。
  void page
}

export async function resetSearch(page: Page) {
  const button = page.getByRole('button', { name: '重置筛选' })
  if (await button.isVisible()) {
    await button.click()
  }
}

export async function setReadStatus(page: Page, status: '全部' | '仅未读') {
  const toggle = page.getByRole('switch', { name: '仅看未读' })
  const wantChecked = status === '仅未读'
  const currentChecked = (await toggle.getAttribute('aria-checked')) === 'true'
  if (currentChecked !== wantChecked) {
    await toggle.click()
  }
}

export async function setCategory(page: Page, category: '全部类别' | '部门与角色' | '个人授权' | '处分事项') {
  const tabName = categoryTabLabel[category]
  await page.getByRole('tablist', { name: '消息类别筛选' }).getByRole('tab', { name: new RegExp(`^${tabName}`) }).click()
}

// 批量操作条只在勾选当前页消息后出现。
export const batchAlert = (page: Page) => page.locator('.inbox-list-bar--batch')

export async function selectAllRows(page: Page) {
  await page.getByRole('checkbox', { name: '全选当前页消息' }).check()
}
