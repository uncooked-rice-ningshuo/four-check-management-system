async (page) => {
  const fixture = __FIXTURE__
  const base = page.url().split('/').slice(0, 3).join('/')
  const cases = []
  const browserErrors = []
  page.on('pageerror', error => browserErrors.push(error.message))
  const check = (condition, message) => { if (!condition) throw new Error(message) }
  const login = async loginName => {
    const responsePromise = page.waitForResponse(response => response.url().includes('/api/v1/auth/login') && response.request().method() === 'POST')
    await page.getByRole('textbox', { name: '账号', exact: true }).fill(loginName)
    await page.getByLabel('密码', { exact: true }).fill(fixture.authPassword)
    await page.getByRole('button', { name: /登\s*录/ }).click()
    const response = await responsePromise
    check(response.status() === 200, `Synthetic account login failed for ${loginName}: ${response.status()}`)
    await page.getByRole('group', { name: '当前工作上下文' }).waitFor()
    return (await response.json()).accessToken
  }
  const logout = async () => {
    await page.getByRole('button', { name: /账户菜单/ }).click()
    await page.getByRole('menuitem', { name: /退出登录/ }).click()
    await page.waitForURL('**/login')
  }
  const chooseOption = async (label, optionName) => {
    const combobox = page.getByRole('combobox', { name: label })
    await combobox.click()
    if (label === '权限动作') {
      await combobox.fill(optionName)
      await combobox.press('Enter')
      return
    }
    const option = page.locator('.ant-select-dropdown:visible .ant-select-item-option')
      .filter({ hasText: optionName })
    await option.waitFor()
    check(await option.count() === 1, `Expected one ${optionName} option in ${label}`)
    await option.click()
  }
  const selectOption = async (label, optionName) => {
    const combobox = page.getByRole('combobox', { name: label })
    await combobox.click()
    const option = page.locator('.ant-select-dropdown:visible .ant-select-item-option')
      .filter({ hasText: optionName })
    await option.waitFor()
    check(await option.count() === 1, `Expected one ${optionName} option in ${label}`)
    await option.click()
  }
  const reportPath = `${base}/reports/weekly-summary`
  // Legacy obligation configuration is no longer available.
  await page.goto(reportPath)
  await page.getByRole('heading', { name: '通报工作台', exact: true }).waitFor()
  check(await page.getByText('该周应交范围配置', { exact: true }).count() === 0, 'Obligation management remains visible')
  const disabledConfigWrite = await page.request.post(base + '/api/v1/reports/obligations', { data: {} })
  check(disabledConfigWrite.status() === 404, `Legacy obligation write route remains available: ${disabledConfigWrite.status()}`)
  cases.push('逐周应交配置页面和写入路由已退役')

  await logout()
  const submitterToken = await login(fixture.weeklyReport.submitter)
  const deniedMemberReceipt = await page.request.post(base + '/api/v1/department-submissions', {
    headers: { Authorization: `Bearer ${submitterToken}` },
    data: { scope: { semesterId: fixture.weeklyReport.semesterId, weekId: fixture.weeklyReport.weekId,
      departmentId: fixture.weeklyReport.departmentId, inspectionTypeId: fixture.weeklyReport.inspectionTypeId },
      records: [], kind: 'ZERO_RECORD', idempotencyKey: 'member-zero-receipt' },
  })
  check(deniedMemberReceipt.status() === 403, `Member created a zero receipt: ${deniedMemberReceipt.status()}`)
  cases.push('普通成员不能创建新零回执')

  await logout()
  const reviewerToken = await login(fixture.weeklyReport.reviewer)
  const reviewMetadata = await page.request.get(base + '/api/v1/inspections/context-options?typeCode=ATTENDANCE_RATE&purpose=review&kind=semesters&page=1&pageSize=200', {
    headers: { Authorization: `Bearer ${reviewerToken}` },
  })
  const reviewMetadataBody = await reviewMetadata.json()
  check(reviewMetadata.status() === 200 && reviewMetadataBody.inspectionTypeId === fixture.weeklyReport.inspectionTypeId &&
    reviewMetadataBody.items.some(item => item.id === fixture.weeklyReport.semesterId),
  `Review-only navigation metadata unavailable: ${reviewMetadata.status()} ${JSON.stringify(reviewMetadataBody)}`)
  const reviewWeeksResponse = await page.request.get(base + `/api/v1/inspections/context-options?typeCode=ATTENDANCE_RATE&purpose=review&kind=weeks&semesterId=${fixture.weeklyReport.semesterId}&page=1&pageSize=200`, {
    headers: { Authorization: `Bearer ${reviewerToken}` },
  })
  const reviewWeeksBody = await reviewWeeksResponse.json()
  const selectedWeekOption = reviewWeeksBody.items?.find(item => item.id === fixture.weeklyReport.weekId)
  check(reviewWeeksResponse.status() === 200 && selectedWeekOption,
    `Selected review week metadata unavailable: ${reviewWeeksResponse.status()} ${JSON.stringify(reviewWeeksBody)}`)
  const recordRead = await page.request.get(base + `/api/v1/inspections/attendance?semesterId=${fixture.weeklyReport.semesterId}&weekId=${fixture.weeklyReport.weekId}`, {
    headers: { Authorization: `Bearer ${reviewerToken}` },
  })
  check(recordRead.status() === 403, `Review-only account read inspection records: ${recordRead.status()}`)
  await page.goto(`${base}/`)
  const attendanceNavigation = page.getByRole('link', { name: '旷课检查', exact: true })
  await attendanceNavigation.waitFor()
  await attendanceNavigation.click()
  await page.waitForURL('**/inspections/attendance**')
  cases.push('仅批次审核权限可从侧栏进入对应业务页面')
  const batchDrawerButton = page.getByRole('button', { name: '检查提交批次', exact: true })
  await batchDrawerButton.waitFor()
  await batchDrawerButton.click()
  const batchDrawer = page.getByRole('dialog', { name: '旷课提交批次' })
  await batchDrawer.waitFor()
  await page.setViewportSize({ width: 879, height: 980 })
  await page.waitForFunction(() => {
    const wrapper = document.querySelector('.submission-batches-drawer')?.closest('.ant-drawer-content-wrapper')
    const bounds = wrapper?.getBoundingClientRect()
    return bounds && bounds.left <= 1 && Math.abs(bounds.width - window.innerWidth) <= 1
  })
  const filters = batchDrawer.locator('.submission-batch-filter-grid')
  const actionRow = batchDrawer.locator('.submission-batch-actions')
  const filterBounds = await filters.boundingBox()
  const actionBounds = await actionRow.boundingBox()
  check(filterBounds && actionBounds && actionBounds.y > filterBounds.y + filterBounds.height,
    'Zero-receipt action is not separated from the batch filters at 879px')
  await page.screenshot({ path: '/tmp/department-submission-batches-879.png', animations: 'disabled' })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.waitForFunction(() => {
    const wrapper = document.querySelector('.submission-batches-drawer')?.closest('.ant-drawer-content-wrapper')
    const bounds = wrapper?.getBoundingClientRect()
    return bounds && bounds.left <= 1 && Math.abs(bounds.width - window.innerWidth) <= 1
  })
  check(await batchDrawer.getByRole('combobox', { name: '批次学期筛选' }).isVisible() &&
    await batchDrawer.getByRole('combobox', { name: '批次周次筛选' }).isVisible() &&
    await batchDrawer.getByRole('combobox', { name: '批次部门筛选' }).isVisible(),
  'Batch filters are not reachable at narrow viewport')
  check(await batchDrawer.getByRole('heading', { name: '筛选批次' }).isVisible() &&
    await batchDrawer.getByRole('button', { name: '确认本部门本周无记录', exact: true }).isVisible(),
  'Batch filters or the review action are clipped at narrow viewport')
  check(await batchDrawer.getByText('当前范围暂无提交批次', { exact: true }).isVisible(),
    'Narrow batch empty state is clipped')
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    'Narrow batch drawer causes page-level horizontal overflow')
  await page.screenshot({ path: '/tmp/department-submission-batches-narrow.png', animations: 'disabled' })
  await page.setViewportSize({ width: 1440, height: 1000 })
  const statusPattern = '**/api/v1/department-submissions/zero-receipt-status?*'
  await page.route(statusPattern, route => route.fulfill({ status: 500, json: { code: 'INTERNAL_ERROR', message: '测试失败重试' } }))
  await selectOption('批次学期筛选', '浏览器回归学期')
  await selectOption('批次周次筛选', selectedWeekOption.label)
  await selectOption('批次部门筛选', '学习部')
  const zeroReceiptStatusPath = `/api/v1/department-submissions/zero-receipt-status?semesterId=${fixture.weeklyReport.semesterId}&weekId=${fixture.weeklyReport.weekId}&departmentId=${fixture.weeklyReport.departmentId}&inspectionTypeId=${fixture.weeklyReport.inspectionTypeId}`
  const failedReceiptButton = batchDrawer.getByRole('button', { name: '确认本部门本周无记录', exact: true })
  await batchDrawer.getByRole('button', { name: '重试', exact: true }).waitFor({ timeout: 15000 })
  check(await failedReceiptButton.isDisabled(), 'Scope status failure left zero receipt confirmation enabled')
  await page.unroute(statusPattern)
  await batchDrawer.getByRole('button', { name: '重试', exact: true }).click()
  cases.push('状态查询失败时禁用确认，重试后恢复')
  const beforeReceiptResponse = await page.request.get(base + zeroReceiptStatusPath, { headers: { Authorization: `Bearer ${reviewerToken}` } })
  const beforeReceipt = await beforeReceiptResponse.json()
  check(beforeReceiptResponse.status() === 200 && beforeReceipt.canConfirm === true && beforeReceipt.hasEffectiveRecords === false,
    `Complete-scope zero receipt status was not available: ${beforeReceiptResponse.status()} ${JSON.stringify(beforeReceipt)}`)
  const receiptButton = batchDrawer.getByRole('button', { name: '确认本部门本周无记录', exact: true })
  await receiptButton.waitFor()
  await receiptButton.click()
  await page.getByText(/确认范围：.*学习部。确认该检查类型没有任何有效记录？/).waitFor()
  const receiptResponsePromise = page.waitForResponse(response =>
    response.url().endsWith('/api/v1/department-submissions') && response.request().method() === 'POST')
  await page.getByRole('button', { name: '确认无记录', exact: true }).click()
  const receiptResponse = await receiptResponsePromise
  const submissionBody = await receiptResponse.json()
  check(receiptResponse.status() === 201 && submissionBody.kind === 'ZERO_RECORD' && submissionBody.status === 'CONFIRMED' && submissionBody.zeroReceiptState === 'ACTIVE' &&
    submissionBody.scope.weekId === fixture.weeklyReport.weekId && submissionBody.scope.departmentId === fixture.weeklyReport.departmentId &&
    submissionBody.recordIds.length === 0,
  `Browser zero receipt confirmation failed: ${receiptResponse.status()} ${JSON.stringify(submissionBody)}`)
  const afterReceiptResponse = await page.request.get(base + zeroReceiptStatusPath, { headers: { Authorization: `Bearer ${reviewerToken}` } })
  const afterReceipt = await afterReceiptResponse.json()
  check(afterReceiptResponse.status() === 200 && afterReceipt.hasActiveReceipt === true && afterReceipt.canConfirm === false,
    `Confirmed zero receipt did not disable the authoritative action: ${afterReceiptResponse.status()} ${JSON.stringify(afterReceipt)}`)
  const confirmedReceiptButton = batchDrawer.getByRole('button', { name: '本周已确认无记录', exact: true })
  await confirmedReceiptButton.waitFor({ timeout: 5000 })
  check(await confirmedReceiptButton.isDisabled(), 'Confirmed zero receipt button should be disabled')
  cases.push('确认后按钮禁用并显示本周已确认无记录')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.waitForFunction(() => {
    const wrapper = document.querySelector('.submission-batches-drawer')?.closest('.ant-drawer-content-wrapper')
    const bounds = wrapper?.getBoundingClientRect()
    return bounds && bounds.left <= 1 && Math.abs(bounds.width - window.innerWidth) <= 1
  })
  const batchTableRegion = batchDrawer.getByRole('region', { name: '提交批次数据表，可横向滚动' })
  await batchTableRegion.waitFor()
  const batchTableMetrics = await batchTableRegion.evaluate(element => ({
    tabIndex: element.tabIndex, scrollWidth: element.scrollWidth, clientWidth: element.clientWidth,
  }))
  check(batchTableMetrics.tabIndex === 0 && batchTableMetrics.scrollWidth > batchTableMetrics.clientWidth,
    `Narrow batch table is not keyboard reachable inside its horizontal scroll region: ${JSON.stringify(batchTableMetrics)}`)
  await batchTableRegion.hover()
  await page.mouse.wheel(batchTableMetrics.scrollWidth, 0)
  await page.waitForFunction(() => {
    const region = document.querySelector('.submission-batch-table-scroll')
    return region && region.scrollLeft + region.clientWidth >= region.scrollWidth - 1
  })
  const lastActionVisible = await batchTableRegion.evaluate(element => {
    const button = element.querySelector('tbody .submission-row-actions button')
    const area = element.getBoundingClientRect()
    const bounds = button?.getBoundingClientRect()
    return element.scrollLeft > 0 && bounds && bounds.left >= area.left && bounds.right <= area.right
  })
  check(lastActionVisible, '滚动到批次表最右侧后应能看到完整的操作按钮')
  await page.setViewportSize({ width: 1440, height: 1000 })
  const receiptRequest = receiptResponse.request().postDataJSON()
  const replay = await page.request.post(base + '/api/v1/department-submissions', {
    headers: { Authorization: `Bearer ${reviewerToken}` }, data: receiptRequest,
  })
  const replayBody = await replay.json()
  check(replay.status() === 201 && replayBody.id === submissionBody.id && replayBody.status === 'CONFIRMED',
    `Zero receipt idempotent replay failed: ${replay.status()} ${JSON.stringify(replayBody)}`)
  const duplicate = await page.request.post(base + '/api/v1/department-submissions', {
    headers: { Authorization: `Bearer ${reviewerToken}` }, data: { ...receiptRequest, idempotencyKey: 'second-receipt' },
  })
  check(duplicate.status() === 409, `Second zero receipt was accepted: ${duplicate.status()}`)
  cases.push('审核批次抽屉直接确认零回执，重复请求幂等且不同请求不能重复确认')
  await batchDrawer.getByRole('button', { name: '关闭', exact: true }).click()

  await logout()
  await login(fixture.weeklyReport.manager)
  await page.goto(reportPath)
  await page.getByRole('heading', { name: '通报工作台', exact: true }).waitFor()
  await page.getByRole('row').filter({ hasText: '旷课' }).getByText('1 批 · 0 条记录 · 零回执 1', { exact: true }).waitFor()
  cases.push('通报汇总保留已确认零回执，不计为实际记录')

  check(browserErrors.length === 0, `Uncaught browser errors: ${browserErrors.join('; ')}`)
  return { cases, browserErrors, browserVersion: await page.context().browser().version() }
}
