import { expect } from '@playwright/test'
import { test } from './fixture'

test.skip(!process.env.TEMPLATE_GUI_PASSWORD,'使用 document-templates 一次性数据库')
test.use({ video:'on', actionTimeout:10000, launchOptions:{channel:'chrome',slowMo:300} })
test('逐档模板在真实服务中预览、修改并保存',async({page})=>{
  const login = await page.request.post('/api/v1/auth/login',{data:{loginName:'browser-admin',password:process.env.TEMPLATE_GUI_PASSWORD}})
  expect(login.status()).toBe(200)
  await page.goto('/discipline/documents')
  const row = page.getByRole('row').filter({has:page.getByRole('rowheader',{name:'FIRST',exact:true})})
  const revision=Number((await row.innerText()).match(/第 (\d+) 版/)?.[1])
  expect(revision).toBeGreaterThan(0)
  await row.getByRole('button',{name:'预览',exact:true}).click()
  const sample = page.getByLabel('处分文件示例预览')
  await expect(sample.getByLabel('模板正文预览')).toContainText('陈小禾')
  await sample.getByRole('button',{name:'放大预览'}).click()
  await sample.getByRole('button',{name:'适应宽度'}).click()
  await page.screenshot({path:test.info().outputPath('active-template-example.png')})
  await page.getByRole('dialog').getByRole('button',{name:/close|关闭/i}).first().click()
  await row.getByRole('button',{name:'编辑模板'}).click()
  const body = page.getByLabel('文件模板正文')
  await body.locator('p').click()
  await page.keyboard.press('End')
  await page.keyboard.press('Enter')
  await page.keyboard.insertText('归档核对')
  await page.getByRole('button',{name:'红头行',exact:true}).click()
  await page.getByRole('button',{name:'保存并启用'}).click()
  await page.getByRole('button',{name:/^启\s*用$/}).click()
  await expect(row).toContainText(`第 ${revision+1} 版`)
  await page.reload()
  await row.getByRole('button',{name:'预览',exact:true}).click()
  await expect(sample.getByText('归档核对',{exact:true})).toBeVisible()
  await sample.getByText('无红头版',{exact:true}).click()
  await expect(sample.getByText('归档核对',{exact:true})).toBeHidden()
  await expect(sample).toContainText('陈小禾')
})

test('归档按真实记录预览并下载选定版本',async({page})=>{
  const login = await page.request.post('/api/v1/auth/login',{data:{loginName:'browser-admin',password:process.env.TEMPLATE_GUI_PASSWORD}})
  expect(login.status()).toBe(200)
  await page.goto('/discipline/archive')
  await page.getByRole('button',{name:'生成文书'}).first().click()
  const drawer=page.getByRole('dialog')
  await expect(drawer.getByLabel('模板正文预览')).toContainText('虚构学生')
  const download=drawer.getByRole('button',{name:'确认并下载 Word'})
  await expect(drawer.getByLabel('发文字号')).toHaveValue('院学发〔2025-2026-2〕1号')
  await expect(download).toBeEnabled()
  const file=page.waitForEvent('download')
  await download.click()
  await (await file).saveAs(test.info().outputPath('归档决定书.docx'))
})

test('模板编辑、归档清单导出、处分文书出文分别鉴权',async({request})=>{
  const login=async(loginName:string)=>{
    const response=await request.post('/api/v1/auth/login',{data:{loginName,password:process.env.TEMPLATE_GUI_PASSWORD}})
    expect(response.status()).toBe(200)
    return {Authorization:'Bearer '+(await response.json()).accessToken}
  }
  const admin=await login('browser-admin')
  const list=await request.post('/api/v1/discipline/archive/search',{headers:admin,data:{status:'APPROVED',page:1,pageSize:1}})
  const id=(await list.json()).items[0].id
  for(const kind of ['edit','export','excel']){
    const headers=await login('doc-'+kind)
    expect((await request.get('/api/v1/discipline/document-templates',{headers})).status()).toBe(kind==='edit'?200:403)
    for(const variant of ['letterhead','plain','both']){
      const output=await request.post('/api/v1/discipline/archive/'+id+'/document',{headers,data:{variant}})
      expect(output.status()).toBe(kind==='export'?200:403)
      if(kind==='export') expect(output.headers()['content-type']).toContain(variant==='both'?'application/zip':'wordprocessingml.document')
    }
    for(const suffix of ['/preview','']){
      const result=await request.post('/api/v1/discipline/archive/'+id+'/document'+suffix,{headers,data:{}})
      expect(result.status()).toBe(kind==='export'?200:403)
    }
  }
  const wrongEdition=await request.post('/api/v1/discipline/archive/'+id+'/document',{headers:admin,data:{templateId:'f418f483-2502-4d81-b766-9595964e9767'}})
  expect(wrongEdition.status()).toBe(404)
})

test('归档批量筛选生成红头与正文两版并下载 ZIP', async ({page}) => {
  const login = await page.request.post('/api/v1/auth/login', {data:{loginName:'browser-admin',password:process.env.TEMPLATE_GUI_PASSWORD}})
  expect(login.status()).toBe(200)
  await page.goto('/discipline/archive')
  await page.getByRole('button',{name:'批量生成 Word'}).click()
  const drawer = page.getByRole('dialog')
  await drawer.getByRole('button',{name:'检查所选事项'}).click()
  await expect(drawer).toContainText('可生成 1 条')
  const file = page.waitForEvent('download')
  await drawer.getByRole('button',{name:'生成 2 份 Word'}).click()
  await (await file).saveAs(test.info().outputPath('批量处分文书.zip'))
})

test('处分归档单条、自选、全量共用学期号段',async({page})=>{
  expect((await page.request.post('/api/v1/auth/login',{data:{loginName:'browser-admin',password:process.env.TEMPLATE_GUI_PASSWORD}})).status()).toBe(200)
  await page.goto('/discipline/archive')
  const row = (i:number) => page.getByRole('row').filter({hasText:'ISSUE-'+i})
  await row(1).getByRole('button',{name:'生成发文字号'}).click()
  await expect(row(1)).toContainText('院学发〔2025-2026-2〕2号')
  await row(2).getByRole('checkbox').check()
  await page.getByRole('button',{name:'批量生成发文字号'}).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByText('已勾选（1 条）').click()
  await dialog.getByRole('button',{name:'生成字号'}).click()
  await expect(row(2)).toContainText('院学发〔2025-2026-2〕3号')
  await expect(row(3)).toContainText('待编号')
  await page.getByRole('button',{name:'批量生成发文字号'}).click()
  await dialog.getByRole('button',{name:'生成字号'}).click()
  await expect(row(3)).toContainText('院学发〔2025-2026-2〕4号')
})
