// Copyright (c) 2026 WorkMesh. 保留所有权利。
import {test,expect,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import SpeechModelsView from '../SpeechModelsView.vue'
const {config,save,reconciliation,reconcile,accounts,saveAccount,getAll}=vi.hoisted(()=>({config:vi.fn(),save:vi.fn(),reconciliation:vi.fn(),reconcile:vi.fn(),accounts:vi.fn(),saveAccount:vi.fn(),getAll:vi.fn()}))
vi.mock('@/api/speech',()=>({speechAPI:{config,save,reconciliation,reconcile,accounts,saveAccount}}))
vi.mock('@/api/admin/groups',()=>({getAll}))
vi.mock('vue-router',()=>({onBeforeRouteLeave:vi.fn()}))
vi.mock('@/components/layout/AppLayout.vue',()=>({default:{template:'<slot/>'}}))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n',()=>({useI18n:()=>({t:(v:string)=>v})}))
const mountView = () => mount(SpeechModelsView, {global: {stubs: {Teleport: true}}})
const account = {id: 7, name: '火山测试账号', provider: 'volcengine', kinds: ['asr', 'tts'], status: 'active', version: 'v1'}


test('默认列出服务，选择品牌后展示四种能力，冲突时保留草稿', async () => {
  save.mockReset()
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
    const form = wrapper.get('#speech-service-form')
    expect(form.get('select[name="accountId"]').element.value).toBe('1')
    await form.get('input[name="label"]').setValue('新名称')
    expect(form.get('input[name="minimumBillableSeconds"]').element.value).toBe("6")
    await form.trigger('submit')
    expect(save).not.toHaveBeenCalled()
    expect(form.text()).toContain('speech.zeroConfirm')
    await form.get('input[name="confirmedFree"]').setValue(true)
    await form.get('input[name="minimumBillableSeconds"]').setValue("10")
    await form.get('input[name="version"]').setValue("v2")
    save.mockRejectedValueOnce({message:'SPEECH_CONFIG_CONFLICT'})
    await form.trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith([expect.objectContaining({id:'asr',label:'新名称',accountId:1,pointsPerMinute:0,minimumBillableSeconds:10,version:'v2'})], 'config-v1')
    expect(form.text()).toContain('speech.configConflict')
    expect(form.get('input[name="label"]').element.value).toBe('新名称')
    await button('speech.cancel').trigger('click')
    await button('speech.addService').trigger('click')
    const addForm = wrapper.get('#speech-service-form')
    expect(addForm.find('select[name="capability"]').exists()).toBe(false)
    accounts.mockResolvedValue({items:[account],hasMore:false})
    await addForm.get('select[name="provider"]').setValue('volcengine')
    expect(addForm.get('select[name="capability"]').findAll('option').slice(1).map(option => option.attributes('value')))
      .toEqual(['realtime_asr', 'single_asr', 'realtime_tts', 'single_tts'])
    await addForm.get('select[name="capability"]').setValue('realtime_tts')
    await flushPromises()
    expect(accounts).toHaveBeenLastCalledWith({page:1,provider:'volcengine',kind:'tts',search:'',active:true}, expect.any(AbortSignal))
    expect(addForm.get('select[name="accountId"]').text()).toContain(account.name)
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
