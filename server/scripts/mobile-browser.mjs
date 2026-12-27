// Drive only the isolated test server. Synthetic credentials arrive over stdin.
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import assert from 'node:assert/strict'
const { chromium } = createRequire(new URL('../../apps/web/package.json', import.meta.url))('@playwright/test')
const { url, password, web } = JSON.parse(readFileSync(0, 'utf8'))
const browser = await chromium.launch({channel:process.env.MOBILE_BROWSER_CHANNEL||'chrome'})
const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true })
const page=await context.newPage()
page.setDefaultTimeout(6500)
await page.context().addInitScript(()=>{
  Object.defineProperty(crypto,'randomUUID',{value:undefined})
  Object.defineProperty(navigator,'locks',{value:undefined})
})
// Optional screenshots contain only isolated synthetic fixtures.
async function capture(name) {
  if (!process.env.MOBILE_SCREENSHOTS) return
  await page.screenshot({path:process.env.MOBILE_SCREENSHOTS+'/'+name+'.png',animations:'disabled',fullPage:!['blank','work-320'].includes(name) && !(await page.getByRole('dialog').count())})
}
async function narrowList(name){
  await page.setViewportSize({width:320,height:640})
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth && Array.from(document.querySelectorAll('.inspection-list li')).every(el=>el.scrollWidth<=el.clientWidth+1)))
  await capture(name+'-320')
  await page.setViewportSize({width:393,height:852})
}
let dirtyPrompts=0
page.on('dialog',dialog=>{
  if(dialog.message().includes('尚未保存'))dirtyPrompts++
  return dialog.accept()
})
const refocus=async pattern=>{
  step='refocus '+String(pattern)
  const refetch=page.waitForResponse(r=>pattern.test(r.url()))
  await page.evaluate(()=>window.dispatchEvent(new Event('visibilitychange')))
  assert.ok((await refetch).ok())
}
let step = 'start', lastError = ''
const button = name => page.getByRole('button', {name,exact:typeof name==='string'})
const click = async name => { step = String(name); await button(name).first().click() }
const pick = async (label,id) => {
  step=label
  await click('选择'+label)
  const dialog=page.getByRole('dialog')
  await dialog.locator('button[value="'+id+'"]').click()
  await dialog.waitFor({state:'hidden'})
}
const fixture = n=>'a0000000-0000-0000-0000-0000000000'+n
const department='10000000-0000-0000-0000-000000000002'
const scope = async (submit,week='04')=>{
  await click('筛选')
  const sheet=page.getByRole('dialog')
  for (const value of [fixture('03'),fixture(week),]){
    await sheet.locator('button[value="'+value+'"]').click()
  }
  if(submit){
    await sheet.getByText(/提交去向/).first().waitFor()
    const choice=sheet.locator('button[value="'+department+'"]')
    if(await choice.count())await choice.click()
    await page.getByRole('button',{name:'选择班级（选填）'}).waitFor();await capture('filters')}
  await click('查看结果')
}
const mobile='/api/v1/mobile/'
page.on('response',async response=>{
  if(response.status()>=400) lastError=response.status()+' '+new URL(response.url()).pathname.split('/').slice(3,5).join('/')+' '+new URL(response.url()).searchParams.get('kind')+' '+(await response.json().catch(()=>({}))).code
})
try {
  console.log('Mobile browser Chromium '+browser.version())
  await page.goto(url+'/m/')
  await page.getByLabel('账号').waitFor()
  await page.getByLabel('账号').fill('extension-fixture')
  await page.getByLabel('密码',{exact:true}).fill(password)
  await click('显示密码')
  assert.equal(await page.getByLabel('密码',{exact:true}).getAttribute('type'),'text')
  await click('隐藏密码')
  assert.equal(await page.getByLabel('密码',{exact:true}).getAttribute('type'),'password')
  const identity=page.waitForResponse(r=>r.url()===url+mobile+'me')
  await click('登录')
  const {types}=await (await identity).json()
  assert.equal(types.length,8)
  const tab = name=>page.getByRole('link',{name,exact:true})
  await button(/日常检查/).waitFor()
  assert.equal(await button(new RegExp(types[0].name)).count(),0)
  await page.locator('.office-nav a[aria-current] span').waitFor()
  await capture('home')
  assert.equal(await page.locator('.office-nav a:not([aria-current]) span').first().evaluate(el=>el.offsetWidth),0)
  await tab('我的').click()
  await button('退出登录').waitFor()
  await capture('account')
  await tab('首页').click()
  await click(/日常检查/)
  const tasks=['录入记录','我的记录','待提交','我的提交']
  await button(types[0].name).waitFor()
  assert.equal(await page.locator('.catalog button').count(),8)
  for(const action of tasks)assert.equal(await button(action).count(),0)
  await click(types[0].name)
  await click('录入记录')
  await click('返回')
  assert.ok(await button('录入记录').evaluate(e=>e===document.activeElement))
  const tabTop=(await button('我的记录').boundingBox()).y
  for(const action of ['待提交','我的提交','我的记录']){
    await click(action)
    await button(action).and(page.locator('[aria-current="page"]')).waitFor()
    assert.equal(await tab('首页').count(),0)
    assert.equal(await page.locator('.task-tabs').count(),1)
    assert.equal((await button(action).boundingBox()).y,tabTop)
    if(action==='待提交'){
      await click('录入记录')
      await click('返回')
      await button(action).and(page.locator('[aria-current="page"]')).waitFor()
    }
  }
  for(const width of [320,393]){
    await page.setViewportSize({width,height:852})
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
    await capture('type-'+width)
  }
  await click('返回工作台')
  assert.ok(await button(types[0].name).evaluate(e=>e===document.activeElement))
  for(const width of [320,390,768,1440,393]){
    await page.setViewportSize({width,height:852})
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
  }
  step='restricted portal'
  for(const readOnly of [true,false]){
    await page.route('**/mobile/me',async route=>{
      const response=await route.fetch()
      const profile=await response.json()
      profile.systemRole='MEMBER'
      profile.isSuperAdmin=false
      profile.types=readOnly?[{...types[0],canEnter:false,canSubmit:false},{...types[1],canEnter:false,canView:false,canSubmit:false,canReadBatches:false}]:[]
      await route.fulfill({response,json:profile})
    })
    await page.reload()
    if(readOnly)await button(types[0].name).waitFor()
    else await page.getByText('当前没有可用的检查类型，请联系管理员核对授权。').waitFor()
    assert.equal(await button('录入记录').count(),0)
    assert.equal(await button('待提交').count(),0)
    assert.equal(await page.getByRole('navigation').getByRole('link').count(),3)
    if(readOnly){
      assert.equal(await page.locator('.catalog button').count(),1)
      await click(types[0].name)
      await button('我的记录').waitFor()
      await button('我的提交').waitFor()
      assert.equal(await button('录入记录').count(),0)
      assert.equal(await button('待提交').count(),0)
      await page.goto(url+'/m/types/'+types[0].code+'/new')
      await page.getByText('当前没有录入权限。').waitFor()
      await page.goto(url+'/m/types/'+types[1].code)
      await page.getByText('页面不存在或当前没有权限。').waitFor()
      await click('返回工作台')
    }
    await page.unroute('**/mobile/me')
  }
  await page.reload()
  await button(types[0].name).waitFor()
  console.log('Mobile browser type navigation and simulated restricted portal PASS')
  await tab('工作台').click()
  await button(new RegExp(types[0].name)).waitFor()
  const marks=await page.locator('.catalog button svg[aria-hidden="true"]').evaluateAll(icons=>icons.map(icon=>icon.innerHTML))
  assert.equal(marks.length,types.length)
  assert.equal(new Set(marks).size,types.length)
  await capture('work')
  await page.setViewportSize({width:320,height:568})
  await button(new RegExp(types.at(-1).name)).scrollIntoViewIfNeeded()
  await page.evaluate(()=>window.scrollTo(0,document.documentElement.scrollHeight))
  const last=await button(new RegExp(types.at(-1).name)).boundingBox()
  assert.ok(last.y+last.height<=(await page.getByRole('navigation').boundingBox()).y)
  await tab('工作台').click({trial:true})
  await capture('work-320')
  await page.setViewportSize({width:393,height:852})
  step='current week defaults'
  let currentWeek={semesterId:fixture('03'),id:fixture('15'),weekNo:2}
  await page.route('**/mobile/me',async route=>{
    const response=await route.fetch()
    await route.fulfill({response,json:{...await response.json(),currentWeek}})
  })
  const newEntry=url+'/m/types/'+types[0].code+'/new'
  await page.goto(newEntry)
  await button('选择录入周次').getByText(/第2周/).waitFor()
  assert.match(await button('选择录入学期').innerText(),/Fixture/)
  await capture('default-week')
  await click('返回')
  await button('返回工作台').waitFor()
  await button('筛选').getByText('第2周').waitFor()
  await click('筛选')
  await click('重置')
  const unrestricted=page.waitForResponse(r=>r.url().includes('/mobile/inspections?')&&!r.url().includes('semesterId')&&!r.url().includes('weekId'))
  await click('查看结果')
  assert.ok((await unrestricted).ok())
  await button('筛选').getByText('全部学期').waitFor()
  await click('录入记录')
  await pick('录入周次',fixture('04'))
  await refocus(/mobile\/me$/)
  assert.match(await button('选择录入周次').innerText(),/第1周/)
  await click('返回')
  await click('放弃并离开')
  currentWeek={...currentWeek,id:fixture('99')}
  await page.goto(newEntry)
  await button('选择录入周次').getByText('请选择').waitFor()
  assert.ok(await button('选择检查日期').isDisabled())
  currentWeek=null
  let activeTerm=true
  await page.route('**/mobile/context-options?**',async route=>{
    if(new URL(route.request().url()).searchParams.get('kind')!=='semesters')return route.continue()
    const response=await route.fetch()
    const data=await response.json()
    for(const item of data.items)item.currentSemester=activeTerm&&item.id===fixture('03')
    await route.fulfill({response,json:data})
  })
  await page.goto(newEntry)
  await button('选择录入学期').getByText(/Fixture/).waitFor()
  await button('选择录入周次').getByText('请选择').waitFor()
  activeTerm=false
  console.log('Mobile browser current week, manual override and unavailable week PASS')
  for(const [idx,type] of types.entries()){
    const open=async action=>{
      await page.goto(url+'/m/work')
      await click(new RegExp(type.name))
      if(!idx && action==='录入记录'){await button(action).waitFor();await capture('tasks')}
      await click(action)
    }
    let lost
    const commit=async (name,method,pattern)=>{
      // First type loses the request then the response. Second resolves after commit.
      const inject=idx<2
      let initial
      if(inject) await page.route(pattern, async route=>{
        if(route.request().method()!==method) return route.continue()
        if(idx===0){
          if(!initial){initial=route.request().postData();return route.abort('failed')}
          assert.equal(route.request().postData(),initial)
        }
        const response=await route.fetch()
        if(!response.ok())return route.fulfill({response})
        lost=await response.json()
        await route.abort('failed')
      })
      const result=page.waitForResponse(r=>r.request().method()===method&&pattern.test(r.url())||inject&&r.url().includes(mobile+'operations/'))
      result.catch(() => {})
      await click(name)
      if(name==='确认送审'||name==='核对并重提原批次'){
        if(!idx){
          await click('取消')
          await click(name)
          await capture(name==='确认送审'?'confirm':'resubmit')
        }
        await click(name==='确认送审'?'确认提交':'确认重提')
      }
      if(inject) {
        if(idx===0){
          await page.goBack()
          await click('安全重试')
          await page.waitForFunction(()=>!document.querySelector('section[role=alert] button:disabled'))
          await click('查询结果')
        }else if(name==='确认送审'){
          await button('查询结果').waitFor()
          await page.route('**/mobile/me',async route=>{
            const response=await route.fetch()
            const profile=await response.json()
            for(const item of profile.types){item.canSubmit=false;item.canEnter=false;item.writeEnabled=false}
            await route.fulfill({response,json:profile})
          })
          await refocus(/\/mobile\/me$/)
          await click('结束未确认操作')
          await click('确认结束')
          await page.getByText('原操作已生效。',{exact:false}).first().waitFor()
          await page.unroute('**/mobile/me')
          console.log('Mobile browser pending after simulated gate close PASS')
        }else {await click('结束未确认操作');await click('确认结束')}
        await page.unroute(pattern)
      }
      const res=await result
      assert.ok(res.ok())
      const receipt=await res.json()
      if(inject)assert.deepEqual(receipt,lost)
      assert.equal(receipt.outcome,'APPLIED')
      return receipt
    }
    await open('录入记录')
    await button('返回').waitFor()
    const target=await button('返回').boundingBox()
    assert.ok(target.width>=44 && target.height>=44)
    if(!idx){
      step='back corner'
      await button('返回').click({position:{x:3,y:3}})
      await button('返回工作台').waitFor()
      assert.ok(await button('录入记录').evaluate(e=>e===document.activeElement))
      await click('返回工作台')
      await click(new RegExp(type.name))
      await click('录入记录')
    }
    assert.equal(await page.locator('select').count(),0)
    if(!idx){
      await click('选择录入学期')
      await click('取消')
      assert.equal(await button('选择录入学期').innerText(),'请选择')
      assert.ok(await button('选择录入学期').evaluate(el=>el===document.activeElement))
    }
    if(!idx){
      assert.ok(await button('选择检查日期').isDisabled())
      await capture('blank')
    }
    await pick('录入学期',fixture('03'))
    await pick('录入周次',fixture('04'))
    if(!idx){
      await click('选择录入周次')
      await page.getByRole('dialog').locator('button[aria-pressed=true]').waitFor()
      await capture('week')
      await page.keyboard.press('Escape')
    }
    if(await button('选择录入归属').count()) await pick('录入归属','00000000-0000-0000-0000-000000000000')
    if(['LATE_RETURN','DORMITORY_HYGIENE','PUBLIC_DORMITORY_HYGIENE'].includes(type.code)){
      await pick('宿舍区',fixture('10'))
      await pick('宿舍楼',fixture('11'))
      await pick(type.code==='PUBLIC_DORMITORY_HYGIENE'?'责任寝室':'寝室',fixture('12'))
    }else {
      if(!idx){
        await click('选择学生班级')
        const sheet=page.getByRole('dialog')
        await sheet.getByText('未录入班级').waitFor()
        await capture('tree')
        await sheet.getByRole('searchbox').fill('未录入')
        await sheet.getByText('未录入班级').click()
        await button('选择学生班级').getByText(/未录入班级/).waitFor()
      }
      await pick(type.code.includes('HYGIENE')?'责任学生班级':'学生班级',fixture('06'))
    }
    if(type.code==='CLASSROOM_HYGIENE')await pick('教室',fixture('09'))
    const selectStudent=type.code.includes('HYGIENE')?'选择责任学生':'选择学生'
    await click(selectStudent)
    const chooser=page.getByRole('dialog')
    if(idx===0){
      await chooser.getByRole('button',{name:/Synthetic student/}).waitFor()
      await capture('chooser')
      await chooser.getByRole('searchbox').fill('Synthetic')
      await chooser.getByRole('button',{name:'搜索'}).click()
    }
    await chooser.getByRole('button',{name:/Synthetic student/}).click()
    if(idx===0){
      await click(selectStudent)
      await click('取消')
      assert.ok(await button(selectStudent).evaluate(e=>e===document.activeElement))
    }
    if(['ATTENDANCE_RATE','UNATTENDED_CLASSROOM'].includes(type.code)){
      await pick('课程',fixture('13')); await pick('教室',fixture('09'))
      await click('选择节次范围')
      if(!idx){
        const start=page.getByRole('spinbutton',{name:'开始节次'})
        await start.hover()
        await page.mouse.wheel(0,132)
        await page.waitForFunction(()=>Number(document.querySelector('[role=spinbutton]').getAttribute('aria-valuenow'))>2)
        const end=page.getByRole('spinbutton',{name:'结束节次'})
        await end.press('ArrowDown')
        await end.press('ArrowDown')
        await button(/确定 · 共 3 节/).waitFor()
        await capture('wheel')
        await click('取消')
        assert.equal(await button('选择节次范围').innerText(),'请选择')
        await click('选择节次范围')
      }
      await click(/确定 · 共 2 节/)
    }
    if(type.code.includes('HYGIENE'))await pick('检查结果','QUALIFIED')
    const dateTrigger=button('选择检查日期')
    await dateTrigger.click()
    const calendar=page.getByRole('dialog',{name:'选择检查日期'})
    if(!idx){
      assert.ok(await button('2026-09-08').isDisabled())
      assert.ok(await button('确定').isDisabled())
      await click('2026-09-02')
      await page.keyboard.press('Escape')
      assert.equal(await dateTrigger.innerText(),'请选择')
      await dateTrigger.click()
    }
    await calendar.getByRole('button',{name:'2026-09-03'}).click()
    if(!idx)await capture('calendar')
    await click('确定')
    assert.equal(await dateTrigger.innerText(),'2026-09-03')
    if(!idx){
      await dateTrigger.click()
      assert.equal(await button('2026-09-03').getAttribute('aria-pressed'),'true')
      await click('2026-09-04')
      await click('取消')
      assert.equal(await dateTrigger.innerText(),'2026-09-03')
      assert.ok(await dateTrigger.evaluate(el=>el===document.activeElement))
    }
    await page.setViewportSize({width:320,height:640})
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
    await page.setViewportSize({width:393,height:852})
    const gaps=await page.getByLabel('备注').evaluate(field=>{
      const card=field.closest('section').getBoundingClientRect()
      const box=field.getBoundingClientRect()
      return [box.left-card.left,card.right-box.right,card.bottom-box.bottom]
    })
    assert.ok(Math.max(...gaps)-Math.min(...gaps)<1 && gaps[0]>=16)
    if(process.env.MOBILE_SCREENSHOTS){
      await page.evaluate(()=>window.scrollTo(0,0))
      await page.screenshot({path:process.env.MOBILE_SCREENSHOTS+'/'+type.code+'-top.png'})
      await page.evaluate(()=>window.scrollTo(0,document.documentElement.scrollHeight))
      await page.screenshot({path:process.env.MOBILE_SCREENSHOTS+'/'+type.code+'-bottom.png'})
    }
    await capture(type.code)
    const record=await commit('保存记录','POST',/\/mobile\/inspections$/)
    if(idx===1){
      await click('查看已保存记录')
      await page.getByRole('heading',{name:'记录详情'}).waitFor()
    await button('编辑记录').waitFor();await capture('detail')
      const before=dirtyPrompts
      await click('编辑记录')
      await click('选择学生')
      await chooser.getByRole('searchbox').fill('ignored')
      await click('取消')
      await click('返回')
      await button('编辑记录').waitFor()
      assert.equal(dirtyPrompts,before)
      await click('编辑记录')
      await click('选择学生')
      await chooser.getByRole('button',{name:/Alternate student/}).click()
      await click('返回')
      await click('取消')
      await button('选择学生').waitFor()
      await click('返回')
      await click('放弃并离开')
      await button('编辑记录').waitFor()
      assert.equal(dirtyPrompts,before)
      console.log('Mobile browser selection dirty guard PASS')
      await click('编辑记录')
      await page.getByLabel('备注').fill('手机未保存')
      await page.getByLabel('修改原因').fill('   ')
      await click('保存记录')
      step='blank edit reason'
      await page.getByText('请填写修改原因，不能只输入空格。').waitFor()
      await page.setExtraHTTPHeaders({'X-Fixture-Edit':record.resourceId})
      await refocus(/\/edit-options$/)
      await button('重新加载记录').waitFor()
      assert.equal(await page.getByLabel('备注').inputValue(),'手机未保存')
      assert.ok(await button('保存记录').isDisabled())
      await page.setExtraHTTPHeaders({})
      await click('重新加载记录')
      await click('确认重新加载')
      await page.waitForFunction(()=>Array.from(document.querySelectorAll('textarea')).some(t=>t.value==='外部修订'))
      await click('返回')
      await click('编辑记录')
      assert.equal(await page.getByLabel('备注').inputValue(),'外部修订')
      await click('返回')
      console.log('Mobile browser concurrent edit and reopen PASS')
    }
    if(idx===0){
      await click('继续录入')
      assert.equal(await dateTrigger.innerText(),'请选择')
      assert.equal(await button('选择节次范围').innerText(),'请选择')
    }
    if(!idx){
      await open('我的记录')
      await click('筛选')
      const filters=page.getByRole('dialog',{name:'筛选记录'})
      await filters.locator('button[value="'+fixture('03')+'"]').click()
      await filters.locator('button[value="b0000000-0000-0000-0000-000000000027"]').click()
      await click('选择班级（选填）')
      await page.getByRole('button',{name:'未录入班级'}).waitFor()
      await page.keyboard.press('Escape')
      await filters.getByRole('button',{name:'选择班级（选填）'}).click()
      await page.getByRole('button',{name:'未录入班级'}).click()
      await click('查看结果')
      await page.getByText('暂无检查记录').waitFor()
      await capture('empty')
      await scope(false)
      await button(/^查看记录/).first().waitFor()
      await capture('records');await narrowList('records')
      await click(/^查看记录/)
      await click('返回我的记录')
      await button(/^查看记录/).first().waitFor()
      assert.ok(await button(/^查看记录/).first().evaluate(e=>e===document.activeElement))
    }
    await open('待提交')
    await scope(true)
    if(idx===0){
      await click('筛选')
      await click('重置')
      await click('关闭筛选')
      await page.getByRole('checkbox').first().waitFor()
      await page.getByLabel('搜索学生').fill('Synthetic')
      const searched=page.waitForResponse(r=>r.url().endsWith('/submission-candidates/search'))
      await click('搜索')
      const found=await (await searched).json()
      assert.equal(found.total,1)
      assert.ok(!JSON.stringify(found).includes('S-FIXTURE'))
    }
    step='candidate'
    await page.getByRole('checkbox').first().check()
    if(!idx){
      await capture('select');await narrowList('select')
      await click('查看详情')
      await page.getByRole('heading',{name:'记录详情'}).waitFor()
      await page.getByText('检查日期',{exact:true}).waitFor()
      await capture('candidate-detail')
      await click('返回待提交')
      assert.ok(await page.getByRole('checkbox').first().isChecked())
      await click('我的记录')
      await click('取消')
      assert.ok(await page.getByRole('checkbox').first().isChecked())
      await click('筛选')
      await page.getByRole('dialog').locator('button[value="'+fixture('15')+'"]').click()
      await page.getByRole('dialog').locator('button[value="'+department+'"]').click()
      await click('查看结果')
      await click('取消')
      await click('关闭筛选')
      assert.ok(await page.getByRole('checkbox').first().isChecked())
    }
    await click('核对所选记录')
    if(!idx){
      await button('确认送审').waitFor()
      await capture('review')
      await click('返回选择')
      assert.ok(await page.getByRole('checkbox').first().isChecked())
      assert.ok(await button('核对所选记录').evaluate(e=>e===document.activeElement))
      await page.getByText(/已选记录（1 条）/).click()
      await button('移除').waitFor()
      await click('核对所选记录')
    }
    const batch=await commit('确认送审','POST',/\/mobile\/submissions$/)
    step='return'
    const returned=await page.request.post(url+'/api/v1/department-submissions/'+batch.resourceId+'/return',{headers:{Authorization:'Bearer '+web},data:{version:batch.rowVersion,reason:'重新核对'}})
    assert.ok(returned.ok())
    const openBatch=async()=>{
      await open('我的提交')
      await scope(false)
      if(!idx){await button(/查看批次.*已退回/).first().waitFor();await capture('batches');await narrowList('batches')}
      await click(/查看批次.*已退回/)
    }
    await openBatch()
    if(idx===0){
      await page.reload()
      await page.getByRole('heading',{name:'提交详情'}).waitFor()
    }
    if(!idx){await button('编辑').waitFor();await page.getByText('首次提交').waitFor();assert.equal(await page.locator('.readout details').count(),0);await capture('returned')}
    await click('编辑')
    await page.getByLabel('修改原因').fill('核对修订')
    if(!idx)await capture('edit')
    const update=await commit('保存记录','PATCH',/\/mobile\/inspections\/[^/]+$/)
    assert.equal(record.resourceId,update.resourceId)
    await openBatch()
    const revised=await commit('核对并重提原批次','POST',/\/mobile\/submissions\/[^/]+\/resubmit$/)
    assert.equal(revised.resourceId,batch.resourceId);assert.equal(revised.revisionNo,2)
    console.log('Mobile browser '+type.code+' PASS')
  }
  step='cross-page'
  await page.goto(url+'/m/types/ATTENDANCE_RATE/submit')
  await scope(true,'15')
  await page.getByRole('checkbox').first().check()
  await click('下一页')
  await page.getByText('第 2 页',{exact:true}).waitFor()
  await page.getByRole('checkbox').first().check()
  await page.setExtraHTTPHeaders({'X-Fixture-Stale':'yes'})
  const stale=page.waitForResponse(r=>r.url().endsWith('/submission-candidates/verify'))
  await click('核对所选记录')
  const outdated=await (await stale).json()
  assert.equal(outdated.items.length,2)
  assert.ok(outdated.items.every(i=>!i.eligible&&i.summary))
  await page.getByText('所选记录已更新，请重新核对后送审。').waitFor()
  await page.setExtraHTTPHeaders({})
  const verified=page.waitForResponse(r=>r.url().endsWith('/submission-candidates/verify'))
  await click('核对所选记录')
  const check=await (await verified).json()
  assert.equal(check.items.length,2)
  assert.ok(check.items.every(i=>i.eligible&&i.summary?.id===i.id))
  assert.equal(new Set(check.items.map(i=>i.id)).size,2)
  console.log('Mobile browser cross-page verify PASS')
  step='multi-tab'
  await page.goto(url+'/m/me')
  await button('退出登录').waitFor()
  const second=await page.context().newPage()
  second.setDefaultTimeout(6000)
  let resume,started
  const held=new Promise(resolve=>resume=resolve)
  const active=new Promise(resolve=>started=resolve)
  await second.route('**/mobile/auth/refresh',async route=>{
    const reply=await route.fetch()
    started()
    await held
    await route.fulfill({response:reply})
  })
  await second.goto(url+'/m/')
  await active
  await click('退出登录')
  resume()
  await page.getByLabel('账号').waitFor()
  await second.getByLabel('账号').waitFor()
  await second.close()
  await page.reload()
  await page.getByLabel('账号').waitFor()
  console.log('Mobile browser delayed refresh + logout PASS')
  // Simulate an old Set-Cookie arriving after a newer login, without
  // serializing cookies or exposing browser credentials to application JS.
  const loginAgain=async(account='extension-fixture')=>{
    const logged=page.waitForResponse(r=>r.url().endsWith('/mobile/auth/login'))
    await page.getByLabel('账号').fill(account)
    await page.getByLabel('密码',{exact:true}).fill(password)
    await click('登录')
    await tab('我的').click()
    await button('退出登录').waitFor()
    return (await (await logged).json()).accessToken
  }
  await loginAgain()
  const old=await page.context().cookies()
  await page.context().clearCookies()
  await page.reload()
  await loginAgain()
  await page.context().addCookies(old)
  await page.reload()
  await page.getByLabel('账号').waitFor()
  console.log('Mobile browser stale cookie rejected PASS')
  step='mismatched cookie logout'
  const firstAccess=await loginAgain('second-fixture')
  const firstCookies=await context.cookies()
  await context.clearCookies()
  await page.reload()
  const currentAccess=await loginAgain()
  await context.addCookies(firstCookies)
  const authStatus=async access=>(await page.request.get(url+mobile+'auth/me',{headers:{Authorization:'Bearer '+access}})).status()
  assert.equal(await authStatus(firstAccess),200)
  assert.equal(await authStatus(currentAccess),200)
  await click('退出登录')
  await page.getByLabel('账号').waitFor()
  assert.equal(await authStatus(firstAccess),200)
  assert.equal(await authStatus(currentAccess),401)
  console.log('Mobile browser logout revokes current identity only PASS')
} catch(error) {
  await capture('failure')
  console.log('Mobile browser FAILED '+step+' '+lastError+' '+error.name)
  process.exitCode=1
} finally {await browser.close()}
