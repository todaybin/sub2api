<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <AppLayout>
    <section class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('openPlatform.title') }}</h1>
        <router-link class="btn btn-secondary" to="/developer-docs">{{ t('openPlatform.docs') }}</router-link>
      </div>

      <div class="flex flex-wrap gap-2">
        <button v-for="item in tabs" :key="item" type="button"
          :class="['btn', tab === item ? 'btn-primary' : 'btn-secondary']" @click="switchTab(item)">
          {{ t('openPlatform.' + item) }}
        </button>
      </div>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>

      <template v-if="tab === 'applications'">
        <form class="card space-y-4 p-4" @submit.prevent="createApplication">
          <h2 class="font-medium">{{ t(admin ? 'openPlatform.createApp' : 'openPlatform.apply') }}</h2>
          <div class="grid gap-4 sm:grid-cols-2">
            <label v-if="admin">
              <span class="input-label">{{ t('openPlatform.owner') }}</span>
              <input v-model.number="application.owner_id" class="input" type="number" min="1" required />
            </label>
            <label>
              <span class="input-label">{{ t('openPlatform.name') }}</span>
              <input v-model.trim="application.name" class="input" maxlength="100" required />
            </label>
            <label>
              <span class="input-label">{{ t('openPlatform.mode') }}</span>
              <select v-model="application.mode" class="input">
                <option value="shared">{{ t('openPlatform.shared') }}</option>
                <option value="merchant">{{ t('openPlatform.merchant') }}</option>
              </select>
            </label>
            <label>
              <span class="input-label">{{ t('openPlatform.purpose') }}</span>
              <input v-model.trim="application.purpose" class="input" maxlength="500" />
            </label>
          </div>
          <button class="btn btn-primary" :disabled="busy">{{ t('common.save') }}</button>
        </form>

        <DataTable :data="applications" :columns="applicationColumns" :loading="busy">
          <template #cell-mode="{ row }">{{ t('openPlatform.' + row.mode) }}</template>
          <template #cell-status="{ row }">{{ t('openPlatform.status.' + row.status) }}</template>
          <template #cell-actions="{ row }">
            <div class="flex flex-wrap gap-2">
              <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="showApplication(row)">{{ t('openPlatform.details') }}</button>
              <template v-if="admin && row.status === 'pending'">
                <button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="openReview(row, 'active')">{{ t('openPlatform.approve') }}</button>
                <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="openReview(row, 'rejected')">{{ t('openPlatform.reject') }}</button>
              </template>
              <button v-else-if="admin && (row.status === 'active' || row.status === 'disabled')" type="button"
                class="btn btn-secondary btn-sm" :disabled="busy" @click="review(row, row.status === 'active' ? 'disabled' : 'active')">
                {{ t(row.status === 'active' ? 'common.disable' : 'common.enable') }}
              </button>
            </div>
          </template>
        </DataTable>

        <div v-if="selected" class="card space-y-4 p-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="font-semibold">{{ selected.name }} #{{ selected.id }}</h2>
            <span v-if="wallet" class="text-sm">{{ t('openPlatform.available') }} {{ wallet.available }} · {{ t('openPlatform.reserved') }} {{ wallet.reserved }}</span>
          </div>
          <p v-if="selected.review_reason">{{ selected.review_reason }}</p>
          <template v-if="selected.status === 'active'">
            <form v-if="admin" class="flex flex-wrap items-end gap-2" @submit.prevent="saveInferenceKey">
              <label>
                <span class="input-label">{{ t('openPlatform.inferenceKey') }}</span>
                <select v-model.number="inferenceKey" class="input" required>
                  <option :value="0" disabled>{{ t('openPlatform.inferenceKey') }}</option>
                  <option v-for="group in inferenceGroups" :key="group.id" :value="group.id">{{ group.name }} · {{ group.platform }}</option>
                </select>
              </label>
              <button class="btn btn-secondary" :disabled="busy">{{ t('common.save') }}</button>
            </form>
            <form class="flex flex-wrap items-end gap-2" @submit.prevent="issueKey">
              <label class="min-w-40">
                <span class="input-label">{{ t('openPlatform.keyName') }}</span>
                <input v-model.trim="keyName" class="input" maxlength="100" required />
              </label>
              <label v-for="scope in keyScopes" :key="scope" class="flex items-center gap-1 py-2 text-sm">
                <input v-model="scopes" type="checkbox" :value="scope" />
                {{ t('openPlatform.scope.' + scope) }}
              </label>
              <button class="btn btn-primary" :disabled="busy || !scopes.length">{{ t('openPlatform.issueKey') }}</button>
            </form>
            <div v-if="newSecret" class="rounded-lg bg-gray-100 p-3 dark:bg-dark-800">
              <p class="text-sm">{{ t('openPlatform.copyKey') }}</p>
              <input :value="newSecret" class="input mt-2" readonly @focus="selectField" />
            </div>
            <ul v-if="keys.length" class="space-y-1">
              <li v-for="item in keys" :key="item.id" class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 py-2 dark:border-dark-700">
                <span>{{ item.name }} · {{ item.scopes.join(', ') }}</span>
                <button v-if="!item.revoked_at" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="revoke(item.id)">{{ t('openPlatform.revoke') }}</button>
                <span v-else class="text-sm">{{ t('openPlatform.revoked') }}</span>
              </li>
            </ul>
            <button v-if="keys.length === 100" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="nextKeys">{{ t('openPlatform.next') }}</button>
            <button v-if="keysBefore" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="loadKeys(0)">{{ t('openPlatform.previous') }}</button>
            <form v-if="rechargePackages.length && methods.length" class="grid items-end gap-3 sm:grid-cols-3" @submit.prevent="recharge">
              <label>
                <span class="input-label">{{ t('openPlatform.packages') }}</span>
                <select v-model.number="rechargePackage" class="input" required @change="paymentMethod = ''; orderNumber = ''">
                  <option disabled :value="0">{{ t('openPlatform.selectPackage') }}</option>
                  <option v-for="item in rechargePackages" :key="item.id" :value="item.id">{{ item.name }} · {{ item.price }} {{ item.currency }}</option>
                </select>
              </label>
              <label>
                <span class="input-label">{{ t('openPlatform.method') }}</span>
                <select v-model="paymentMethod" class="input" required @change="orderNumber = ''">
                  <option disabled value="">{{ t('openPlatform.selectMethod') }}</option>
                  <option v-for="item in matchingMethods" :key="item.payment_method" :value="item.payment_method">{{ item.payment_method }}</option>
                </select>
              </label>
              <button class="btn btn-primary" :disabled="busy || !rechargePackage || !paymentMethod">{{ t('openPlatform.recharge') }}</button>
            </form>
            <div v-if="rechargePackageOffset || rechargePackages.length === 100" class="flex gap-2">
              <button v-if="rechargePackageOffset" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="loadRechargePackages(rechargePackageOffset - 100)">{{ t('openPlatform.previous') }}</button>
              <button v-if="rechargePackages.length === 100" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="loadRechargePackages(rechargePackageOffset + 100)">{{ t('openPlatform.next') }}</button>
            </div>
            <a v-if="checkoutURL" :href="checkoutURL" class="btn btn-primary" target="_blank" rel="noopener noreferrer">{{ t('openPlatform.openCheckout') }}</a>
            <OpenPlatformVideoRecovery v-if="admin" :key="selected.id" :path="applicationPath()" @changed="refreshWallet" />
            <OpenPlatformApplicationDetails :key="selected.id" :path="applicationPath()" :mode="selected.mode" @changed="refreshWallet" />
          </template>
        </div>
      </template>

      <template v-else-if="tab === 'packages'">
        <form class="card space-y-4 p-4" @submit.prevent="savePackage">
          <h2 class="font-medium">{{ t(packageID ? 'common.edit' : 'openPlatform.createPackage') }}</h2>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <label v-for="field in packageFields" :key="field">
              <span class="input-label">{{ t('openPlatform.' + field) }}</span>
              <input v-model.trim="packageDraft[field]" class="input" required />
            </label>
            <label>
              <span class="input-label">{{ t('openPlatform.sort') }}</span>
              <input v-model.number="packageDraft.sort_order" class="input" type="number" min="0" max="1000000" required />
            </label>
            <label class="flex items-center gap-2">
              <input v-model="packageDraft.enabled" type="checkbox" />
              {{ t('openPlatform.forSale') }}
            </label>
          </div>
          <div class="flex gap-2">
            <button class="btn btn-primary" :disabled="busy">{{ t('common.save') }}</button>
            <button v-if="packageID" type="button" class="btn btn-secondary" @click="editPackage()">{{ t('common.cancel') }}</button>
          </div>
        </form>
        <DataTable :data="packages" :columns="packageColumns" :loading="busy">
          <template #cell-enabled="{ row }">{{ t(row.enabled ? 'openPlatform.forSale' : 'openPlatform.offSale') }}</template>
          <template #cell-actions="{ row }">
            <button type="button" class="btn btn-secondary btn-sm" @click="editPackage(row)">{{ t('common.edit') }}</button>
          </template>
        </DataTable>
      </template>

      <template v-else>
        <form class="flex flex-wrap gap-2" @submit.prevent="load">
          <input v-model.trim="orderFilter" class="input w-auto" :placeholder="t('openPlatform.orderNumber')" />
          <button class="btn btn-secondary" :disabled="busy">{{ t('common.search') }}</button>
        </form>
        <DataTable :data="orders" :columns="orderColumns" :loading="busy">
          <template #cell-actions="{ row }">
            <div class="flex flex-wrap gap-2">
              <button class="btn btn-secondary btn-sm" type="button" :disabled="busy" @click="orderAction(row.order_id, 'verify')">{{ t('openPlatform.verify') }}</button>
              <button v-if="row.status === 'COMPLETED' || row.status === 'REFUND_FAILED'" class="btn btn-secondary btn-sm" type="button" :disabled="busy" @click="refundOrder = row">{{ t('openPlatform.refund') }}</button>
              <button v-if="row.status === 'REFUND_PENDING'" class="btn btn-secondary btn-sm" type="button" :disabled="busy" @click="orderAction(row.order_id, 'refund/query')">{{ t('openPlatform.checkRefund') }}</button>
              <button v-if="row.status === 'PAID' || row.status === 'RECHARGING' || row.status === 'FAILED'" class="btn btn-secondary btn-sm" type="button" :disabled="busy" @click="orderAction(row.order_id, 'retry')">{{ t('openPlatform.retryOrder') }}</button>
            </div>
          </template>
        </DataTable>
      </template>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-secondary" :disabled="busy || !pageHistory.length" @click="previousPage">{{ t('openPlatform.previous') }}</button>
        <button type="button" class="btn btn-secondary" :disabled="busy || !hasNextPage" @click="nextPage">{{ t('openPlatform.next') }}</button>
      </div>
      <BaseDialog :show="!!reviewApplication" :title="t(reviewStatus === 'active' ? 'openPlatform.approve' : 'openPlatform.reject')" @close="reviewApplication = undefined">
        <form id="open-platform-review" class="space-y-4" @submit.prevent="confirmReview">
          <p>{{ reviewApplication?.name }}</p>
          <label>
            <span class="input-label">{{ t('openPlatform.reviewReason') }}</span>
            <textarea v-model="reviewReason" class="input" maxlength="500" :required="reviewStatus === 'rejected'"></textarea>
          </label>
        </form>
        <template #footer>
          <button type="submit" form="open-platform-review" class="btn btn-primary" :disabled="busy">{{ t('common.confirm') }}</button>
        </template>
      </BaseDialog>
      <ConfirmDialog v-if="refundOrder" :show="true" danger :title="t('openPlatform.refund')"
        :message="t('openPlatform.refundConfirm', { number: refundOrder.merchant_order_no })"
        @cancel="refundOrder = undefined" @confirm="confirmRefund" />
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { apiClient } from '@/api/client'
import DataTable from '@/components/common/DataTable.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import OpenPlatformApplicationDetails from '@/components/payment/OpenPlatformApplicationDetails.vue'
import OpenPlatformVideoRecovery from '@/components/payment/OpenPlatformVideoRecovery.vue'

interface Application {
  id: number
  name: string
  purpose: string
  owner_id: number
  mode: 'shared' | 'merchant'
  status: 'pending' | 'active' | 'rejected' | 'disabled'
  review_reason?: string
  inference_group_id?: number
}

interface Package {
  id: number
  name: string
  price: string
  currency: string
  points: string
  sort_order: number
  enabled: boolean
}

interface ApplicationKey {
  id: number
  name: string
  scopes: string[]
  revoked_at?: string
  secret?: string
}

interface RechargeOrder {
  order_id: number
  merchant_order_no: string
  package_name: string
  pay_amount: string
  status: string
  checkout_url?: string
}

const { t } = useI18n()
const route = useRoute()
const admin = computed(() => route.path.startsWith('/admin/'))
const api = computed(() => (admin.value ? '/admin' : '/user') + '/open-platform')
const tabs = computed(() => admin.value ? ['applications', 'packages', 'orders'] : ['applications'])
const tab = ref('applications')
const selected = ref<Application>()
const applications = ref<Application[]>([])
const application = ref({ owner_id: 0, name: '', purpose: '', mode: 'shared' })
const wallet = ref<{ available: string; reserved: string }>()
const packages = ref<Package[]>([])
const keys = ref<ApplicationKey[]>([])
const keysBefore = ref(0)
const rechargePackages = ref<Package[]>([])
const rechargePackageOffset = ref(0)
const methods = ref<{ payment_method: string; currency: string }[]>([])
const orders = ref<RechargeOrder[]>([])
const refundOrder = ref<RechargeOrder>()
const reviewApplication = ref<Application>()
const reviewStatus = ref<Application['status']>('active')
const reviewReason = ref('')
const pageCursor = ref(0)
const pageHistory = ref<number[]>([])
const hasNextPage = computed(() => (tab.value === 'applications' ? applications.value.length : tab.value === 'orders' ? orders.value.length : packages.value.length) === 100)
const packageFields = ['name', 'price', 'currency', 'points'] as const
const makePackage = () => ({ name: '', price: '', currency: 'CNY', points: '', sort_order: 0, enabled: false })
const packageDraft = ref(makePackage())
const packageID = ref(0)
const orderFilter = ref('')
const busy = ref(false)
const error = ref('')
const keyName = ref('')
const inferenceKey = ref(0)
const inferenceGroups = ref<{ id: number; name: string; platform: string }[]>([])
const keyScopes = ['app:read', 'inference', 'recharge', 'merchants:manage', 'points:transfer', 'webhook:manage', 'usage:read']
const scopes = ref(['app:read'])
const newSecret = ref('')
const rechargePackage = ref(0)
const paymentMethod = ref('')
const orderNumber = ref('')
const checkoutURL = ref('')
const matchingMethods = computed(() => methods.value.filter(method => method.currency === rechargePackages.value.find(item => item.id === rechargePackage.value)?.currency))
const columns = (fields: string[]) => fields.map(key => ({ key, label: t('openPlatform.column.' + key) }))
const applicationColumns = computed(() => columns(['id', 'name', 'owner_id', 'mode', 'status', 'actions']))
const packageColumns = computed(() => columns(['id', 'name', 'price', 'currency', 'points', 'sort_order', 'enabled', 'actions']))
const orderColumns = computed(() => columns(['order_id', 'merchant_order_no', 'package_name', 'pay_amount', 'status', 'actions']))

async function perform(action: () => Promise<void>) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    await action()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : t('openPlatform.failed')
  } finally {
    busy.value = false
  }
}

async function loadItems() {
  if (tab.value === 'packages') {
    packages.value = (await apiClient.get<Package[]>(api.value + '/recharge-packages', { params: { offset: pageCursor.value } })).data
  } else if (tab.value === 'orders') {
    orders.value = (await apiClient.get<RechargeOrder[]>(api.value + '/recharge-orders', { params: { merchant_order_no: orderFilter.value, before: pageCursor.value } })).data
  } else {
    applications.value = (await apiClient.get<Application[]>(api.value + '/applications', { params: { before: pageCursor.value } })).data
  }
}

function load() {
  pageCursor.value = 0
  pageHistory.value = []
  return perform(loadItems)
}

function nextPage() {
  return perform(async () => {
    const previous = pageCursor.value
    const last = tab.value === 'applications' ? applications.value.at(-1)?.id : orders.value.at(-1)?.order_id
    pageCursor.value = tab.value === 'packages' ? previous + 100 : last || 0
    try {
      await loadItems()
      pageHistory.value.push(previous)
    } catch (cause) {
      pageCursor.value = previous
      throw cause
    }
  })
}

function previousPage() {
  return perform(async () => {
    const previous = pageCursor.value
    pageCursor.value = pageHistory.value.at(-1) || 0
    try {
      await loadItems()
      pageHistory.value.pop()
    } catch (cause) {
      pageCursor.value = previous
      throw cause
    }
  })
}

function switchTab(value: string) {
  if (busy.value) return
  tab.value = value
  selected.value = undefined
  newSecret.value = ''
  checkoutURL.value = ''
  void load()
}

function createApplication() {
  return perform(async () => {
    await apiClient.post(api.value + '/applications', application.value)
    application.value.name = ''
    application.value.purpose = ''
    await loadItems()
  })
}

function openReview(row: Application, status: Application['status']) {
  reviewApplication.value = row
  reviewStatus.value = status
  reviewReason.value = ''
}

async function confirmReview() {
  if (!reviewApplication.value) return
  await review(reviewApplication.value, reviewStatus.value, reviewReason.value)
  if (!error.value) reviewApplication.value = undefined
}

function review(row: Application, status: Application['status'], reason = '') {
  return perform(async () => {
    await apiClient.patch(api.value + '/applications/' + row.id, { status, reason })
    if (selected.value?.id === row.id) selected.value = undefined
    await loadItems()
  })
}

function selectField(event: FocusEvent) {
  if (event.target instanceof HTMLInputElement) event.target.select()
}

function applicationPath() {
  return api.value + '/applications/' + selected.value?.id
}

function showApplication(row: Application) {
  return perform(async () => {
    selected.value = row
    inferenceKey.value = row.inference_group_id || 0
    inferenceGroups.value = []
    newSecret.value = ''
    checkoutURL.value = ''
    rechargePackage.value = 0
    paymentMethod.value = ''
    orderNumber.value = ''
    keys.value = []
    keysBefore.value = 0
    rechargePackages.value = []
    rechargePackageOffset.value = 0
    wallet.value = undefined
    if (row.status !== 'active') return
    const path = applicationPath()
    const [balance, issued, catalog, channels] = await Promise.all([
      apiClient.get<{ available: string; reserved: string }>(path + '/wallet'),
      apiClient.get<ApplicationKey[]>(path + '/keys'),
      apiClient.get<Package[]>(path + '/recharge-packages'),
      apiClient.get<{ payment_method: string; currency: string }[]>(path + '/payment-methods'),
    ])
    if (admin.value) inferenceGroups.value = (await apiClient.get<{ id: number; name: string; platform: string }[]>(path + '/inference-groups')).data
    wallet.value = balance.data
    keys.value = issued.data
    rechargePackages.value = catalog.data
    methods.value = channels.data
  })
}

function saveInferenceKey() {
  return perform(async () => {
    await apiClient.put(applicationPath() + '/inference-group', { group_id: inferenceKey.value })
    if (selected.value) selected.value.inference_group_id = inferenceKey.value
    await loadItems()
  })
}

function refreshWallet() {
  return perform(async () => {
    wallet.value = (await apiClient.get<{ available: string; reserved: string }>(applicationPath() + '/wallet')).data
  })
}

function loadKeys(before: number) {
  return perform(async () => {
    keys.value = (await apiClient.get<ApplicationKey[]>(applicationPath() + '/keys', { params: { before } })).data
    keysBefore.value = before
  })
}

function nextKeys() {
  return loadKeys(keys.value.at(-1)?.id || 0)
}

function loadRechargePackages(offset: number) {
  return perform(async () => {
    rechargePackages.value = (await apiClient.get<Package[]>(applicationPath() + '/recharge-packages', { params: { offset } })).data
    rechargePackageOffset.value = offset
    rechargePackage.value = 0
    paymentMethod.value = ''
    orderNumber.value = ''
  })
}

function issueKey() {
  return perform(async () => {
    const path = applicationPath() + '/keys'
    const { data } = await apiClient.post<ApplicationKey>(path, { name: keyName.value, scopes: scopes.value })
    newSecret.value = data.secret || ''
    keyName.value = ''
    keysBefore.value = 0
    keys.value = (await apiClient.get<ApplicationKey[]>(path)).data
  })
}

function revoke(id: number) {
  return perform(async () => {
    const path = applicationPath() + '/keys'
    await apiClient.delete(path + '/' + id)
    keys.value = (await apiClient.get<ApplicationKey[]>(path, { params: { before: keysBefore.value } })).data
  })
}

function recharge() {
  return perform(async () => {
    if (!orderNumber.value) orderNumber.value = crypto.randomUUID()
    const { data } = await apiClient.post<RechargeOrder>(applicationPath() + '/recharge-orders', {
      merchant_order_no: orderNumber.value,
      package_id: rechargePackage.value,
      payment_method: paymentMethod.value,
    })
    checkoutURL.value = data.checkout_url || ''
    orderNumber.value = ''
  })
}

function editPackage(item?: Package) {
  packageID.value = item?.id || 0
  packageDraft.value = item ? { name: item.name, price: item.price, currency: item.currency, points: item.points, sort_order: item.sort_order, enabled: item.enabled } : makePackage()
}

function savePackage() {
  return perform(async () => {
    const path = api.value + '/recharge-packages'
    if (packageID.value) {
      await apiClient.patch(path + '/' + packageID.value, packageDraft.value)
    } else {
      await apiClient.post(path, packageDraft.value)
    }
    editPackage()
    await loadItems()
  })
}

function confirmRefund() {
  const order = refundOrder.value
  refundOrder.value = undefined
  if (order) void orderAction(order.order_id, 'refund')
}

function orderAction(id: number, action: string) {
  return perform(async () => {
    const { data } = await apiClient.post<{ warning?: string } | null>(api.value + '/recharge-orders/' + id + '/' + action, {})
    if (data?.warning) error.value = data.warning
    await loadItems()
  })
}

watch(admin, () => switchTab('applications'))
onMounted(load)
</script>
