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
  <SpeechAccountsPanel @busy="accountSaving=$event"/>
 </section>
 <section v-if="opened.has('services')" v-show="activeTab==='services'" id="speech-panel-services" role="tabpanel" aria-labelledby="speech-tab-services">
  <SpeechServicesPanel @busy="serviceBusy=$event"/>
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
import {reactive,ref} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {useI18n} from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import {speechAPI,type SpeechReconciliationRow} from '@/api/speech'
import SpeechAccountsPanel from './SpeechAccountsPanel.vue'
import SpeechServicesPanel from './SpeechServicesPanel.vue'
const {t}=useI18n()
const tabs = [{id:'services',label:'services'},{id:'accounts',label:'accounts'},{id:'reconciliation',label:'reconciliationTab'}] as const
type Tab = typeof tabs[number]['id']
const activeTab = ref<Tab>('services')
const accountSaving = ref(false)
const serviceBusy = ref(false)
const opened = reactive(new Set<Tab>(['services']))
const pending=ref<SpeechReconciliationRow[]>([]),reconciliationCursor=ref(''),reconciliationLoading=ref(false),reconciliationSaving=ref(false),reconciliationError=ref(''),review=ref<SpeechReconciliationRow>(),decision=ref<'settled'|'released'>('settled'),quantity=ref(0),evidence=ref('')
function selectTab(tab: Tab) {
  if (accountSaving.value || serviceBusy.value) return
  activeTab.value = tab
  if (opened.has(tab)) return
  opened.add(tab)
  if (tab === 'reconciliation') void loadReconciliation(true)
}
function handleTabKey(event: KeyboardEvent, tab: Tab) {
  const index = tabs.findIndex(item => item.id === tab)
  const next = {ArrowLeft: (index + tabs.length - 1) % tabs.length, ArrowRight: (index + 1) % tabs.length, Home: 0, End: tabs.length - 1}[event.key]
  if (next === undefined || accountSaving.value || serviceBusy.value) return
  event.preventDefault()
  selectTab(tabs[next].id)
  document.getElementById('speech-tab-' + tabs[next].id)?.focus()
}
async function loadReconciliation(reset:boolean){if(reconciliationLoading.value)return;reconciliationLoading.value=true;reconciliationError.value='';try{const r=await speechAPI.reconciliation(reset?'':reconciliationCursor.value);pending.value=reset?r.items:[...pending.value,...r.items];reconciliationCursor.value=r.nextCursor}catch{reconciliationError.value=t('speech.loadFailed')}finally{reconciliationLoading.value=false}}
function selectReconciliation(row:SpeechReconciliationRow){review.value=row;decision.value='settled';quantity.value=row.quantity;evidence.value=''}
async function reconcile(){if(!review.value||reconciliationSaving.value)return;const units=decision.value==='released'?0:quantity.value;if(!evidence.value.trim()||!Number.isFinite(units)||decision.value==='settled'&&units<=0){reconciliationError.value=t('speech.reviewInvalid');return}reconciliationSaving.value=true;reconciliationError.value='';try{await speechAPI.reconcile(review.value.id,{decision:decision.value,quantity:units,evidence:evidence.value.trim()});review.value=undefined;await loadReconciliation(true)}catch{reconciliationError.value=t('speech.reviewFailed')}finally{reconciliationSaving.value=false}}
onBeforeRouteLeave(()=>!accountSaving.value&&!serviceBusy.value&&!reconciliationSaving.value)
</script>
