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
 <section v-if="opened.has('reconciliation')" v-show="activeTab==='reconciliation'"
    id="speech-panel-reconciliation" role="tabpanel" aria-labelledby="speech-tab-reconciliation">
  <TablePageLayout class="!h-auto">
   <template #actions>
    <div class="flex flex-wrap items-center justify-between gap-3">
     <p class="min-w-0 flex-1 text-sm text-gray-500 dark:text-gray-400">{{ t('speech.reconciliationHint') }}</p>
     <button type="button" class="btn btn-secondary" :disabled="reconciliationLoading || reconciliationSaving"
       :aria-label="t('speech.reload')" :title="t('speech.reload')" @click="loadReconciliation()">
      <Icon name="refresh" size="sm" />
     </button>
    </div>
    <p v-if="reconciliationError && pending.length" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">
     {{ t('speech.reconciliationLoadFailed') }}
    </p>
   </template>
   <template #table>
    <DataTable :columns="reconciliationColumns" :data="pending" :loading="reconciliationLoading && !pending.length" row-key="id">
     <template #cell-provider="{ row }">{{ t('speech.' + row.provider, row.provider) }}</template>
     <template #cell-providerRequestId="{ row }"><span class="break-all">{{ row.providerRequestId || '—' }}</span></template>
     <template #cell-quantity="{ row }">{{ row.quantity }} {{ t('speech.' + row.unit) }}</template>
     <template #cell-updatedAt="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
     <template #cell-actions="{ row }">
      <button type="button" class="btn btn-secondary btn-sm" :disabled="reconciliationSaving || reconciliationLoading"
        @click="selectReconciliation(row)">{{ t('speech.review') }}</button>
     </template>
     <template #empty>
      <div v-if="reconciliationError" class="space-y-3 py-8 text-center">
       <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('speech.reconciliationLoadFailed') }}</p>
       <button type="button" class="btn btn-secondary btn-sm" @click="loadReconciliation()">{{ t('speech.reload') }}</button>
      </div>
      <p v-else class="py-8 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('speech.reconciliationEmpty') }}</p>
     </template>
    </DataTable>
   </template>
   <template v-if="reconciliationCursor" #pagination>
    <div class="flex justify-end">
     <button type="button" class="btn btn-secondary" :disabled="reconciliationLoading || reconciliationSaving"
       @click="loadReconciliation(reconciliationCursor)">{{ t('speech.more') }}</button>
    </div>
   </template>
  </TablePageLayout>
  <BaseDialog v-if="review" :show="true" :title="t('speech.reconciliation')" @close="closeReconciliation">
   <form id="speech-reconciliation-form" class="space-y-4" @submit.prevent="reconcile">
    <p class="break-all text-sm text-gray-500 dark:text-gray-400">{{ review.model }} · {{ review.providerRequestId || review.id }}</p>
    <fieldset :disabled="reconciliationSaving" class="space-y-4">
     <label class="block">
      <span class="input-label">{{ t('speech.decision') }}</span>
      <select v-model="decision" class="input">
       <option value="settled">{{ t('speech.confirmConsumption') }}</option>
       <option value="released">{{ t('speech.confirmNoConsumption') }}</option>
      </select>
     </label>
     <label v-if="decision==='settled'" class="block">
      <span class="input-label">{{ t('speech.quantity') }} ({{ t('speech.' + review.unit) }})</span>
      <input v-model.number="quantity" type="number" min="0.00000001" max="100000000" step="0.00000001" class="input" required />
     </label>
     <label class="block">
      <span class="input-label">{{ t('speech.evidence') }}</span>
      <input v-model.trim="evidence" name="evidence" maxlength="200" class="input" required />
     </label>
    </fieldset>
    <p v-if="reviewError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('speech.' + reviewError) }}</p>
   </form>
   <template #footer>
    <button type="button" class="btn btn-secondary" :disabled="reconciliationSaving" @click="closeReconciliation">{{ t('speech.cancel') }}</button>
    <button type="submit" form="speech-reconciliation-form" class="btn btn-primary" :disabled="reconciliationSaving">{{ t('speech.confirmReview') }}</button>
   </template>
  </BaseDialog>
 </section>
</div></AppLayout></template>
<script setup lang="ts">
import {computed,reactive,ref} from 'vue'
import {onBeforeRouteLeave,useRoute} from 'vue-router'
import {useI18n} from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import {formatDateTime} from '@/utils/format'
import {speechAPI,type SpeechReconciliationRow} from '@/api/speech'
import SpeechAccountsPanel from './SpeechAccountsPanel.vue'
import SpeechServicesPanel from './SpeechServicesPanel.vue'
const {t}=useI18n()
const tabs = [{id:'services',label:'services'},{id:'accounts',label:'accounts'},{id:'reconciliation',label:'reconciliationTab'}] as const
type Tab = typeof tabs[number]['id']
const activeTab = ref<Tab>(useRoute().query.tab === 'accounts' ? 'accounts' : 'services')
const accountSaving = ref(false)
const serviceBusy = ref(false)
const opened = reactive(new Set<Tab>(['services']))
const reconciliationColumns = computed(() => [
  { key: 'provider', label: t('speech.provider') },
  { key: 'model', label: t('speech.id') },
  { key: 'providerRequestId', label: t('speech.providerRequest') },
  { key: 'quantity', label: t('speech.quantity') },
  { key: 'updatedAt', label: t('speech.reconciliationUpdatedAt') },
  { key: 'actions', label: t('common.actions') },
])
const pending = ref<SpeechReconciliationRow[]>([])
const reconciliationCursor = ref('')
const reconciliationLoading = ref(false)
const reconciliationSaving = ref(false)
const reconciliationError = ref(false)
const review = ref<SpeechReconciliationRow>()
const reviewError = ref('')
const decision = ref<'settled' | 'released'>('settled')
const quantity = ref<number | string>(0)
const evidence = ref('')
function selectTab(tab: Tab) {
  if (accountSaving.value || serviceBusy.value || reconciliationSaving.value) return
  activeTab.value = tab
  if (opened.has(tab)) return
  opened.add(tab)
  if (tab === 'reconciliation') void loadReconciliation()
}
function handleTabKey(event: KeyboardEvent, tab: Tab) {
  const index = tabs.findIndex(item => item.id === tab)
  const next = {ArrowLeft: (index + tabs.length - 1) % tabs.length, ArrowRight: (index + 1) % tabs.length, Home: 0, End: tabs.length - 1}[event.key]
  if (next === undefined || accountSaving.value || serviceBusy.value || reconciliationSaving.value) return
  event.preventDefault()
  selectTab(tabs[next].id)
  document.getElementById('speech-tab-' + tabs[next].id)?.focus()
}
async function loadReconciliation(cursor = '') {
  if (reconciliationLoading.value) return
  reconciliationLoading.value = true
  reconciliationError.value = false
  try {
    const result = await speechAPI.reconciliation(cursor)
    if (!Array.isArray(result?.items) || typeof result.nextCursor !== 'string') {
      reconciliationError.value = true
      return
    }
    pending.value = cursor ? [...pending.value, ...result.items] : result.items
    reconciliationCursor.value = result.nextCursor
  } catch {
    reconciliationError.value = true
  } finally {
    reconciliationLoading.value = false
  }
}

function selectReconciliation(row: SpeechReconciliationRow) {
  review.value = row
  reviewError.value = ''
  decision.value = 'settled'
  quantity.value = row.quantity
  evidence.value = ''
}

function closeReconciliation() {
  if (!reconciliationSaving.value) review.value = undefined
}

async function reconcile() {
  const row = review.value
  if (!row || reconciliationSaving.value) return
  const units = decision.value === 'released' ? 0 : quantity.value
  if (!evidence.value.trim() || typeof units !== 'number' || !Number.isFinite(units) ||
      (decision.value === 'settled' && (units <= 0 || units > 100000000))) {
    reviewError.value = 'reviewInvalid'
    return
  }
  reconciliationSaving.value = true
  reviewError.value = ''
  try {
    await speechAPI.reconcile(row.id, { decision: decision.value, quantity: units, evidence: evidence.value.trim() })
    review.value = undefined
    pending.value = pending.value.filter(item => item.id !== row.id)
    await loadReconciliation()
  } catch {
    reviewError.value = 'reviewFailed'
  } finally {
    reconciliationSaving.value = false
  }
}
onBeforeRouteLeave(()=>!accountSaving.value&&!serviceBusy.value&&!reconciliationSaving.value)
</script>
