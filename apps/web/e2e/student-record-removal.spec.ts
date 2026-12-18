import { expect, test, type Page } from '@playwright/test'

// Chrome runs the actual student H5 against a fixed synthetic API contract.
// This verifies browser interaction and request behavior without testing the Go API or storage.
const recordsPath = '/student/records'
const course = '网络应用设计与软件工程实践专题'
const existingApplicationId = '10000000-0000-4000-8000-000000000001'
const newApplicationId = '10000000-0000-4000-8000-000000000002'
const attendanceId = '20000000-0000-4000-8000-000000000001'
const morningId = '20000000-0000-4000-8000-000000000002'
const publicationVersionId = '30000000-0000-4000-8000-000000000001'
const attachmentId = '40000000-0000-4000-8000-000000000001'
const occurredAt = '2026-12-15T08:00:00+08:00'
const submittedAt = '2026-12-15T12:20:00+08:00'
const proof = {
  name: 'synthetic-proof.png',
  mimeType: 'image/png',
  buffer: Buffer.from(
    'iVBORw0KGgoAAAANSUhEUgAAADAAAAAkCAIAAABAJy5dAAAAPklEQVR4nO3OMQ0AIAwAsEnBGTbnBDE8qICRrEkFNHLtr0T5QEioZ2jMfEBISEhISEhISEhIqG+okJCQ0G0HlpJFwJoDKkcAAAAASUVORK5CYII=',
    'base64',
  ),
}

type Application = {
  id: string
  version: number
  status: 'PENDING' | 'WITHDRAWN'
  description: string
  periods: number[]
  submittedAt: string
  attachments: { id: string }[]
}
type Submission = {
  publicationVersionId: string
  recordId?: string
  version?: number
  description: string
  periods: number[]
  attachmentIds: string[]
}

async function mockStudentApi(page: Page, { existing = false, loseFirstResponse = false, extraWeeks = 0 } = {}) {
  const captured = {
    submissions: [] as { key: string | undefined; body: Submission }[],
    withdrawals: 0,
    resubmissions: 0,
    uploads: 0,
    unexpected: [] as string[],
  }
  const applicationFor = (body: Submission, id: string, version: number): Application => ({
    id,
    version,
    status: 'PENDING',
    description: body.description,
    periods: body.periods,
    attachments: body.attachmentIds.map(id => ({ id })),
    submittedAt,
  })
  let application: Application | undefined = existing ? {
    id: existingApplicationId, version: 1, status: 'PENDING', submittedAt,
    description: '首次申请说明', periods: [3], attachments: [],
  } : undefined
  const successfulRequests = new Map<string, { request: string; application: Application }>()
  const identifiers = { semesterId: '50000000-0000-4000-8000-000000000001', weekId: '60000000-0000-4000-8000-000000000001' }
  const common = {
    ...identifiers, semesterName: '秋季学期', weekName: '第15周', publicationVersionId, occurredAt,
    className: '网络工程专业测试行政班级一班', canApply: true,
  }
  await page.route('**/api/v1/student/**', async route => {
    const request = route.request()
    const endpoint = new URL(request.url()).pathname.slice('/api/v1/student'.length)
    const method = request.method()
    if (endpoint === '/auth/refresh' && method === 'POST') {
      return route.fulfill({ json: { accessToken: 'synthetic-browser-fixture', mustChangePassword: false } })
    }
    if (endpoint === '/records' && method === 'GET') {
      return route.fulfill({ json: {
        items: [
          { ...common, id: attendanceId, inspectionTypeCode: 'ATTENDANCE_RATE', inspectionTypeName: '到课', periods: [3, 4],
            courseName: course, classroom: '测试教学楼508', originalHours: 2, application },
          { ...common, id: morningId, inspectionTypeCode: 'MORNING_ATTENDANCE', inspectionTypeName: '早自习', periods: [] },
          ...Array.from({ length: extraWeeks }, (_, i) => ({
            ...common, semesterId:String(i%4), id: crypto.randomUUID(), weekName: '第' + (i+1) + '周',
            semesterName: (2020 + i%4) + '–' + (2021 + i%4) + ' 学年上学期',
            inspectionTypeCode: 'MORNING_ATTENDANCE', inspectionTypeName: '早自习', periods: [],
          })),
        ],
        calendar: [
          { ...identifiers, semesterName:'秋季学期', currentSemester:false, weeks:[15] },
          ...Array.from({length:Math.min(4,extraWeeks)},(_,i)=>({
            semesterId:String(i),semesterName:(2020+i)+'–'+(2021+i)+' 学年上学期',currentSemester:false,
            weeks:Array.from({length:extraWeeks},(_,j)=>j+1).filter(n=>(n-1)%4===i)
          }))
        ],
        total: 2 + extraWeeks, page: 1, pageSize: 100, published: true, currentSemesterId: identifiers.semesterId,
      } })
    }
    if (endpoint === '/removal-attachments' && method === 'POST') {
      captured.uploads++
      return route.fulfill({ status: 201, json: { id: attachmentId } })
    }
    if (endpoint === `/removal-attachments/${attachmentId}` && method === 'GET') {
      return route.fulfill({ body: proof.buffer, contentType: proof.mimeType })
    }
    if (endpoint === '/removal-applications' && method === 'POST') {
      const body: Submission = request.postDataJSON()
      const key = request.headers()['idempotency-key']
      captured.submissions.push({ key, body })
      if (!key) return route.fulfill({ status: 400, json: { code: 'INVALID_REQUEST', message: '缺少请求编号' } })
      const previous = successfulRequests.get(key)
      if (previous) {
        if (previous.request !== request.postData()) {
          return route.fulfill({ status: 409, json: { code: 'VERSION_CONFLICT', message: '请求内容已变化' } })
        }
        return route.fulfill({ status: 201, json: previous.application })
      }
      if (application) {
        return route.fulfill({ status: 409, json: { code: 'VERSION_CONFLICT', message: '该记录已有申请' } })
      }
      application = applicationFor(body, newApplicationId, 1)
      successfulRequests.set(key, { request: request.postData() ?? '', application })
      if (loseFirstResponse) {
        return route.fulfill({ status: 503, json: { code: 'SERVICE_UNAVAILABLE', message: '申请响应暂未确认，请重试' } })
      }
      return route.fulfill({ status: 201, json: application })
    }
    if (endpoint === `/removal-applications/${existingApplicationId}/withdraw` && method === 'POST' && application) {
      if (request.postDataJSON().version !== application.version) {
        return route.fulfill({ status: 409, json: { code: 'VERSION_CONFLICT', message: '申请已变化，请刷新' } })
      }
      captured.withdrawals++
      application = { ...application, status: 'WITHDRAWN', version: application.version + 1 }
      return route.fulfill({ status: 204 })
    }
    if (endpoint === `/removal-applications/${existingApplicationId}/resubmit` && method === 'POST' && application?.status === 'WITHDRAWN') {
      captured.resubmissions++
      const body: Submission = request.postDataJSON()
      if (body.version !== application.version || !request.headers()['idempotency-key']) {
        return route.fulfill({ status: 409, json: { code: 'VERSION_CONFLICT', message: '申请已变化，请刷新' } })
      }
      application = applicationFor(body, application.id, application.version + 1)
      return route.fulfill({ status: 201, json: application })
    }
    captured.unexpected.push(`${method} ${endpoint}`)
    return route.fulfill({ status: 404, json: { code: 'NOT_FOUND', message: '无此测试接口' } })
  })
  return captured
}

function attendance(page: Page) {
  return page.getByRole('button', { name: new RegExp(course) })
}

async function expectNoHorizontalScroll(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    await page.evaluate(() => document.documentElement.clientWidth),
  )
}

test.describe('学生销记录手机流程', () => {
  test.use({ isMobile: true, hasTouch: true, viewport: { width: 393, height: 852 } })

  test('账号内改密使用二级导航，校验后可返回安全设置', async ({page}, testInfo) => {
    await mockStudentApi(page)
    await page.route('**/api/v1/student/me', route => route.fulfill({json:{name:'*明',studentNo:'****5678',status:'ACTIVE'}}))
    await page.goto('/student/change-password')
    await expect(page.getByRole('heading',{name:'修改密码'})).toBeVisible()
    await expect(page.locator('.campus')).not.toBeVisible()
    await expect(page.getByText('退出登录')).toHaveCount(0)
    await page.screenshot({path:testInfo.outputPath('change.png')})
    await page.getByText('确认修改').tap()
    await expect(page.getByText('请输入当前密码')).toBeVisible()
    await page.getByLabel('账号与安全').tap()
    await expect(page.getByText('个人信息')).toBeVisible()
    await page.getByText('修改密码').tap()
    await expect(page.locator('#currentPassword')).toHaveValue('')
    await expectNoHorizontalScroll(page)
  })

  test('强制改密返回需确认退出，取消后仍在改密页', async ({page}) => {
    await page.route('**/api/v1/student/auth/refresh', route => route.fulfill({json:{accessToken:'fixture',mustChangePassword:true}}))
    await page.route('**/api/v1/student/auth/logout', route => route.fulfill({status:204}))
    await page.goto('/student/me')
    const back = page.getByLabel('退出并返回登录')
    page.once('dialog', dialog => dialog.dismiss())
    await back.tap()
    await expect(back).toBeVisible()
    page.once('dialog', dialog => dialog.accept())
    await back.tap()
    await expect(page).toHaveURL(/student\/login$/)
  })

  test('访客浏览首页和帮助，身份卡与私有深链要求登录', async ({page}) => {
    const privateCalls: string[] = []
    await page.route('**/api/v1/student/**', route => {
      const path = new URL(route.request().url()).pathname
      if (!path.endsWith('/auth/refresh')) privateCalls.push(path)
      return route.fulfill({status:401,json:{code:'UNAUTHORIZED',message:'请登录'}})
    })
    await page.goto('/student/')
    await expect(page.getByText('学生服务')).toBeVisible()
    await page.getByRole('link',{name:'我的',exact:true}).tap()
    await expect(page.getByText('退出登录')).toHaveCount(0)
    await page.getByText('帮助中心').tap()
    await page.getByLabel('个人中心').tap()
    await page.getByText('点击登录').tap()
    await expect(page).toHaveURL(/student\/login$/)
    for (const path of ['me?view=security','records','change-password']) {
      await page.goto('/student/' + path)
      await expect(page).toHaveURL(/student\/login$/)
    }
    expect(privateCalls).toEqual([])
  })

  test('个人中心分区、学号按需查看及返回后重新隐藏', async ({page}, testInfo) => {
    await mockStudentApi(page)
    let reveals = 0
    await page.route('**/api/v1/student/me*', route => {
      if (new URL(route.request().url()).searchParams.has('reveal')) {
        reveals++
        return route.fulfill({json:{fullStudentNo:'12345678'}})
      }
      return route.fulfill({json:{name:'*明',studentNo:'****5678',gender:'MALE',status:'ACTIVE',
        grade:'2026级',major:'软件工程',className:'软件工程一班'}})
    })
    await page.goto('/student/me')
    await expect(page.getByText('学号 ****5678')).toBeVisible()
    await expect(page.getByText('退出登录')).toHaveCount(0)
    await page.screenshot({path:testInfo.outputPath('my.png')})
    await page.getByText('账号与安全').tap()
    await expect(page.getByText('软件工程一班')).toBeVisible()
    await expect(page.getByText('退出登录')).toBeVisible()
    expect(reveals).toBe(0)
    await page.screenshot({path:testInfo.outputPath('security.png')})
    await page.getByLabel('显示学号').tap()
    await expect(page.getByText('学号 12345678')).toBeVisible()
    await page.getByLabel('个人中心').tap()
    await expect(page.getByText('学号 ****5678')).toBeVisible()
    await page.getByText('帮助中心').tap()
    await page.getByText('忘记密码怎么办？').tap()
    await expect(page.getByText(/请联系学院管理员线下/)).toBeVisible()
    await expectNoHorizontalScroll(page)
  })

  test('长学期与已核验进度对齐，操作按钮字号和高度适合手机', async ({page},testInfo)=>{
    let status = 'APPROVED'
    await mockStudentApi(page,{existing:true})
    await page.route('**/api/v1/student/records?*', async route=>{
      if(route.request().resourceType()!=='fetch') return route.fallback()
      await route.fulfill({json:{page:1,pageSize:100,total:1,published:true,calendar:[
        {semesterId:attendanceId,semesterName:'2026–2027 学年上学期',currentSemester:true,weeks:[13,14]},
        {semesterId:morningId,semesterName:'春季学期',currentSemester:false,weeks:[1]}
      ],items:[{
        id:attendanceId,publicationVersionId,occurredAt,semesterName:'2026–2027 学年上学期',weekName:'第14周',
        currentSemester:true,className:'测试班级',inspectionTypeName:'旷课',inspectionTypeCode:'ATTENDANCE_RATE',
        courseName:course,periods:[1,2],canApply:false,semesterId:attendanceId,weekId:morningId,
        application:{id:existingApplicationId,version:2,status,approvedPeriods:[1],description:'请假',periods:[1,2],submittedAt,attachments:[]}
      }]}})
    })
    await page.goto(recordsPath)
    await page.getByRole('button',{name:'筛选',exact:true}).tap()
    const dialog=page.getByRole('dialog')
    await expect(dialog.getByText('核验完成')).toBeVisible()
    for (const name of ['晚自习','晚归','已同意','已拒绝','第13周']) {
      await expect(dialog.getByRole('button',{name,exact:true})).toHaveCount(1)
    }
    await dialog.getByText('春季学期').tap()
    await expect(dialog.getByText('第1周',{exact:true})).toBeVisible()
    await expect(dialog.getByText('第14周',{exact:true})).toHaveCount(0)
    await expect(dialog.getByText(/查看结果.*0/)).toBeVisible()
    for(const button of await dialog.locator('footer button').all()){
      expect(await button.evaluate(el=>parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(17)
      expect(await button.evaluate(el=>el.clientHeight)).toBeGreaterThanOrEqual(52)
    }
    await expectNoHorizontalScroll(page)
    await page.screenshot({path:testInfo.outputPath('long-filter.png')})
    await dialog.getByLabel('关闭筛选').tap()
    await attendance(page).tap()
    await expect(page.getByRole('heading',{name:'核验完成'})).toBeVisible()
    await expect(page.getByText(/撤回申请|同步|公示|核准节次/)).toHaveCount(0)
    for (status of ['APPLIED', 'PUBLISHED']) {
      await page.reload()
      await expect(page.getByRole('heading',{name:'已同意'})).toBeVisible()
      await expect(page.getByText('核准节次')).toBeVisible()
      await expect(page.getByText(/撤回申请|同步|公示/)).toHaveCount(0)
    }
  })

  for (const count of [8, 9]) {
    test('周次选项边界与长学期换行 ' + count, async ({page}) => {
      await mockStudentApi(page, { extraWeeks: count - 1 })
      await page.goto(recordsPath)
      await page.getByRole('button', {name:'筛选', exact:true}).tap()
      const main = page.getByRole('dialog', {name:'筛选记录'})
      await main.getByRole('button',{name:/选择学期/}).tap()
      await page.getByRole('button',{name:'关闭学期'}).tap()
      if (count === 9) {
        const trigger = main.getByRole('button',{name:/选择周次/})
        const center = (el: Element) => el.getBoundingClientRect().top + el.getBoundingClientRect().height / 2
        expect(Math.abs(await trigger.evaluate(center) - await main.getByText('周次',{exact:true}).evaluate(center))).toBeLessThan(1)
        await trigger.tap()
        await page.getByRole('dialog',{name:'选择周次'}).getByText('第1周',{exact:true}).tap()
        await expect(main.getByRole('button',{name:/选择周次/})).toContainText('第1周')
      } else {
        await main.getByText('第1周',{exact:true}).tap()
      }
      await main.getByText('查看结果（1）').tap()
      await expect(attendance(page)).toHaveCount(0)
      await expectNoHorizontalScroll(page)
    })
  }

  test('筛选可取消、应用及重置，课名作为详情字段', async ({ page }, testInfo) => {
    await mockStudentApi(page, { loseFirstResponse: false })
    await page.goto(recordsPath)
    const trigger = page.getByRole('button', { name: '筛选', exact: true })
    const dialog = page.getByRole('dialog')
    await expect(trigger).toBeVisible()
    await page.screenshot({path:testInfo.outputPath('list.png')})
    await trigger.tap()
    await dialog.getByRole('button', { name: '早自习' }).tap()
    await page.screenshot({path:testInfo.outputPath('filters.png')})
    await dialog.getByLabel('关闭筛选').tap()
    await expect(attendance(page)).toBeVisible()
    await trigger.tap()
    await dialog.getByRole('button', { name: '早自习' }).tap()
    await dialog.getByText(/查看结果/).tap()
    await expect(attendance(page)).toHaveCount(0)
    await trigger.tap()
    await dialog.getByText('重置').tap()
    await dialog.getByText(/查看结果/).tap()
    await attendance(page).tap()
    await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
    await expect(page.getByText(course, { exact: true })).toBeVisible()
    await expectNoHorizontalScroll(page)
    await page.screenshot({path:testInfo.outputPath('details.png'),fullPage:true})
  })

  test('响应丢失后保留节次、说明和图片，原请求重试得到同一编号', async ({ page }, testInfo) => {
    const api = await mockStudentApi(page, { loseFirstResponse: true })
    await page.goto(recordsPath)
    await attendance(page).tap()
    await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
    await expectNoHorizontalScroll(page)
    const explanation = page.getByLabel('申请说明')
    const period = page.getByRole('checkbox', { name: '第 4 节' })
    const submit = page.getByRole('button', { name: '提交申请' })
    await submit.tap()
    await expect(page.getByRole('alert')).toContainText('请选择需要核减的节次')
    await period.tap()
    await expect(period).toBeChecked()
    await expect(page.getByText(/申请核减 .*学时，保留/)).toHaveCount(0)
    const other = page.getByRole('checkbox', { name: '第 3 节' })
    await other.tap()
    await expect(period).toBeChecked()
    await expect(other).toBeChecked()
    await other.tap()
    await expect(other).not.toBeChecked()
    await page.screenshot({ path: testInfo.outputPath('selected-period.png'), fullPage: true })
    await explanation.fill('测试课程第四节已到课，请复核。')
    await page.getByLabel(/证明图片/).setInputFiles(proof)
    const image = page.getByRole('img', { name: '证明图片' })
    await expect.poll(() => image.evaluate(node => (node as HTMLImageElement).naturalWidth)).toBe(48)
    await submit.tap()
    await expect(page.getByRole('alert')).toContainText('申请响应暂未确认，请重试')
    await expect(explanation).toHaveValue('测试课程第四节已到课，请复核。')
    await expect(period).toBeChecked()
    await expect(image).toBeVisible()
    await page.screenshot({ path: testInfo.outputPath('手机提交失败.png'), fullPage: true })
    await submit.tap()
    await expect(page.getByRole('heading', { name: '已提交' })).toBeVisible()
    await expectNoHorizontalScroll(page)
    await expect(page.getByText(newApplicationId, { exact: false })).toBeVisible()
    await expect.poll(() => image.evaluate(node => (node as HTMLImageElement).naturalWidth)).toBe(48)
    expect(api.uploads).toBe(1)
    expect(api.submissions).toHaveLength(2)
    expect(api.submissions[0].key).toBeTruthy()
    expect(api.submissions[1]).toEqual(api.submissions[0])
    expect(api.submissions[0].body).toMatchObject({
      recordId: attendanceId, publicationVersionId, periods: [4], attachmentIds: [attachmentId],
    })
    expect(api.unexpected).toEqual([])
  })

  test('撤回后同页重提，保留原编号并在刷新后回显', async ({ page }, testInfo) => {
    const api = await mockStudentApi(page, { existing: true })
    await page.goto(recordsPath)
    await attendance(page).tap()
    await expect(page.getByRole('heading', { name: '已提交' })).toBeVisible()
    await expect(page.getByRole('list', {name:'办理进度'})).toBeVisible()
    await expectNoHorizontalScroll(page)
    await page.screenshot({path:testInfo.outputPath('receipt.png')})
    page.once('dialog', dialog => dialog.accept())
    await page.getByRole('button', { name: '撤回申请' }).tap()
    await expect(page.getByRole('heading', { name: '已撤回' })).toBeVisible()
    await expect(page.getByRole('heading', { name: '重新申请' })).toBeVisible()
    const submit = page.getByRole('button', { name: '提交申请' })
    await expect(submit).toBeEnabled()
    await page.getByLabel('申请说明').fill('追加同页复核说明')
    await submit.tap()
    await expect(page.getByRole('heading', { name: '已提交' })).toBeVisible()
    await expect(page.getByText(existingApplicationId, { exact: false })).toBeVisible()
    await page.reload()
    await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
    await expect(page.getByRole('heading', { name: '已提交' })).toBeVisible()
    await expect(page.getByText('追加同页复核说明', { exact: true })).toBeVisible()
    expect(api.withdrawals).toBe(1)
    expect(api.resubmissions).toBe(1)
    expect(api.submissions).toHaveLength(0)
    expect(api.unexpected).toEqual([])
  })
})

test('学生销记录桌面键盘、切换与浏览器前进后退', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  const api = await mockStudentApi(page)
  await page.goto(recordsPath)
  await attendance(page).focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
  await expect(page).toHaveURL(new RegExp(`[?&]item=${attendanceId}`))
  await page.getByLabel('申请说明').fill('未提交的到课说明')
  await expectNoHorizontalScroll(page)
  await page.screenshot({ path: testInfo.outputPath('桌面到课申请.png'), fullPage: true })
  await page.goBack()
  await expect(page.getByRole('heading', { name: '我的通报' })).toBeVisible()
  await page.goForward()
  await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
  await expect(page.getByLabel('申请说明')).toHaveValue('')
  await page.getByRole('button', { name: '我的通报' }).click()
  await page.getByRole('button', { name: /早自习/ }).click()
  await expect(page.getByRole('heading', { name: '记录详情' })).toBeVisible()
  await expect(page.getByText('本次按整次申请核减')).toBeVisible()
  await expect(page.getByRole('checkbox')).toHaveCount(0)
  await expect(page.getByLabel('申请说明')).toHaveValue('')
  expect(api.submissions).toHaveLength(0)
  expect(api.unexpected).toEqual([])
})
