import { expect, test, type BrowserContext, type Page } from '@playwright/test'

// 用合成接口验证学生 H5 的浏览器行为。后端、文书转换和存储由独立集成测试验证。
const reportId = '10000000-0000-4000-8000-000000000011'
const priorReportId = '10000000-0000-4000-8000-000000000012'
const publicDisciplineId = '10000000-0000-4000-8000-000000000021'
const privateDisciplineId = '10000000-0000-4000-8000-000000000031'
const recordId = '20000000-0000-4000-8000-000000000031'
const reportPath = `/student/reports/${reportId}`
const privatePath = `/student/my-disciplines/${privateDisciplineId}`
const recordsPath = '/student/records'
const semester = '2026–2027 学年秋季学期'
const priorSemester = '2025–2026 学年春季学期'
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAADAAAAAkCAIAAABAJy5dAAAAPklEQVR4nO3OMQ0AIAwAsEnBGTbnBDE8qICRrEkFNHLtr0T5QEioZ2jMfEBISEhISEhIqG+okJCQ0G0HlpJFwJoDKkcAAAAASUVORK5CYII=',
  'base64',
)

function documentItem(id: string, title: string) {
  return { id, title, number: '', date: '2026-12-19', semesterName: semester, weekNo: 14, finalized: true, typeName: '通报' }
}

const documentLists = {
  '/public/reports': [
    documentItem(reportId, '测试周通报'),
    { ...documentItem(priorReportId, '往年测试周通报'), semesterName: priorSemester, weekNo: 7 },
  ],
  '/public/disciplines': [
    { ...documentItem(publicDisciplineId, '测试公开文书'), number: '测试〔2026〕1号', typeName: '警告', weekNo: 0 },
  ],
  '/student/disciplines': [
    { ...documentItem(privateDisciplineId, '测试本人文书'), number: '测试〔2026〕2号', typeName: '警告', weekNo: 0 },
  ],
}

type ServiceControls = {
  active: boolean
  forced: boolean
  refreshStatus: number
  refreshGate?: Promise<void>
  failList: boolean
  pageStatus: number
  corruptImage: boolean
  pageCount: number
  version: string
  additionalReports: ReturnType<typeof documentItem>[]
  emptyFinalized: boolean
}

async function mockStudentServices(context: BrowserContext, options: Partial<ServiceControls> = {}) {
  const controls: ServiceControls = {
    active: false, forced: false, refreshStatus: 401, failList: false, pageStatus: 200,
    corruptImage: false, pageCount: 3, version: 'fixture-version-1', additionalReports: [], emptyFinalized: false, ...options,
  }
  const calls: { endpoint: string; search: string; authorization?: string }[] = []
  const unauthorized = { status: 401, json: { code: 'UNAUTHORIZED', message: '请登录' } }
  const lists = { ...documentLists, '/public/reports': [...documentLists['/public/reports'], ...controls.additionalReports] }
  let account = 'A'
  const credentials = () => ({ accessToken: `synthetic-student-${account}`, mustChangePassword: controls.forced })

  await context.route('**/api/v1/**', async route => {
    const request = route.request()
    const url = new URL(request.url())
    const endpoint = url.pathname.slice('/api/v1'.length)
    const authorization = request.headers().authorization
    calls.push({ endpoint, search: url.search, authorization })

    switch (endpoint) {
      case '/student/auth/refresh':
        await controls.refreshGate
        if (controls.active) return route.fulfill({ json: credentials() })
        if (controls.refreshStatus === 401) return route.fulfill(unauthorized)
        return route.fulfill({ status: controls.refreshStatus, json: { code: 'TEMP_FAILURE', message: '认证服务暂时不可用' } })
      case '/student/auth/login':
        controls.active = true
        account = request.postDataJSON().studentNo === '2026000002' ? 'B' : 'A'
        return route.fulfill({ json: credentials() })
      case '/student/auth/activate':
      case '/student/auth/logout':
      case '/student/auth/change-password':
        controls.active = false
        controls.forced = false
        return route.fulfill({ status: 204 })
      case '/student/me':
        return route.fulfill({ json: { name: '*测', studentNo: '****0001', status: 'ACTIVE' } })
      case '/student/records': {
        if (!authorization) return route.fulfill(unauthorized)
        const finalized = url.searchParams.get('finalized') === 'true'
        const item = {
          id: recordId, publicationVersionId: reportId, semesterId: reportId, semesterName: semester,
          weekId: reportId, weekName: '第14周', inspectionTypeCode: 'ATTENDANCE_RATE', inspectionTypeName: '到课',
          className: '合成学生班级', occurredAt: '2026-12-15T08:00:00+08:00', periods: [1], originalHours: 1,
          courseName: finalized ? '合成定稿核对课程' : '合成公示核对课程', canApply: !finalized,
        }
        const items = finalized && controls.emptyFinalized ? [] : [item]
        return route.fulfill({ json: { items, calendar: [], total: items.length, page: 1, pageSize: 100, published: true } })
      }
    }

    if (endpoint.startsWith('/student/') && !authorization) return route.fulfill(unauthorized)
    if (endpoint in lists) {
      if (controls.failList) return route.fulfill({ status: 503, json: { code: 'FAIL', message: '读取公示失败' } })
      const items = lists[endpoint as keyof typeof lists]
      return route.fulfill({ json: { items, total: items.length, page: Number(url.searchParams.get('page')), pageSize: 100 } })
    }

    const preview = endpoint.match(/^(\/public\/(?:reports|disciplines)|\/student\/disciplines)\/([^/]+)\/preview(?:\/(\d+))?$/)
    if (!preview || !lists[preview[1] as keyof typeof lists].some(item => item.id === preview[2])) {
      return route.fulfill({ status: 404, json: { code: 'DOCUMENT_NOT_FOUND', message: '公示不存在' } })
    }
    if (!preview[3]) return route.fulfill({ json: { version: controls.version, pageCount: controls.pageCount } })
    if (url.searchParams.get('version') !== controls.version || controls.pageStatus === 409) {
      return route.fulfill({ status: 409, json: { code: 'DOCUMENT_CHANGED', message: '文书已更新，请刷新' } })
    }
    return route.fulfill({ contentType: 'image/png', body: controls.corruptImage ? '合成损坏图片内容' : png })
  })
  return { controls, calls }
}

function namedButton(page: Page, name: string) {
  return page.getByRole('button', { name, exact: true })
}

async function login(page: Page, studentNo = '2026000001') {
  await expect(page.getByRole('heading', { name: '学生登录' })).toBeVisible()
  await page.locator('#studentNo').fill(studentNo)
  await page.locator('#password').fill('synthetic-password-123')
  await page.locator('button[type=submit]').click()
}

async function expectImageDecoded(page: Page, number: number) {
  const image = page.getByRole('img', { name: `第 ${number} 页`, exact: true })
  await expect(image).toBeVisible()
  await expect.poll(() => image.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBe(48)
  return image
}

async function expectNoHorizontalScroll(page: Page) {
  const width = await page.evaluate(() => ({ total: document.documentElement.scrollWidth, visible: document.documentElement.clientWidth }))
  expect(width.total).toBeLessThanOrEqual(width.visible)
}

test.describe('5.3 学生服务手机流程', () => {
  test.use({ isMobile: true, hasTouch: true, viewport: { width: 393, height: 852 } })

  test('身份恢复挂起和失败时均可读取通报公示', async ({ page, context }) => {
    let release = () => {}
    const refreshGate = new Promise<void>(resolve => { release = resolve })
    const { calls } = await mockStudentServices(context, { refreshStatus: 500, refreshGate })
    const refresh = page.waitForResponse(response => response.url().endsWith('/student/auth/refresh') && response.status() === 500)
    try {
      await page.goto('/student/reports')
      await expect(page.getByText('测试周通报', { exact: true })).toBeVisible()
    } finally {
      release()
    }
    await refresh
    await expect(page.getByText('测试周通报', { exact: true })).toBeVisible()
    expect(calls.filter(call => call.endpoint.startsWith('/student/')).map(call => call.endpoint)).toEqual(['/student/auth/refresh'])
    expect(calls.filter(call => call.endpoint === '/public/reports').map(call => call.authorization)).toContain(undefined)
  })

  test('首页访客先确认登录，取消留在首页，登录后回到所点事项', async ({ page, context }) => {
    const { calls } = await mockStudentServices(context)
    await page.goto('/student/')
    await namedButton(page, '我的处分').click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await namedButton(page, '取消').click()
    await expect(page).toHaveURL(/\/student\/$/)
    await namedButton(page, '我的处分').click()
    await namedButton(page, '去登录').click()
    await expect(page).toHaveURL(/\/student\/login$/)
    expect(calls.some(call => call.endpoint === '/student/disciplines')).toBe(false)
    await login(page)
    await expect(page).toHaveURL(/\/student\/my-disciplines$/)
    await expect(page.getByText('测试本人文书')).toBeVisible()
    expect(calls.some(call => call.endpoint === '/student/disciplines' && call.authorization === 'Bearer synthetic-student-A')).toBe(true)
  })

  test('私有文书深链在登录页刷新后仍打开原文书', async ({ page, context }) => {
    await mockStudentServices(context)
    await page.goto(privatePath)
    await expect(page).toHaveURL(/\/student\/login$/)
    await page.reload()
    await login(page)
    await expect(page).toHaveURL(new RegExp(`${privatePath}$`))
    await expectImageDecoded(page, 1)
  })

  test('首次激活后登录恢复私有文书深链', async ({ page, context }) => {
    await mockStudentServices(context)
    await page.goto(privatePath)
    await page.getByRole('link', { name: '首次激活' }).click()
    await expect(page.getByRole('heading', { name: '首次激活账号' })).toBeVisible()
    await page.locator('#studentNo').fill('2026000001')
    await page.locator('#name').fill('虚构甲')
    await page.locator('#password').fill('synthetic-password-123')
    await page.locator('#confirmPassword').fill('synthetic-password-123')
    await page.locator('button[type=submit]').click()
    await expect(page.getByRole('heading', { name: '账号已激活' })).toBeVisible()
    await page.getByRole('link', { name: '前往登录' }).click()
    await login(page)
    await expect(page).toHaveURL(new RegExp(`${privatePath}$`))
  })

  test('强制改密再登录后恢复原私有文书', async ({ page, context }) => {
    await mockStudentServices(context, { forced: true })
    await page.goto(privatePath)
    await login(page)
    await expect(page).toHaveURL(/\/student\/change-password$/)
    await page.locator('#currentPassword').fill('synthetic-password-123')
    await page.locator('#password').fill('synthetic-password-124')
    await page.locator('#confirmPassword').fill('synthetic-password-124')
    await page.locator('button[type=submit]').click()
    await login(page)
    await expect(page).toHaveURL(new RegExp(`${privatePath}$`))
  })

  test('私有记录详情保留 item 深链', async ({ page, context }) => {
    await mockStudentServices(context)
    await page.goto(`${recordsPath}?item=${recordId}`)
    await login(page)
    await expect(page).toHaveURL(new RegExp(`\\?item=${recordId}$`))
    await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
  })

  test('核对版和定稿版单独读取，定稿详情无申请入口', async ({ page, context }, testInfo) => {
    const { calls } = await mockStudentServices(context, { active: true })
    await page.goto(recordsPath)
    await expect(page.getByText('合成公示核对课程')).toBeVisible()
    await page.screenshot({ path: testInfo.outputPath('tabs.png') })
    await namedButton(page, '违纪记录').click()
    await expect(page.getByText('合成定稿核对课程')).toBeVisible()
    await expect(page.getByText('合成公示核对课程')).toHaveCount(0)
    await page.getByRole('button', { name: /合成定稿核对课程/ }).click()
    const detail = `${recordsPath}?view=finalized&item=${recordId}`
    await expect(page).toHaveURL(new RegExp(`view=finalized&item=${recordId}$`))
    await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
    await page.reload()
    await expect(page.getByText('合成定稿核对课程', { exact: true })).toBeVisible()
    await expect(page.getByText('申请消除', { exact: false })).toHaveCount(0)
    const settings = await context.newPage()
    await settings.goto('/student/me?view=security')
    await namedButton(settings, '退出登录').click()
    await expect(page).toHaveURL(/\/student\/login$/)
    await expect(page.getByText('合成定稿核对课程', { exact: true })).toHaveCount(0)
    await page.reload()
    await login(page)
    await expect(page).toHaveURL(url => url.pathname + url.search === detail)
    await expect(page.getByText('合成定稿核对课程', { exact: true })).toBeVisible()
    await namedButton(page, '我的通报').click()
    await expect(page).toHaveURL(/\/student\/records\?view=finalized$/)
    await expect(namedButton(page, '违纪记录')).toHaveAttribute('aria-pressed', 'true')
    expect(calls.some(call => call.endpoint === '/student/records' && new URLSearchParams(call.search).get('finalized') === 'true')).toBe(true)
  })

  test('违纪记录按发生日期筛选，范围边界包含当日，空记录单独提示', async ({ page, context }) => {
    const { controls } = await mockStudentServices(context, { active: true })
    await page.goto(`${recordsPath}?view=finalized`)
    await namedButton(page, '筛选').click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText('进度', { exact: true })).toHaveCount(0)
    await chooseDay(page, '发生日期', '2026-12-15')
    await dialog.getByRole('button', { name: '查看结果（1）' }).click()
    await expect(page.getByText('合成定稿核对课程')).toBeVisible()
    await namedButton(page, '筛选').click()
    await expect(page.getByRole('button', { name: /发生日期/ })).toContainText('2026-12-15')
    await chooseDay(page, '发生日期', '2026-12-16')
    await dialog.getByRole('button', { name: '查看结果（0）' }).click()
    await expect(page.getByText('没有符合条件的记录')).toBeVisible()
    await namedButton(page, '清空筛选').click()
    await expect(page.getByText('合成定稿核对课程')).toBeVisible()
    controls.emptyFinalized = true
    await page.reload()
    await expect(page.getByRole('status')).toHaveText('暂无违纪记录')
  })

  test('跨标签退出清除私有文书和 Blob，另一账号重新授权读取', async ({ page, context }) => {
    const { calls } = await mockStudentServices(context, { active: true })
    await page.addInitScript(() => {
      const revocations: string[] = []
      Reflect.set(window, 'documentPreviewRevocations', revocations)
      const revoke = URL.revokeObjectURL.bind(URL)
      URL.revokeObjectURL = url => { revocations.push(url); revoke(url) }
    })
    await page.goto(privatePath)
    const original = await expectImageDecoded(page, 1)
    const url = await original.getAttribute('src')
    expect(url).toMatch(/^blob:/)
    const other = await context.newPage()
    await other.goto('/student/me?view=security')
    await namedButton(other, '退出登录').click()
    await expect(page).toHaveURL(/\/student\/login$/)
    await expect(original).toHaveCount(0)
    expect(await page.evaluate(source => Reflect.get(window, 'documentPreviewRevocations').includes(source), url)).toBe(true)
    await login(page, '2026000002')
    await expect(page).toHaveURL(new RegExp(`${privatePath}$`))
    await expectImageDecoded(page, 1)
    expect(calls.some(call => call.endpoint.endsWith('/preview/1') && call.authorization === 'Bearer synthetic-student-B')).toBe(true)
  })

  test('文书版本过期后刷新读取新版本', async ({ page, context }) => {
    const { controls, calls } = await mockStudentServices(context, { pageStatus: 409 })
    await page.goto(reportPath)
    await expect(page.getByRole('alert').filter({ hasText: '页面加载失败' }).first()).toBeVisible()
    controls.version = 'fixture-version-2'
    controls.pageStatus = 200
    await namedButton(page, '刷新文书').first().click()
    await expectImageDecoded(page, 1)
    expect(calls.some(call => new URLSearchParams(call.search).get('version') === 'fixture-version-2')).toBe(true)
  })

  test('PNG 无法解码时提示失败并可就地重试', async ({ page, context }) => {
    const { controls } = await mockStudentServices(context, { corruptImage: true })
    await page.goto(`/student/disciplines/${publicDisciplineId}`)
    await expect(page.getByRole('alert').filter({ hasText: '页面加载失败' }).first()).toBeVisible()
    controls.corruptImage = false
    await namedButton(page, '重试').first().click()
    await expectImageDecoded(page, 1)
  })
})

test('通报列表失败重试、按学期筛选，公示深链经刷新和返回仍有效', async ({ page, context }) => {
  await page.setViewportSize({ width: 1440, height: 852 })
  const { controls } = await mockStudentServices(context, { failList: true })
  const ready = page.waitForResponse(response => response.url().endsWith('/student/auth/refresh'))
  await page.goto('/student/')
  await ready
  await page.getByRole('link', { name: '通报公示', exact: true }).click()
  await expect(page.getByRole('alert').filter({ hasText: '读取公示失败' })).toBeVisible()
  controls.failList = false
  await namedButton(page, '重试').click()
  await expect(page.getByText('测试周通报', { exact: true })).toBeVisible()
  await namedButton(page, '筛选').click()
  await page.getByRole('button', { name: priorSemester, exact: true }).click()
  await expect(page.getByText('测试周通报', { exact: true })).toHaveCount(1)
  await page.getByRole('button', { name: /^查看结果/ }).click()
  await expect(page.getByText('测试周通报', { exact: true })).toHaveCount(0)
  await page.getByRole('link', { name: /往年测试周通报/ }).click()
  await expect(page).toHaveURL(new RegExp(`/student/reports/${priorReportId}$`))
  await page.reload()
  await expectImageDecoded(page, 1)
  await page.goBack()
  await expect(page).toHaveURL(/\/student\/reports$/)
})

test('通报按学期、周次、状态和日期组合筛选，阅读返回保留原位置', async ({ page, context }) => {
  await page.setViewportSize({ width: 768, height: 852 })
  const rows = Array.from({ length: 21 }, (_, index) => ({
    ...documentItem(`10000000-0000-4000-8000-${String(100 + index).padStart(12, '0')}`, `合成核对通报 ${index + 1}`),
    date: '2026-12-18', finalized: false,
  }))
  await mockStudentServices(context, { additionalReports: [
    ...rows,
    { ...rows[0], id: '10000000-0000-4000-8000-000000000202', title: '日期范围外通报', date: '2026-12-17' },
  ] })
  await page.goto('/student/public/reports')
  await namedButton(page, '筛选').click()
  await page.getByRole('button', { name: semester, exact: true }).click()
  await page.getByRole('button', { name: '第14周', exact: true }).click()
  await page.getByRole('button', { name: '核对中', exact: true }).click()
  await chooseDay(page, '公示日期', '2026-12-18')
  await page.getByRole('button', { name: /^查看结果/ }).click()
  await expect(page.getByText('测试周通报', { exact: true })).toHaveCount(0)
  await expect(page.getByText('日期范围外通报')).toHaveCount(0)
  const target = page.getByRole('link', { name: /合成核对通报 21/ })
  await target.scrollIntoViewIfNeeded()
  const scroll = await page.evaluate(() => window.scrollY)
  expect(scroll).toBeGreaterThan(500)
  await target.click()
  await expect(page).toHaveURL(new RegExp(`/student/public/reports/${rows[20].id}$`))
  await expectImageDecoded(page, 1)
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0)
  await page.getByRole('link', { name: '通报公示', exact: true }).click()
  await expect.poll(async () => Math.abs(await page.evaluate(() => window.scrollY) - scroll)).toBeLessThan(8)
  await namedButton(page, '筛选').click()
  await expect(page.getByRole('button', { name: semester, exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('button', { name: '第14周', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('button', { name: '核对中', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('button', { name: /公示日期/ })).toContainText('2026-12-18')
  await namedButton(page, '重置').click()
  await expect(page.getByRole('button', { name: /公示日期/ })).toContainText('不限')
  await page.getByRole('button', { name: /^查看结果/ }).click()
  await expect(page.getByText('往年测试周通报')).toBeVisible()
})

test('处分公示组合筛选按年份、文书类型、字号或标题和发文日期收敛', async ({ page, context }) => {
  await mockStudentServices(context)
  await page.goto('/student/public/disciplines')
  await namedButton(page, '筛选').click()
  await page.getByRole('button', { name: semester, exact: true }).click()
  await page.getByRole('button', { name: '2026', exact: true }).click()
  await page.getByRole('button', { name: '警告', exact: true }).click()
  await chooseDay(page, '发文日期', '2026-12-19')
  await page.getByLabel('字号或标题').fill('找不到的测试字号')
  await page.getByRole('button', { name: /^查看结果/ }).click()
  await expect(page.getByText('暂无符合条件的公示。')).toBeVisible()
  await namedButton(page, '筛选').click()
  await page.getByLabel('字号或标题').fill('测试〔2026〕1号')
  await page.getByRole('button', { name: /^查看结果/ }).click()
  await expect(page.getByText('测试公开文书')).toBeVisible()
  await namedButton(page, '筛选').click()
  await page.getByLabel('字号或标题').fill('公开文书')
  await page.getByRole('button', { name: /^查看结果/ }).click()
  await expect(page.getByText('测试公开文书')).toBeVisible()
  await namedButton(page, '筛选').click()
  await namedButton(page, '重置').click()
  await expect(page.getByLabel('字号或标题')).toHaveValue('')
  await page.getByRole('button', { name: /^查看结果/ }).click()
})

test.describe('320px 阅读器', () => {
  test.use({ isMobile: true, hasTouch: true, viewport: { width: 320, height: 852 } })

  test('放大、旋转和跳页时页面保持在视口内', async ({ page, context }) => {
    await mockStudentServices(context)
    await page.goto(reportPath)
    const first = await expectImageDecoded(page, 1)
    await expect(page.locator('.campus')).not.toBeVisible()
    for (const name of ['缩小', '放大', '旋转', '跳转']) {
      const bounds = await namedButton(page, name).boundingBox()
      expect(bounds?.width).toBeGreaterThanOrEqual(44)
      expect(bounds?.height).toBeGreaterThanOrEqual(44)
    }
    await expectNoHorizontalScroll(page)
    await namedButton(page, '放大').click()
    await namedButton(page, '旋转').click()
    const image = await first.boundingBox()
    const frame = await first.locator('..').boundingBox()
    if (!image || !frame) throw new Error('无法测量旋转后的预览')
    expect(image.y).toBeGreaterThanOrEqual(frame.y - 1)
    expect(image.y + image.height).toBeLessThanOrEqual(frame.y + frame.height + 1)
    await expectNoHorizontalScroll(page)
    await page.getByRole('spinbutton').fill('3')
    await namedButton(page, '跳转').click()
    await expectImageDecoded(page, 3)
  })

  test('移动触控允许浏览器原生双指放大', async ({ page, context }) => {
    await mockStudentServices(context)
    await page.goto(reportPath)
    const image = await expectImageDecoded(page, 1)
    await image.scrollIntoViewIfNeeded()
    const bounds = await image.boundingBox()
    if (!bounds) throw new Error('无法确定双指放大的文书位置')
    const session = await context.newCDPSession(page)
    await session.send('Input.synthesizePinchGesture', {
      x: bounds.x + bounds.width / 2, y: Math.min(bounds.y + bounds.height / 2, 745),
      scaleFactor: 1.4, gestureSourceType: 'touch',
    })
    await expect.poll(() => page.evaluate(() => window.visualViewport?.scale)).toBeGreaterThan(1.1)
    await session.detach()
  })
})

test('阅读器进入真实浏览器全屏，可缩放、跳页并退出', async ({ page, context }) => {
  await mockStudentServices(context)
  await page.goto(reportPath)
  await expectImageDecoded(page, 1)
  await namedButton(page, '全屏').click()
  await expect(namedButton(page, '退出全屏')).toBeVisible()
  await expect.poll(() => page.evaluate(() => document.fullscreenElement?.tagName)).toBe('SECTION')
  await namedButton(page, '放大').click()
  await expect(page.getByText('125%', { exact: true })).toBeVisible()
  await page.getByRole('spinbutton').fill('3')
  await namedButton(page, '跳转').click()
  const third = await expectImageDecoded(page, 3)
  await expect(third).toBeInViewport()
  await namedButton(page, '退出全屏').click()
  await expect(namedButton(page, '全屏')).toBeVisible()
  await expect.poll(() => page.evaluate(() => Boolean(document.fullscreenElement))).toBe(false)
})

test('100 页文书按需载入，跳转到最后一页时无需下载其余页', async ({ page, context }) => {
  await page.setViewportSize({ width: 768, height: 852 })
  const { calls } = await mockStudentServices(context, { pageCount: 100 })
  await page.goto(reportPath)
  await expectImageDecoded(page, 1)
  const imageRequests = () => calls.filter(call => /\/preview\/[0-9]+$/.test(call.endpoint))
  expect(imageRequests().length).toBeLessThan(10)
  await page.getByRole('spinbutton').fill('100')
  await namedButton(page, '跳转').click()
  await expectImageDecoded(page, 100)
  expect(imageRequests().length).toBeLessThan(15)
  await expectNoHorizontalScroll(page)
})

test('手机公示筛选收起日期并支持键盘关闭选项', async ({ page, context }, testInfo) => {
  await mockStudentServices(context)
  await page.setViewportSize({ width: 393, height: 852 })
  await page.goto('/student/')
  await expect(page.getByRole('heading', { name: '日常管理' })).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath('home.png') })
  await page.getByRole('link', { name: '通报公示', exact: true }).click()
  await expect(page.getByText('往年测试周通报')).toBeVisible()
  await expect(page.getByRole('button', { name: /公示日期/ })).toHaveCount(0)
  await page.screenshot({ path: testInfo.outputPath('reports.png') })
  const trigger = namedButton(page, '筛选')
  await trigger.click()
  const sheet = page.getByRole('dialog')
  await expect(sheet).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath('sheet.png') })
  await sheet.getByRole('button', { name: priorSemester, exact: true }).click()
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
  await expect(page.getByText('测试周通报', { exact: true })).toBeVisible()
  await page.setViewportSize({ width: 320, height: 680 })
  await trigger.click()
  await expect(page.getByRole('button', { name: /公示日期/ })).toBeVisible()
  expect(await sheet.evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0)
})

async function chooseDay(page: Page, label: string, day: string) {
  await page.clock.setFixedTime(new Date('2026-12-19T12:00:00'))
  await page.getByRole('button', { name: new RegExp(label) }).click()
  const calendar = page.getByRole('dialog', { name: '选择' + label })
  await calendar.getByRole('button', { name: day, exact: true }).click()
  await calendar.getByRole('button', { name: day, exact: true }).click()
  await calendar.getByRole('button', { name: '确定', exact: true }).click()
}

test('跨月范围仅确认后生效，取消保留原值，列表链接悬停无下划线', async ({ page, context }, testInfo) => {
  await mockStudentServices(context)
  await page.clock.setFixedTime(new Date('2026-12-19T12:00:00'))
  await page.goto('/student/reports')
  const link = page.getByRole('link', { name: /往年测试周通报/ })
  await link.hover()
  await expect(link).toHaveCSS('text-decoration-line', 'none')
  await page.setViewportSize({ width: 393, height: 852 })
  await namedButton(page, '筛选').click()
  const date = page.getByRole('button', { name: /公示日期/ })
  await date.click()
  await namedButton(page, '上个月').click()
  await namedButton(page, '2026-11-30').click()
  await namedButton(page, '下个月').click()
  await namedButton(page, '2026-12-18').click()
  await page.screenshot({ path: testInfo.outputPath('calendar.png') })
  await namedButton(page, '确定').click()
  await expect(date).toContainText('2026-11-30 至 2026-12-18')
  await date.click()
  await namedButton(page, '清空').click()
  await namedButton(page, '关闭日历').click()
  await expect(date).toContainText('2026-11-30 至 2026-12-18')
})
