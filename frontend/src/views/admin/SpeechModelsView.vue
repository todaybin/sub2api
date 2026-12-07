<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template><AppLayout><div class="space-y-5">
 <nav role="tablist" :aria-label="t('speech.title')" class="flex flex-wrap gap-1 border-b border-gray-200 dark:border-dark-700">
  <button v-for="tab in tabs" :id="'speech-tab-'+tab.id" :key="tab.id" type="button" role="tab"
    :aria-selected="activeTab===tab.id" :aria-controls="'speech-panel-'+tab.id" :tabindex="activeTab===tab.id ? 0 : -1"
    class="border-b-2 px-4 py-2 text-sm font-medium"
    :class="activeTab===tab.id ? 'border-primary-500 text-primary-700 dark:text-primary-300' : 'border-transparent text-gray-500 dark:text-gray-400'"
    @click="selectTab(tab.id)" @keydown="handleTabKey($event,tab.id)">{{t('speech.'+tab.label)}}</button>
 </nav>
 <section v-show="activeTab==='accounts'" id="speech-panel-accounts" role="tabpanel" aria-labelledby="speech-tab-accounts">
  <SpeechAccountsPanel @busy="accountSaving=$event" @changed="refreshModelAccounts"/>
 </section>
 <section v-show="activeTab==='services'" id="speech-panel-services" role="tabpanel" aria-labelledby="speech-tab-services" class="space-y-4">
 <p class="text-sm text-gray-600 dark:text-gray-400">{{t('speech.hint')}}</p>
 <div v-if="loading" aria-busy="true" class="h-32 animate-pulse rounded bg-gray-100 dark:bg-gray-800"/>
 <p v-if="error" role="alert" class="text-red-600">{{error}}</p>
 <template v-if="!loading">
 <fieldset :disabled="saving" class="space-y-4">
 <form v-if="models.length" class="flex flex-wrap items-end gap-3" @submit.prevent="searchModelAccounts">
  <label class="min-w-0 flex-1">{{t('speech.accountSearch')}}<input v-model.trim="accountSearch" class="input" maxlength="100"/></label>
  <button class="btn btn-secondary shrink-0 whitespace-nowrap" type="submit">{{t('speech.search')}}</button>
 </form>
 <article v-for="(model,index) in models" :key="index" class="grid gap-3 rounded border p-4 md:grid-cols-3">
  <label v-for="field in textFields" :key="field">{{t('speech.'+field)}}<input v-model="model[field]" class="input" :maxlength="100"/></label>
  <label>{{t('speech.provider')}}<select v-model="model.provider" class="input" @change="resetCapability(model)"><option value="aliyun">{{t('speech.aliyun')}}</option><option value="volcengine">{{t('speech.volcengine')}}</option></select></label>
  <label>{{t('speech.kind')}}<select v-model="model.kind" class="input" @change="resetCapability(model)"><option value="asr">{{t('speech.asr')}}</option><option value="tts">{{t('speech.tts')}}</option></select></label>
  <div>
   <label>{{t('speech.accountId')}}
    <select v-model.number="model.accountId" class="input">
     <option :value="0">{{t('speech.selectAccount')}}</option>
     <option v-if="model.accountId && !modelAccounts(model)?.items.some(a=>a.id===model.accountId)" :value="model.accountId">{{knownAccountNames[model.accountId] || t('speech.currentAccount',{id:model.accountId})}}</option>
     <option v-for="account in modelAccounts(model)?.items" :key="account.id" :value="account.id">{{account.name}} · #{{account.id}}</option>
    </select>
   </label>
   <p v-if="modelAccounts(model)?.error" role="alert" class="mt-1 text-sm text-red-600">{{t('speech.accountLoadFailed')}}</p>
   <button v-if="modelAccounts(model)?.hasMore || modelAccounts(model)?.error" class="btn btn-secondary btn-sm mt-2" type="button"
     :disabled="modelAccounts(model)?.loading" @click="loadModelAccounts(model)">{{t(modelAccounts(model)?.error ? 'speech.retry' : 'speech.more')}}</button>
  </div>
  <label>{{t('speech.price')}}<input v-model.number="model.usdPerUnit" type="number" min="0" step="0.00000001" class="input"/> USD / {{model.unit}}</label>
  <label>{{t('speech.groups')}}<select v-model="model.groups" multiple class="input"><option v-for="group in groups" :key="group.id" :value="group.id">{{group.name}} · #{{group.id}}</option></select></label>
  <label v-if="model.kind==='asr'">{{t('speech.languages')}}<select :value="model.languages[0]||''" class="input" @change="model.languages=[($event.target as HTMLSelectElement).value]"><option v-if="model.provider==='volcengine'" value="auto">{{t('speech.autoLanguage')}}</option><template v-else><option value="zh-CN">中文</option><option value="en-US">English</option></template></select></label>
  <label v-if="model.kind==='tts'">{{t('speech.languages')}}<input :value="model.languages.join(',')" class="input" @change="setList(model,'languages',$event)"/></label>
  <label v-if="model.kind==='tts'">{{t('speech.voices')}}<input :value="model.voices.join(',')" class="input" @change="setList(model,'voices',$event)"/></label>
  <label><input v-model="model.enabled" type="checkbox"/> {{t('speech.enabled')}}</label>
  <p v-if="validation?.index===index" role="alert" class="text-red-600 md:col-span-3">{{t('speech.'+validation.key)}}</p>
  <button class="btn btn-secondary" type="button" @click="models.splice(index,1)">{{t('speech.remove')}}</button>
 </article>
 <label v-if="models.some(m=>m.usdPerUnit===0)"><input v-model="zeroConfirmed" type="checkbox"/> {{t('speech.zeroConfirm')}}</label>
 <div class="flex gap-3"><button class="btn btn-secondary" type="button" :disabled="models.length>=100" @click="add">{{t('speech.add')}}</button><button class="btn btn-primary" type="button" @click="save">{{t('speech.save')}}</button><button class="btn btn-secondary" type="button" @click="reload">{{t('speech.reload')}}</button></div>
 </fieldset><p role="status">{{saved?t('speech.saved'):''}}</p>
 </template>
 </section>
 <section v-show="activeTab==='reconciliation'" id="speech-panel-reconciliation" role="tabpanel" aria-labelledby="speech-tab-reconciliation" class="space-y-3"><h2 class="text-lg font-semibold">{{t('speech.reconciliation')}}</h2><p>{{t('speech.reconciliationHint')}}</p>
 <p v-if="reconciliationError" role="alert" class="text-red-600">{{reconciliationError}}</p>
 <button class="btn btn-secondary" :disabled="reconciliationLoading||reconciliationSaving" @click="loadReconciliation(true)">{{t('speech.reload')}}</button>
 <article v-for="row in pending" :key="row.id" class="rounded border p-3"><p>{{row.provider}} · {{row.model}} · {{row.id}}</p><p>{{t('speech.providerRequest')}}: {{row.providerRequestId}}</p><p>{{row.quantity}} {{row.unit}}</p><button class="btn btn-secondary" :disabled="reconciliationSaving" @click="selectReconciliation(row)">{{t('speech.review')}}</button></article>
 <button v-if="reconciliationCursor" class="btn btn-secondary" :disabled="reconciliationLoading||reconciliationSaving" @click="loadReconciliation(false)">{{t('speech.more')}}</button>
 <fieldset v-if="review" :disabled="reconciliationSaving" class="space-y-3 rounded border p-4"><p>{{review.id}}</p><label>{{t('speech.decision')}}<select v-model="decision" class="input"><option value="settled">{{t('speech.confirmConsumption')}}</option><option value="released">{{t('speech.confirmNoConsumption')}}</option></select></label><label v-if="decision==='settled'">{{t('speech.quantity')}}<input v-model.number="quantity" type="number" min="0" step="0.00000001" class="input"/></label><label>{{t('speech.evidence')}}<input v-model="evidence" maxlength="200" class="input"/></label><button class="btn btn-primary" @click="reconcile">{{t('speech.confirmReview')}}</button><button class="btn btn-secondary" @click="review=undefined">{{t('speech.cancel')}}</button></fieldset>
 </section>
</div></AppLayout></template>
<script setup lang="ts">
import {computed,onBeforeUnmount,reactive,ref} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {useI18n} from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import {speechAPI,type SpeechAccount,type SpeechModel,type SpeechReconciliationRow} from '@/api/speech'
import {validateSpeechModels} from '@/api/speech-config'
import {getAll as groupList} from '@/api/admin/groups'
import SpeechAccountsPanel from './SpeechAccountsPanel.vue'
const {t}=useI18n(),models=ref<SpeechModel[]>([]),previous=ref<SpeechModel[]>([]),version=ref(''),loading=ref(true),saving=ref(false),saved=ref(false),error=ref(''),zeroConfirmed=ref(false)
const validation=ref<{index:number;key:string}>(),groups=ref<{id:number;name:string}[]>([]),accountSearch=ref('')
const tabs = [{id:'accounts',label:'accounts'},{id:'services',label:'services'},{id:'reconciliation',label:'reconciliationTab'}] as const
type Tab = typeof tabs[number]['id']
const activeTab = ref<Tab>('accounts')
const accountSaving = ref(false)
const opened = new Set<Tab>(['accounts'])
type AccountOptions = {items: SpeechAccount[]; page: number; hasMore: boolean; loading: boolean; error: boolean}
const options = reactive<Record<string, AccountOptions>>({})
const knownAccountNames = reactive<Record<number, string>>({})
const accountRequests = new Map<string, AbortController>()
let activeSearch = ''
const textFields=['id','label','version','region','upstreamModel','resourceId'] as const
const dirty=computed(()=>JSON.stringify(models.value)!==JSON.stringify(previous.value))
const pending=ref<SpeechReconciliationRow[]>([]),reconciliationCursor=ref(''),reconciliationLoading=ref(false),reconciliationSaving=ref(false),reconciliationError=ref(''),review=ref<SpeechReconciliationRow>(),decision=ref<'settled'|'released'>('settled'),quantity=ref(0),evidence=ref('')
function setList(model:SpeechModel,field:'languages'|'voices',event:Event){model[field]=[...new Set((event.target as HTMLInputElement).value.split(',').map(s=>s.trim()).filter(Boolean))]}
function modelAccounts(model: SpeechModel) {
  return options[model.provider + '/' + model.kind]
}
async function loadModelAccounts(model: SpeechModel) {
  const { provider, kind } = model
  const key = provider + '/' + kind
  if (options[key]?.loading) return
  if (!options[key]) options[key] = {items: [], page: 0, hasMore: false, loading: false, error: false}
  const state = options[key]
  accountRequests.get(key)?.abort()
  const controller = new AbortController()
  accountRequests.set(key, controller)
  state.loading = true
  state.error = false
  try {
    const page = state.page + 1
    const result = await speechAPI.accounts({page, provider, kind, search: activeSearch, active: true}, controller.signal)
    if (controller.signal.aborted) return
    state.items.push(...result.items.filter(account => !state.items.some(item => item.id === account.id)))
    for (const account of result.items) knownAccountNames[account.id] = account.name
    state.page = page
    state.hasMore = result.hasMore
  } catch {
    if (!controller.signal.aborted) state.error = true
  } finally {
    if (accountRequests.get(key) === controller) accountRequests.delete(key)
    state.loading = false
  }
}
function ensureModelAccounts(model: SpeechModel) {
  if (!modelAccounts(model)) void loadModelAccounts(model)
}
function refreshModelAccounts() {
  for (const controller of accountRequests.values()) controller.abort()
  for (const key of Object.keys(options)) delete options[key]
  models.value.forEach(ensureModelAccounts)
}
function searchModelAccounts() {
  activeSearch = accountSearch.value
  refreshModelAccounts()
}
function selectTab(tab: Tab) {
  if (accountSaving.value) return
  activeTab.value = tab
  if (opened.has(tab)) return
  opened.add(tab)
  if (tab === 'services') void load()
  if (tab === 'reconciliation') void loadReconciliation(true)
}
function handleTabKey(event: KeyboardEvent, tab: Tab) {
  const index = tabs.findIndex(item => item.id === tab)
  const next = {ArrowLeft: (index + tabs.length - 1) % tabs.length, ArrowRight: (index + 1) % tabs.length, Home: 0, End: tabs.length - 1}[event.key]
  if (next === undefined || accountSaving.value) return
  event.preventDefault()
  selectTab(tabs[next].id)
  document.getElementById('speech-tab-' + tabs[next].id)?.focus()
}
function resetCapability(m:SpeechModel){m.accountId=0;m.unit=m.kind==='asr'?'seconds':'characters';m.languages=[m.provider==='volcengine'&&m.kind==='asr'?'auto':'zh-CN'];m.region=m.provider==='aliyun'?(m.kind==='asr'?'cn-shanghai':'cn-beijing'):'';m.voices=[];ensureModelAccounts(m)}
async function load(){loading.value=true;error.value='';validation.value=undefined;saved.value=false;try{const [r,g]=await Promise.all([speechAPI.config(),groupList()]);models.value=r.items;previous.value=structuredClone(r.items);version.value=r.version;groups.value=g.filter(v=>v.allow_points_billing);zeroConfirmed.value=false;refreshModelAccounts()}catch{error.value=t('speech.loadFailed')}finally{loading.value=false}}
function reload(){if(!dirty.value||window.confirm(t('speech.unsaved')))void load()}
function add(){const model:SpeechModel={id:'',label:'',version:'',kind:'asr',provider:'aliyun',accountId:0,region:'cn-shanghai',upstreamModel:'',resourceId:'',groups:[],languages:['zh-CN'],voices:[],usdPerUnit:null,unit:'seconds',enabled:false};models.value.push(model);ensureModelAccounts(model)}
async function save(){if(saving.value)return;validation.value=validateSpeechModels(models.value,previous.value);saved.value=false;error.value='';if(validation.value)return;if(models.value.some(m=>m.usdPerUnit===0)&&!zeroConfirmed.value){error.value=t('speech.zeroConfirm');return}
 saving.value=true;try{const snapshot=JSON.parse(JSON.stringify(models.value)) as SpeechModel[];const r=await speechAPI.save(snapshot,version.value);version.value=r.version;previous.value=snapshot;saved.value=true}catch(e){const code=(e as {message?:string}).message;const messages:Record<string,string>={SPEECH_CONFIG_CONFLICT:'configConflict',SPEECH_PRICE_VERSION_REQUIRED:'configVersion',SPEECH_ACCOUNT_INVALID:'configAccount',SPEECH_GROUP_INVALID:'configGroups'};error.value=t('speech.'+(messages[code||'']||'saveFailed'))}finally{saving.value=false}}
async function loadReconciliation(reset:boolean){if(reconciliationLoading.value)return;reconciliationLoading.value=true;reconciliationError.value='';try{const r=await speechAPI.reconciliation(reset?'':reconciliationCursor.value);pending.value=reset?r.items:[...pending.value,...r.items];reconciliationCursor.value=r.nextCursor}catch{reconciliationError.value=t('speech.loadFailed')}finally{reconciliationLoading.value=false}}
function selectReconciliation(row:SpeechReconciliationRow){review.value=row;decision.value='settled';quantity.value=row.quantity;evidence.value=''}
async function reconcile(){if(!review.value||reconciliationSaving.value)return;const units=decision.value==='released'?0:quantity.value;if(!evidence.value.trim()||!Number.isFinite(units)||decision.value==='settled'&&units<=0){reconciliationError.value=t('speech.reviewInvalid');return}reconciliationSaving.value=true;reconciliationError.value='';try{await speechAPI.reconcile(review.value.id,{decision:decision.value,quantity:units,evidence:evidence.value.trim()});review.value=undefined;await loadReconciliation(true)}catch{reconciliationError.value=t('speech.reviewFailed')}finally{reconciliationSaving.value=false}}
onBeforeRouteLeave(()=>!accountSaving.value&&!saving.value&&!reconciliationSaving.value&&(!dirty.value||window.confirm(t('speech.unsaved'))))
onBeforeUnmount(()=>{for(const controller of accountRequests.values())controller.abort()})
</script>
