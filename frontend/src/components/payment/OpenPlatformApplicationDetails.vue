<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <section class="space-y-4">
    <div class="flex flex-wrap gap-2">
      <button v-for="item in tabs" :key="item" type="button" :class="['btn', tab === item ? 'btn-primary' : 'btn-secondary']" :disabled="busy" @click="changeTab(item)">
        {{ t('openPlatform.' + item) }}
      </button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <template v-if="tab === 'merchants'">
      <p class="text-sm text-gray-500">{{ t('openPlatform.transferBoundary') }}</p>
      <form class="grid items-end gap-3 sm:grid-cols-3" @submit.prevent="bind">
        <label>
          <span class="input-label">{{ t('openPlatform.directReferral') }}</span>
          <select v-model.number="binding.user_id" class="input" required>
            <option :value="0" disabled>{{ t('openPlatform.directReferral') }}</option>
            <option v-for="item in eligible" :key="item.user_id" :value="item.user_id">{{ item.username }} #{{ item.user_id }}</option>
          </select>
        </label>
        <label>
          <span class="input-label">{{ t('openPlatform.externalUser') }}</span>
          <input v-model="binding.external_user_id" class="input" maxlength="128" required />
        </label>
        <button class="btn btn-primary" :disabled="busy || !binding.user_id">{{ t('openPlatform.bind') }}</button>
      </form>
      <button v-if="eligible.length === 100" class="btn btn-secondary" :disabled="busy" @click="nextReferrals">{{ t('openPlatform.next') }}</button>
      <DataTable :data="merchants" :columns="columns(['id', 'user_id', 'external_user_id', 'enabled', 'actions'])" :loading="busy">
        <template #cell-external_user_id="{ row }"><span class="whitespace-pre-wrap">{{ row.external_user_id }}</span></template>
        <template #cell-enabled="{ row }">{{ t(row.enabled ? 'common.enabled' : 'common.disabled') }}</template>
        <template #cell-actions="{ row }">
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="inspectMerchant(row)">{{ t('openPlatform.wallet') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="toggleMerchant(row)">{{ t(row.enabled ? 'common.disable' : 'common.enable') }}</button>
          </div>
        </template>
      </DataTable>
      <div v-if="merchant" class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
        <p class="whitespace-pre-wrap">{{ merchant.external_user_id }} #{{ merchant.id }}</p>
        <p v-if="merchantWallet">{{ t('openPlatform.available') }} {{ merchantWallet.available }} · {{ t('openPlatform.reserved') }} {{ merchantWallet.reserved }}</p>
        <form class="grid items-end gap-3 sm:grid-cols-4" @submit.prevent="transfer">
          <label><span class="input-label">{{ t('openPlatform.direction') }}</span>
            <select v-model="movement.direction" class="input" @change="movement.number = ''">
              <option value="allocate">{{ t('openPlatform.allocate') }}</option>
              <option value="reclaim">{{ t('openPlatform.reclaim') }}</option>
            </select>
          </label>
          <label><span class="input-label">{{ t('openPlatform.points') }}</span>
            <input v-model="movement.points" class="input" inputmode="decimal" required @input="movement.number = ''" />
          </label>
          <label><span class="input-label">{{ t('openPlatform.transferNumber') }}</span>
            <input v-model="movement.number" class="input" maxlength="128" />
          </label>
          <button class="btn btn-primary" :disabled="busy">{{ t('common.confirm') }}</button>
        </form>
        <DataTable :data="merchantLedger" :columns="ledgerColumns" :loading="busy" />
        <button v-if="merchantLedger.length === 100" class="btn btn-secondary" :disabled="busy" @click="nextMerchantLedger">{{ t('openPlatform.next') }}</button>
      </div>
    </template>
    <template v-else-if="tab === 'usage'">
      <form class="grid items-end gap-3 sm:grid-cols-3" @submit.prevent="searchUsage">
        <label>
          <span class="input-label">{{ t('openPlatform.usageWallet') }}</span>
          <select v-model="usageFilter.wallet_type" class="input" @change="usageFilter.merchant_id = ''">
            <option value="">{{ t('common.all') }}</option>
            <option value="application">{{ t('openPlatform.shared') }}</option>
            <option v-if="mode === 'merchant'" value="merchant">{{ t('openPlatform.merchants') }}</option>
          </select>
        </label>
        <label v-if="usageFilter.wallet_type === 'merchant'">
          <span class="input-label">{{ t('openPlatform.merchantID') }}</span>
          <input v-model="usageFilter.merchant_id" class="input" inputmode="numeric" pattern="[1-9][0-9]*" required />
        </label>
        <label><span class="input-label">{{ t('openPlatform.externalUser') }}</span><input v-model="usageFilter.external_user_id" class="input" maxlength="128" /></label>
        <label><span class="input-label">{{ t('openPlatform.model') }}</span><input v-model="usageFilter.model" class="input" /></label>
        <button class="btn btn-secondary" :disabled="busy">{{ t('common.search') }}</button>
        <label><span class="input-label">{{ t('openPlatform.from') }}</span><input v-model="usageFilter.from" class="input" type="datetime-local" /></label>
        <label><span class="input-label">{{ t('openPlatform.to') }}</span><input v-model="usageFilter.to" class="input" type="datetime-local" /></label>
      </form>
      <p v-if="summary">{{ t('openPlatform.requests') }} {{ summary.requests }} · {{ t('openPlatform.points') }} {{ summary.points }}</p>
      <DataTable :data="usage" :columns="columns(['usage_id', 'external_user_id', 'request_id', 'model', 'points', 'settled_at', 'actions'])" :loading="busy">
        <template #cell-external_user_id="{ row }"><span class="whitespace-pre-wrap">{{ row.external_user_id }}</span></template>
        <template #cell-actions="{ row }"><button type="button" class="btn btn-secondary btn-sm" @click="usageDetail = row">{{ t('openPlatform.details') }}</button></template>
      </DataTable>
      <pre v-if="usageDetail" class="overflow-x-auto rounded-lg bg-gray-100 p-3 text-sm dark:bg-dark-800">{{ JSON.stringify(usageDetail, null, 2) }}</pre>
    </template>
    <template v-else-if="tab === 'webhook'">
      <form class="space-y-3" @submit.prevent="saveWebhook">
        <label><span class="input-label">{{ t('openPlatform.webhookURL') }}</span><input v-model="webhook.url" type="url" class="input" maxlength="2048" :required="webhook.enabled" placeholder="https://" /></label>
        <label class="flex items-center gap-2"><input v-model="webhook.enabled" type="checkbox" />{{ t('openPlatform.enableWebhook') }}</label>
        <p class="text-sm text-gray-500">{{ t('openPlatform.webhookPolicy') }}</p>
        <button class="btn btn-primary" :disabled="busy">{{ t('common.save') }}</button>
      </form>
      <label v-if="webhookSecret"><span class="input-label">{{ t('openPlatform.webhookSecret') }}</span><input :value="webhookSecret" class="input" readonly @focus="selectField" /></label>
      <DataTable :data="deliveries" :columns="columns(['event_id', 'status', 'attempts', 'last_outcome', 'next_attempt_at'])" :loading="busy" />
    </template>
    <template v-else-if="tab === 'orders'">
      <DataTable :data="orders" :columns="columns(['order_id', 'merchant_order_no', 'package_name', 'pay_amount', 'status', 'actions'])" :loading="busy">
        <template #cell-actions="{ row }"><button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="verify(row.order_id)">{{ t('openPlatform.verify') }}</button></template>
      </DataTable>
    </template>
    <DataTable v-else :data="ledger" :columns="ledgerColumns" :loading="busy" />
    <div class="flex flex-wrap gap-2">
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="refresh">{{ t('openPlatform.refresh') }}</button>
      <button v-if="more" type="button" class="btn btn-secondary" :disabled="busy" @click="nextPage">{{ t('openPlatform.next') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import DataTable from '@/components/common/DataTable.vue'

interface Merchant { id: number; user_id: number; external_user_id: string; enabled: boolean }
interface Wallet { available: string; reserved: string }
interface Ledger { id: number; kind: string; amount: string; balance_after: string; reference_id: string }
interface Usage { usage_id: number; external_user_id?: string; model: string; request_id: string; points: string; metadata: Record<string, unknown> }
interface Order { order_id: number; merchant_order_no: string; status: string }
interface Delivery { event_id: number; status: string; attempts: number }
const props = defineProps<{ path: string; mode: 'shared' | 'merchant'; ownerOnly?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const tabs = computed(() => props.ownerOnly ? ['usage', 'webhook'] : props.mode === 'merchant' ? ['merchants', 'usage', 'ledger', 'orders', 'webhook'] : ['usage', 'ledger', 'orders', 'webhook'])
const tab = ref(!props.ownerOnly && props.mode === 'merchant' ? 'merchants' : 'usage')
const busy = ref(false)
const error = ref('')
const merchants = ref<Merchant[]>([])
const eligible = ref<{ user_id: number; username: string }[]>([])
const binding = ref({ user_id: 0, external_user_id: '' })
const merchant = ref<Merchant>()
const merchantWallet = ref<Wallet>()
const merchantLedger = ref<Ledger[]>([])
const movement = ref({ direction: 'allocate', points: '', number: '' })
const ledger = ref<Ledger[]>([])
const usage = ref<Usage[]>([])
const usageDetail = ref<Usage>()
const summary = ref<{ requests: number; points: string }>()
const usageFilter = ref({ wallet_type: '', merchant_id: '', external_user_id: '', model: '', from: '', to: '' })
const orders = ref<Order[]>([])
const deliveries = ref<Delivery[]>([])
const webhook = ref({ url: '', enabled: false })
const webhookSecret = ref('')
const before = ref(0)
const more = computed(() => ({ merchants: merchants.value.length, usage: usage.value.length, ledger: ledger.value.length, orders: orders.value.length, webhook: deliveries.value.length }[tab.value] || 0) === 100)
const columns = (fields: string[]) => fields.map(key => ({ key, label: t('openPlatform.column.' + key) }))
const ledgerColumns = computed(() => columns(['id', 'kind', 'reference_id', 'amount', 'balance_after', 'created_at']))

async function perform(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await action() }
  catch (cause) { error.value = cause instanceof Error ? cause.message : t('openPlatform.failed') }
  finally { busy.value = false }
}
async function get<T>(path: string, params: Record<string, unknown> = {}) {
  return (await apiClient.get<T>(props.path + path, { params })).data
}
function usageParams() {
  return {
    wallet_type: usageFilter.value.wallet_type,
    merchant_id: usageFilter.value.wallet_type === 'merchant' ? usageFilter.value.merchant_id : undefined,
    external_user_id: usageFilter.value.external_user_id,
    model: usageFilter.value.model,
    from: usageFilter.value.from ? new Date(usageFilter.value.from).toISOString() : undefined,
    to: usageFilter.value.to ? new Date(usageFilter.value.to).toISOString() : undefined,
  }
}
async function load() {
  const params = { before: before.value }
  if (tab.value === 'merchants') {
    merchants.value = await get<Merchant[]>('/users', params)
    eligible.value = await get('/eligible-users')
  } else if (tab.value === 'usage') {
    const result = await Promise.all([get<Usage[]>('/usage', { ...params, ...usageParams() }), get<{ requests: number; points: string }>('/usage/summary', usageParams())])
    usage.value = result[0]
    summary.value = result[1]
    usageDetail.value = undefined
  } else if (tab.value === 'ledger') ledger.value = await get('/wallet/ledger', params)
  else if (tab.value === 'orders') orders.value = await get('/recharge-orders', params)
  else {
    webhook.value = await get('/billing-webhook')
    deliveries.value = await get('/billing-webhook/deliveries', params)
  }
}
function refresh() { return perform(load) }
function changeTab(value: string) {
  tab.value = value
  before.value = 0
  webhookSecret.value = ''
  void refresh()
}
function searchUsage() { before.value = 0; return refresh() }
function nextPage() {
  if (tab.value === 'merchants') before.value = merchants.value.at(-1)?.id || 0
  else if (tab.value === 'usage') before.value = usage.value.at(-1)?.usage_id || 0
  else if (tab.value === 'ledger') before.value = ledger.value.at(-1)?.id || 0
  else if (tab.value === 'orders') before.value = orders.value.at(-1)?.order_id || 0
  else before.value = deliveries.value.at(-1)?.event_id || 0
  return refresh()
}
function bind() {
  return perform(async () => {
    await apiClient.post(props.path + '/users', binding.value)
    binding.value = { user_id: 0, external_user_id: '' }
    before.value = 0
    await load()
  })
}
function nextReferrals() {
  return perform(async () => { eligible.value = await get('/eligible-users', { after: eligible.value.at(-1)?.user_id }) })
}
async function loadMerchant() {
  if (!merchant.value) return
  const path = '/users/' + merchant.value.id
  const [balance, entries] = await Promise.all([get<Wallet>(path + '/wallet'), get<Ledger[]>(path + '/ledger')])
  merchantWallet.value = balance
  merchantLedger.value = entries
}
function inspectMerchant(row: Merchant) {
  return perform(async () => {
    merchant.value = row
    movement.value = { direction: 'allocate', points: '', number: '' }
    await loadMerchant()
  })
}
function nextMerchantLedger() {
  return perform(async () => { merchantLedger.value = await get('/users/' + merchant.value?.id + '/ledger', { before: merchantLedger.value.at(-1)?.id }) })
}
function toggleMerchant(row: Merchant) {
  return perform(async () => {
    await apiClient.patch(props.path + '/users/' + row.id, { enabled: !row.enabled })
    await load()
  })
}
function transfer() {
  return perform(async () => {
    if (!movement.value.number) movement.value.number = crypto.randomUUID()
    await apiClient.post(props.path + '/users/' + merchant.value?.id + '/' + movement.value.direction, {
      merchant_transfer_no: movement.value.number, points: movement.value.points,
    })
    movement.value.number = ''
    movement.value.points = ''
    await loadMerchant()
    emit('changed')
  })
}
function verify(id: number) {
  return perform(async () => { await apiClient.post(props.path + '/recharge-orders/' + id + '/verify', {}); await load(); emit('changed') })
}
function saveWebhook() {
  return perform(async () => {
    const { data } = await apiClient.put<{ secret?: string }>(props.path + '/billing-webhook', webhook.value)
    webhookSecret.value = data.secret || ''
    await load()
  })
}
function selectField(event: FocusEvent) { if (event.target instanceof HTMLInputElement) event.target.select() }
onMounted(refresh)
</script>
