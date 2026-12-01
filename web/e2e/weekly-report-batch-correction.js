async (page) => {
  const fixture = __FIXTURE__
  const base = page.url().split('/').slice(0, 3).join('/')
  const cases = []
  const browserErrors = []
  page.on('pageerror', error => browserErrors.push(error.message))
  const check = (condition, message) => { if (!condition) throw new Error(message) }
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto(`${base}/login`)
  const loginResponsePromise = page.waitForResponse(response =>
    response.url().includes('/api/v1/auth/login') && response.request().method() === 'POST')
  await page.getByRole('textbox', { name: '账号', exact: true }).fill('browser-admin')
  await page.getByLabel('密码', { exact: true }).fill(fixture.authPassword)
  await page.getByRole('button', { name: /登\s*录/ }).click()
  const loginResponse = await loginResponsePromise
  check(loginResponse.status() === 200, `Synthetic office admin login failed: ${loginResponse.status()}`)
  await page.getByRole('group', { name: '当前工作上下文' }).waitFor()

  await page.goto(base + '/reports/workbench')
  await page.getByRole('button', {name:'确认数据并生成草稿'}).click()
  await page.getByText('草稿 · V1', {exact:true}).waitFor()
  await page.getByRole('button',{name:'查看明细',exact:true}).first().click()
  const correctedDetailDrawer = page.locator('.weekly-report-record-drawer')
  for (const note of ['批量复核第一项', '批量复核第二项']) {
    if (note === '批量复核第二项') {
      const nextRecords = page.waitForResponse(response => response.url().includes('/versions/1/records?') && /[?&]page=2(&|$)/.test(response.url()))
      await correctedDetailDrawer.locator('.ant-pagination-next button').click()
      await nextRecords
      await correctedDetailDrawer.locator('.ant-spin-spinning').waitFor({state:'hidden'})
    }
    await correctedDetailDrawer.getByRole('button', { name: '修正', exact: true }).first().click()
    const editor = page.locator('.report-correction-modal')
    await editor.getByLabel('备注', { exact: true }).fill(note)
    await editor.getByLabel('处理说明', { exact: true }).fill('办公室逐条核对记录')
    await editor.getByRole('button', { name: '加入待保存修改' }).click()
    await editor.waitFor({ state: 'hidden' })
  }
  const previewResponse = page.waitForResponse(response => response.url().endsWith('/corrections/preview'))
  await correctedDetailDrawer.getByRole('button', { name: '查看待保存修改（2）' }).click()
  const preview = await previewResponse
  check(preview.status() === 200 && Boolean((await preview.json()).indicators?.totals), 'Expected a read-only batch statistics preview')
  const batchReview = page.getByRole('dialog', { name: '本次修订' })
  check(await batchReview.locator('xpath=ancestor-or-self::*[contains(@class,"ant-drawer")]').count() > 0, 'Expected a revision review drawer')
  check(await batchReview.getByRole('columnheader', {name:'修改前'}).count() === 2 &&
    await batchReview.getByRole('columnheader', {name:'修改后'}).count() === 2, 'Expected before and after values for both records')
  await batchReview.getByText(/批量复核第一项/).waitFor()
  await batchReview.getByText(/批量复核第二项/).waitFor()
  let firstRequestId
  await page.route('**/corrections', async route => {
    firstRequestId = route.request().postDataJSON().requestId
    const response = await route.fetch()
    check(response.status() === 201, 'First batch was not committed')
    await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({code:'SERVICE_UNAVAILABLE',message:'模拟提交响应丢失'}) })
  }, {times:1})
  await batchReview.getByRole('button', {name:'生成修订草稿'}).click()
  await batchReview.getByText('尚未确认上次提交结果，可用原请求重试。').waitFor()
  const commitResponse = page.waitForResponse(response => response.url().endsWith('/corrections') && response.request().method() === 'POST')
  await batchReview.getByRole('button', { name: '生成修订草稿' }).click()
  const committed = await commitResponse
  check(committed.status() === 201 && committed.request().postDataJSON().requestId === firstRequestId && committed.request().postDataJSON().records.length === 2 &&
    (await committed.json()).report.versionNo === 2, 'Two manual changes did not create exactly V2')
  await page.getByText('草稿 · V2', { exact: true }).waitFor()
  cases.push('两条记录逐项暂存，统一预览并提交到真实 API，V1 只增加一个 V2')
  check(!browserErrors.length, browserErrors.join('; '))
  return { cases, browserErrors, faultInjection: ['真实 API 已提交后返回模拟 503，原请求重试只生成 V2'] }
}
