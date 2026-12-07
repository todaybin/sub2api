// Copyright (c) 2026 WorkMesh. 保留所有权利。
import {test,expect,vi} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import SpeechModelsView from '../SpeechModelsView.vue'
const {config,save,reconciliation,reconcile,accounts,saveAccount,getAll}=vi.hoisted(()=>({config:vi.fn(),save:vi.fn(),reconciliation:vi.fn(),reconcile:vi.fn(),accounts:vi.fn(),saveAccount:vi.fn(),getAll:vi.fn()}))
vi.mock('@/api/speech',()=>({speechAPI:{config,save,reconciliation,reconcile,accounts,saveAccount}}))
vi.mock('@/api/admin/groups',()=>({getAll}))
vi.mock('vue-router',()=>({onBeforeRouteLeave:vi.fn()}))
vi.mock('@/components/layout/AppLayout.vue',()=>({default:{template:'<slot/>'}}))
vi.mock('vue-i18n',()=>({useI18n:()=>({t:(v:string)=>v})}))
const mountView = () => mount(SpeechModelsView, {global: {stubs: {Teleport: true}}})
const account = {id: 7, name: '火山测试账号', provider: 'volcengine', kinds: ['asr', 'tts'], status: 'active', version: 'v1'}

test('零价必须明确确认，保存时冻结配置，失败后保留输入',async()=>{
 config.mockResolvedValue({items:[{id:'asr',label:'识别',version:'v1',provider:'aliyun',kind:'asr',accountId:1,region:'cn-shanghai',upstreamModel:'',resourceId:'',groups:[1],languages:['zh-CN'],voices:[],usdPerUnit:0,unit:'seconds',enabled:true}],version:'config-v1'})
 reconciliation.mockResolvedValue({items:[],nextCursor:''});accounts.mockResolvedValue({items:[],hasMore:false});getAll.mockResolvedValue([{id:1,name:'points',allow_points_billing:true}])
 let fail!:(reason:unknown)=>void;save.mockImplementation(()=>new Promise((_,reject)=>{fail=reject}))
 const wrapper=mountView()
 const button=(text:string)=>wrapper.findAll('button').find(v=>v.text()===text)!
 try{
  await wrapper.get('#speech-tab-services').trigger('click')
  await flushPromises()
  const panel = wrapper.get('#speech-panel-services')
  const accountPicker = panel.findAll('select')[2]
  expect((accountPicker.element as HTMLSelectElement).value).toBe('1')
  expect(accountPicker.text()).toContain('speech.currentAccount')
  await button('speech.save').trigger('click')
  expect(save).not.toHaveBeenCalled()
  expect(panel.text()).toContain('speech.zeroConfirm')
  await panel.findAll('input[type="checkbox"]').at(-1)!.setValue(true)
  await button('speech.save').trigger('click')
  expect(panel.get('fieldset').attributes()).toHaveProperty('disabled')
  expect(save.mock.calls.at(-1)?.[0][0].accountId).toBe(1)
  fail({message:'SPEECH_CONFIG_CONFLICT'})
  await flushPromises()
  expect(panel.text()).toContain('speech.configConflict')
  expect((panel.findAll('input')[1].element as HTMLInputElement).value).toBe('asr')
  accounts.mockResolvedValue({items:[account],hasMore:false})
  await panel.findAll('select')[0].setValue('volcengine')
  await flushPromises()
  expect(accounts).toHaveBeenLastCalledWith({page:1,provider:'volcengine',kind:'asr',search:'',active:true},expect.any(AbortSignal))
  expect((accountPicker.element as HTMLSelectElement).value).toBe('0')
  expect(accountPicker.text()).toContain(account.name)
 }finally{wrapper.unmount()}
})

test('默认显示语音账号，切换供应商凭据并在新增后刷新列表', async () => {
 accounts.mockResolvedValue({items:[],hasMore:false})
 saveAccount.mockResolvedValueOnce(account)
 const wrapper = mountView()
 try {
  await flushPromises()
  expect(wrapper.get('#speech-tab-accounts').attributes('aria-selected')).toBe('true')
  await wrapper.findAll('button').find(button => button.text() === 'admin.accounts.createAccount')!.trigger('click')
  const form = wrapper.get('#speech-account-form')
  const credentialNames = () => form.findAll('input[type="password"]').map(input => input.attributes('name'))
  expect(credentialNames()).toEqual(['app_key','access_key_id','access_key_secret'])
  await form.get('input[name="app_key"]').setValue('discard-on-switch')
  await form.get('select').setValue('tts')
  expect(credentialNames()).toEqual(['api_key'])
  expect(form.find('input[name="workspace_id"]').exists()).toBe(true)
  await form.get('input[name="api_key"]').setValue('dashscope-test')
  await form.findAll('button').find(button => button.text() === 'speech.volcengine')!.trigger('click')
  expect(form.find('input[name="workspace_id"]').exists()).toBe(false)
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
