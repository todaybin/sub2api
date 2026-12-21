// Copyright (c) 2026 WorkMesh. 保留所有权利。
import {beforeEach,test,expect,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import SpeechModelsView from '../SpeechModelsView.vue'
const {config,save,reconciliation,reconcile,accounts,candidates,boundAccounts,saveAccount,getAll}=vi.hoisted(()=>({config:vi.fn(),save:vi.fn(),reconciliation:vi.fn(),reconcile:vi.fn(),accounts:vi.fn(),candidates:vi.fn(),boundAccounts:vi.fn(),saveAccount:vi.fn(),getAll:vi.fn()}))
vi.mock('@/api/speech',()=>({speechAPI:{config,save,reconciliation,reconcile,accounts,candidates,boundAccounts,saveAccount}}))
vi.mock('@/api/admin/groups',()=>({getAll}))
vi.mock('vue-router',()=>({onBeforeRouteLeave:vi.fn(),useRoute:()=>({query:{}}),useRouter:()=>({resolve:()=>({href:'/admin/speech?tab=accounts'})})}))
vi.mock('@/components/layout/AppLayout.vue',()=>({default:{template:'<slot/>'}}))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n',()=>({useI18n:()=>({t:(v:string)=>v})}))
const mountView = () => mount(SpeechModelsView, {global: {stubs: {Teleport: true}}})
const account = {id: 7, name: '火山测试账号', provider: 'volcengine', kinds: ['asr', 'tts'], status: 'active', version: 'v1'}


beforeEach(() => {
  candidates.mockReset().mockResolvedValue({items: [], hasMore: false})
  boundAccounts.mockReset().mockResolvedValue([])
})

async function selectSupplier(wrapper: ReturnType<typeof mountView>, name: string) {
  await wrapper.get('#speech-supplier-picker').trigger('click')
  const selected = wrapper.findAll('[role="option"]').find(option => option.text() === name)
  expect(selected).toBeDefined()
  await selected!.trigger('click')
}

test('默认列出服务，单个弹窗直接显示完整表单，冲突时保留草稿', async () => {
  save.mockReset()
  candidates.mockResolvedValue({items: [account], hasMore: false})
  boundAccounts.mockResolvedValue([{...account, id: 1, name: '原账号', status: 'inactive'}])
  config.mockResolvedValue({items: [{id:'asr',label:'识别',version:'v1',provider:'aliyun',kind:'asr',accountId:1,region:'cn-shanghai',upstreamModel:'',resourceId:'',groups:[1],languages:['zh-CN'],voices:[],usdPerUnit:null,pointsPerMinute:0,unit:'seconds',enabled:true}],version:'config-v1'})
  getAll.mockResolvedValue([{id:1,name:'points',allow_points_billing:true}])
  accounts.mockResolvedValue({items:[],hasMore:false})
  const wrapper = mountView()
  const button = (text: string) => wrapper.findAll('button').find(action => action.text() === text)!
  try {
    await flushPromises()
    expect(wrapper.get('#speech-tab-services').attributes('aria-selected')).toBe('true')
    const panel = wrapper.get('#speech-panel-services')
    expect(panel.get('table').text()).toContain('speech.realtime_asr')
    await button('common.edit').trigger('click')
    await flushPromises()
    const form = wrapper.get('#speech-service-form')
    expect(form.get('[data-testid="speech-bound-account"]').text()).toBe('原账号')
    expect(form.text()).toContain('speech.disabled')
    await form.get('input[name="label"]').setValue('新名称')
    expect(form.get('input[name="minimumBillableSeconds"]').element.value).toBe("6")
    await form.trigger('submit')
    expect(save).not.toHaveBeenCalled()
    expect(wrapper.get('.modal-footer [role="alert"]').text()).toBe('speech.zeroConfirm')
    await form.get('input[name="confirmedFree"]').setValue(true)
    await form.get('input[name="minimumBillableSeconds"]').setValue("10")
    await form.get('input[name="version"]').setValue("v2")
    save.mockRejectedValueOnce({message:'SPEECH_CONFIG_CONFLICT'})
    await form.trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith([expect.objectContaining({id:'asr',label:'新名称',accountId:1,pointsPerMinute:0,minimumBillableSeconds:10,version:'v2'})], 'config-v1')
    expect(wrapper.get('.modal-footer [role="alert"]').text()).toBe('speech.configConflict')
    expect(form.get('input[name="label"]').element.value).toBe('新名称')
    await button('speech.cancel').trigger('click')
    await button('speech.addService').trigger('click')
    expect(panel.find('#speech-service-form:not([role="dialog"] *)').exists()).toBe(false)
    expect(wrapper.findAll('[role="dialog"]')).toHaveLength(1)
    const addForm = wrapper.get('[role="dialog"] #speech-service-form')
    expect(addForm.get<HTMLSelectElement>('select[name="provider"]').element.value).toBe('aliyun')
    expect(addForm.get<HTMLSelectElement>('select[name="capability"]').element.value).toBe('realtime_asr')
    for (const selector of ['input[name="id"]', 'select[name="upstreamModel"]', '#speech-supplier-picker', 'select[name="groups"]', 'input[name="price"]', 'input[name="minimumBillableSeconds"]']) {
      expect(addForm.find(selector).exists()).toBe(true)
    }
    expect(addForm.get('select[name="capability"]').findAll('option').map(option => option.attributes('value')))
      .toEqual(['realtime_asr', 'single_asr', 'realtime_tts', 'single_tts'])
    await addForm.get('select[name="capability"]').setValue('realtime_tts')
    await addForm.get('select[name="provider"]').setValue('volcengine')
    await flushPromises()
    expect(candidates).toHaveBeenLastCalledWith({page:1,provider:'volcengine',kind:'tts',engine:undefined}, expect.any(AbortSignal))
    expect(addForm.find('[data-testid="speech-bound-account"]').exists()).toBe(false)
    await selectSupplier(wrapper, account.name)
    expect(addForm.get('[data-testid="speech-bound-account"]').text()).toBe(account.name)
  } finally { wrapper.unmount() }
})

test('点击保存时显示校验错误，填写完成后使用手动选择并排序的账号新增服务', async () => {
  config.mockResolvedValue({items: [], version: 'empty'})
  getAll.mockResolvedValue([{id: 1, name: 'points', allow_points_billing: true}])
  const primary = {...account, name: '百炼账号一'}
  const backup = {...account, id: 8, name: '百炼账号二'}
  candidates.mockResolvedValueOnce({items: [primary], hasMore: true})
    .mockResolvedValueOnce({items: [backup], hasMore: false})
  save.mockReset().mockResolvedValue({version: 'saved'})
  const wrapper = mount(SpeechModelsView, {attachTo: document.body, global: {stubs: {Teleport: true}}})
  try {
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'speech.addService')!.trigger('click')
    const form = wrapper.get('#speech-service-form')
    const saveButton = wrapper.get('button[form="speech-service-form"]')
    await flushPromises()
    await saveButton.trigger('click')
    expect(wrapper.get('.modal-footer [role="alert"]').text()).toBe('speech.configAccount')
    await selectSupplier(wrapper, primary.name)
    await form.findAll('button').find(button => button.text() === 'speech.more')!.trigger('click')
    await flushPromises()
    await selectSupplier(wrapper, backup.name)
    await form.findAll('button[aria-label="speech.moveAccountUp"]')[1].trigger('click')
    expect(form.findAll('[data-testid="speech-bound-account"]').map(item => item.text())).toEqual([backup.name, primary.name])
    await form.get('input[name="id"]').setValue('new-asr')
    await form.get('input[name="label"]').setValue('新服务')
    await form.get('select[name="groups"]').setValue(['1'])
    const price = form.get<HTMLInputElement>('input[name="price"]')
    const minimum = form.get<HTMLInputElement>('input[name="minimumBillableSeconds"]')
    expect(price.element.value).toBe('1000')
    expect(minimum.element.value).toBe('6')
    await price.setValue('1200')
    await minimum.setValue('10')
    await form.findAll('button').find(button => button.text() === 'speech.applyDefaultPointsRule')!.trigger('click')
    expect(price.element.value).toBe('1000')
    expect(minimum.element.value).toBe('6')
    await saveButton.trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledOnce()
    expect(save).toHaveBeenCalledWith([expect.objectContaining({
      id: 'new-asr', accountId: backup.id, accountIds: [backup.id, primary.id], provider: 'aliyun', engine: 'dashscope', pointsPerMinute: 1000, minimumBillableSeconds: 6,
    })], 'empty')
    expect(wrapper.find('#speech-service-form').exists()).toBe(false)
    expect(wrapper.get('#speech-panel-services').text()).toContain('新服务')
  } finally { wrapper.unmount() }
})

test('切换阿里接入方式后忽略旧结果，无匹配或失败时可重试', async () => {
  config.mockResolvedValue({items: [], version: 'empty'})
  getAll.mockResolvedValue([])
  let resolveOld!: (value: {items: typeof account[]; hasMore: boolean}) => void
  candidates
    .mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve }))
    .mockRejectedValueOnce(new Error('unavailable'))
    .mockResolvedValueOnce({items: [{...account, name: 'NLS 测试账号'}], hasMore: false})
  const wrapper = mountView()
  try {
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'speech.addService')!.trigger('click')
    const form = wrapper.get('#speech-service-form')
    const retry = () => form.findAll('button').find(button => button.text() === 'speech.retry')!
    const oldSignal = candidates.mock.calls[0][1] as AbortSignal
    expect(form.get('#speech-supplier-picker').attributes('disabled')).toBeDefined()
    await form.get('select[name="engine"]').setValue('nls')
    await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    expect(candidates).toHaveBeenLastCalledWith({page: 1, provider: 'aliyun', kind: 'asr', engine: 'nls'}, expect.any(AbortSignal))
    resolveOld({items: [account], hasMore: false})
    await flushPromises()
    expect(form.get('#speech-supplier-picker').attributes('disabled')).toBeDefined()
    expect(form.find('[data-testid="speech-bound-account"]').exists()).toBe(false)
    expect(form.get('[role="alert"]').text()).toBe('speech.accountLoadFailed')
    await retry().trigger('click')
    await flushPromises()
    await selectSupplier(wrapper, 'NLS 测试账号')
    expect(form.get('[data-testid="speech-bound-account"]').text()).toBe('NLS 测试账号')
  } finally { wrapper.unmount() }
})

test('语音服务的分组、状态、平台和能力筛选可组合', async () => {
  const model = {id:'selected',label:'目标服务',version:'v1',provider:'aliyun',kind:'asr',mode:'realtime',accountId:1,groups:[1],enabled:true}
  config.mockResolvedValue({items:[
    model,
    {...model,id:'disabled',label:'停用服务',enabled:false},
    {...model,id:'other-provider',label:'其他平台',provider:'volcengine'},
    {...model,id:'other-kind',label:'其他能力',mode:'single'},
    {...model,id:'other-group',label:'其他分组',groups:[2]},
  ],version:'filters'})
  getAll.mockResolvedValue([{id:1,name:'卓越分组',allow_points_billing:true},{id:2,name:'通用分组',allow_points_billing:true}])
  const wrapper = mountView()
  try {
    await flushPromises()
    const panel = wrapper.get('#speech-panel-services')
    expect(panel.findAll('tbody tr[data-row-id]')).toHaveLength(5)
    for (const [label, option] of [
      ['speech.state','speech.enabled'],
      ['speech.authorizedGroups','卓越分组'],
      ['speech.provider','speech.aliyun'],
      ['speech.kind','speech.realtime_asr'],
    ]) {
      await panel.get('button[aria-label="' + label + '"]').trigger('click')
      await wrapper.findAll('[role="option"]').find(item => item.text() === option)!.trigger('click')
    }
    expect(panel.findAll('tbody tr[data-row-id]').map(row => row.attributes('data-row-id'))).toEqual(['selected'])
  } finally { wrapper.unmount() }
})

test('语音账号页签切换供应商凭据并在新增后刷新列表', async () => {
 accounts.mockResolvedValue({items:[],hasMore:false})
 saveAccount.mockResolvedValueOnce(account)
 const wrapper = mountView()
 try {
  await flushPromises()
  await wrapper.get('#speech-tab-accounts').trigger('click')
  await flushPromises()
  expect(wrapper.get('#speech-tab-accounts').attributes('aria-selected')).toBe('true')
  await wrapper.findAll('button').find(button => button.text() === 'admin.accounts.createAccount')!.trigger('click')
  const form = wrapper.get('#speech-account-form')
  const credentialNames = () => form.findAll('input[type="password"]').map(input => input.attributes('name'))
  expect(credentialNames()).toEqual(['api_key'])
  expect(form.find('input[name="workspace_id"]').exists()).toBe(true)
  await form.get('select[name="engine"]').setValue('nls')
  expect(credentialNames()).toEqual(['app_key','access_key_id','access_key_secret'])
  const credentialLinks = () => form.findAll('a').map(link => link.attributes('href'))
  expect(credentialLinks()).toEqual([
    'https://nls-portal.console.aliyun.com/applist',
    'https://ram.console.aliyun.com/users',
  ])
  await form.get('input[name="app_key"]').setValue('discard-on-switch')
  await form.get('select').setValue('tts')
  expect(credentialNames()).toEqual(['api_key'])
  expect(form.find('input[name="workspace_id"]').exists()).toBe(true)
  expect(credentialLinks()).toEqual([
    'https://bailian.console.aliyun.com/cn-beijing/settings/api-key',
    'https://bailian.console.aliyun.com/settings/workspace',
  ])
  await form.get('input[name="api_key"]').setValue('dashscope-test')
  await form.findAll('button').find(button => button.text() === 'speech.volcengine')!.trigger('click')
  expect(form.find('input[name="workspace_id"]').exists()).toBe(false)
  expect(credentialLinks()).toEqual(['https://console.volcengine.com/speech/new/setting/apikeys?projectName=default'])
  expect((form.get('input[name="api_key"]').element as HTMLInputElement).value).toBe('')
  await form.get('input:not([type])').setValue(account.name)
  await form.get('input[name="api_key"]').setValue('fixture-api-key')
  accounts.mockResolvedValue({items:[account],hasMore:false})
  await form.trigger('submit')
  await flushPromises()
  expect(saveAccount).toHaveBeenLastCalledWith({name:account.name,provider:'volcengine',kind:'asr',api_key:'fixture-api-key'},expect.any(String),undefined)
  expect(wrapper.find('#speech-account-form').exists()).toBe(false)
  expect(wrapper.get('#speech-panel-accounts').text()).toContain(account.name)
 } finally { wrapper.unmount() }
})

test('编辑失败保留输入并使用原幂等键重试，不回填已有密钥', async () => {
 accounts.mockResolvedValue({items:[account],hasMore:false})
 saveAccount.mockRejectedValueOnce({message:'SPEECH_CONFIG_UNAVAILABLE'}).mockResolvedValueOnce(account)
 const wrapper = mountView()
 try {
  await flushPromises()
  await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
  const form = wrapper.get('#speech-account-form')
  expect((form.get('input[name="api_key"]').element as HTMLInputElement).value).toBe('')
  await form.get('input:not([type])').setValue('新名称')
  const payload = {name:'新名称',provider:'volcengine',kind:'asr',expected_version:'v1'}
  await form.trigger('submit')
  await flushPromises()
  expect(form.text()).toContain('speech.accountSaveFailed')
  expect((form.get('input:not([type])').element as HTMLInputElement).value).toBe('新名称')
  expect(saveAccount).toHaveBeenLastCalledWith(payload,expect.any(String),account.id)
  const key = saveAccount.mock.calls.at(-1)?.[1]
  await form.trigger('submit')
  await flushPromises()
  expect(saveAccount).toHaveBeenLastCalledWith(payload,key,account.id)
 } finally { wrapper.unmount() }
})

test('用量核对加载失败后可重试，空列表有独立提示', async () => {
  reconciliation.mockReset().mockRejectedValueOnce(new Error('Service unavailable'))
    .mockResolvedValueOnce({ items: [], nextCursor: '' })
  const wrapper = mountView()
  try {
    await flushPromises()
    expect(reconciliation).not.toHaveBeenCalled()
    await wrapper.get('#speech-tab-reconciliation').trigger('click')
    await flushPromises()
    const panel = wrapper.get('#speech-panel-reconciliation')
    expect(panel.get('[role="alert"]').text()).toBe('speech.reconciliationLoadFailed')
    expect(panel.text()).not.toContain('speech.reconciliationEmpty')
    await panel.findAll('button').find(button => button.text() === 'speech.reload')!.trigger('click')
    await flushPromises()
    expect(reconciliation).toHaveBeenCalledTimes(2)
    expect(panel.get('table').text()).toContain('speech.reconciliationEmpty')
    expect(panel.find('[role="alert"]').exists()).toBe(false)
  } finally { wrapper.unmount() }
})

test('用量核对追加下一页，提交失败保留核对依据，成功后移除记录', async () => {
  const row = {
    id: 'meter-1', sessionId: 'session-1', provider: 'aliyun', model: 'speech-service',
    providerRequestId: 'request-1', quantity: 7, unit: 'seconds', updatedAt: '2026-12-18T00:00:00Z',
  }
  const next = { ...row, id: 'meter-2', providerRequestId: 'request-2' }
  reconciliation.mockReset()
    .mockResolvedValueOnce({ items: [row], nextCursor: row.id })
    .mockResolvedValueOnce({ items: [next], nextCursor: '' })
    .mockResolvedValueOnce({ items: [next], nextCursor: '' })
  reconcile.mockReset().mockRejectedValueOnce(new Error('Conflict')).mockResolvedValueOnce({ saved: true })
  const wrapper = mountView()
  try {
    await wrapper.get('#speech-tab-reconciliation').trigger('click')
    await flushPromises()
    const panel = wrapper.get('#speech-panel-reconciliation')
    expect(panel.get('table').text()).toContain('request-1')
    expect(panel.get('table').text()).toContain('7 speech.seconds')
    await panel.findAll('button').find(button => button.text() === 'speech.more')!.trigger('click')
    await flushPromises()
    expect(reconciliation).toHaveBeenLastCalledWith(row.id)
    expect(panel.get('table').text()).toContain('request-2')
    await panel.findAll('button').find(button => button.text() === 'speech.review')!.trigger('click')
    const form = wrapper.get('#speech-reconciliation-form')
    await form.get('select').setValue('released')
    await form.get('input[name="evidence"]').setValue('bill-reference')
    await form.trigger('submit')
    await flushPromises()
    expect(form.get('[role="alert"]').text()).toBe('speech.reviewFailed')
    expect((form.get('input[name="evidence"]').element as HTMLInputElement).value).toBe('bill-reference')
    await form.trigger('submit')
    await flushPromises()
    expect(reconcile).toHaveBeenLastCalledWith(row.id, { decision: 'released', quantity: 0, evidence: 'bill-reference' })
    expect(wrapper.find('#speech-reconciliation-form').exists()).toBe(false)
    expect(panel.get('table').text()).not.toContain('request-1')
    expect(panel.get('table').text()).toContain('request-2')
  } finally { wrapper.unmount() }
})

test('百炼识别与合成模型可选，四种能力分别设置默认', async () => {
 const model={id:'qwen',label:'Qwen',version:'v1',provider:'aliyun',kind:'asr',engine:'dashscope',mode:'realtime',accountId:1,region:'cn-beijing',upstreamModel:'qwen-audio-3.1-asr-flash-streaming',resourceId:'',groups:[1],languages:['auto'],voices:[],usdPerUnit:null,pointsPerMinute:1000,unit:'seconds',enabled:true}
 config.mockResolvedValue({items:[model,{...model,id:'fun',upstreamModel:'fun-asr-realtime',default:true}],version:'defaults-v1'})
 save.mockReset().mockResolvedValue({version:'defaults-v2'})
 getAll.mockResolvedValue([{id:1,name:'points',allow_points_billing:true}])
 accounts.mockResolvedValue({items:[],hasMore:false})
 const wrapper=mountView()
 try {
  await flushPromises()
  await wrapper.findAll('button').find(button=>button.text()==='speech.setDefault')!.trigger('click')
  await flushPromises()
  expect(save).toHaveBeenLastCalledWith([expect.objectContaining({id:'qwen',default:true}),expect.objectContaining({id:'fun',default:false})],'defaults-v1')
  await wrapper.findAll('button').find(button=>button.text()==='speech.addService')!.trigger('click')
  const form=wrapper.get('#speech-service-form')
  await form.get('select[name="provider"]').setValue('aliyun')
  await form.get('select[name="capability"]').setValue('realtime_asr')
  expect(form.get('select[name="upstreamModel"]').text()).toContain('qwen-audio-3.1-asr-flash-streaming')
  expect(form.get('select[name="upstreamModel"]').text()).toContain('fun-asr-realtime')
  await form.get('select[name="capability"]').setValue('single_tts')
  expect(form.get('select[name="upstreamModel"]').text()).toContain('cosyvoice-v3-flash')
  await form.get('select[name="capability"]').setValue('realtime_tts')
  expect(form.get('select[name="upstreamModel"]').text()).toContain('cosyvoice-v3-flash')
 }finally{wrapper.unmount()}
})
