<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <AppLayout>
    <section class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t(finance ? 'openPlatform.finance' : 'openPlatform.title') }}</h1>
        <a v-if="!admin" class="ml-auto text-sm underline" :href="finance ? '/open-platform' : '/open-platform/finance'">{{ t(finance ? 'openPlatform.title' : 'openPlatform.finance') }}</a>
        <a class="btn btn-secondary" href="/developer-docs/">{{ t('openPlatform.docs') }}</a>
      </div>

      <div class="flex flex-wrap gap-2">
        <button v-for="item in tabs" :key="item" type="button"
          :class="['btn', tab === item ? 'btn-primary' : 'btn-secondary']" @click="switchTab(item)">
          {{ t('openPlatform.' + item) }}
        </button>
      </div>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>

      <template v-if="tab === 'applications'">
        <div class="flex justify-end">
          <button type="button" class="btn btn-primary" :disabled="busy" v-if="!finance" @click="openApplicationDialog">
            {{ t(admin ? 'openPlatform.createApp' : 'openPlatform.apply') }}
          </button>
        </div>
        <div v-if="applicationRefreshError" class="flex flex-wrap items-center gap-3">
          <p role="alert" class="text-sm text-red-600 dark:text-red-400">
            {{ t(admin ? 'openPlatform.creationRefreshFailed' : 'openPlatform.applicationRefreshFailed') }}
          </p>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy"
            @click="perform(refreshApplicationsAfterCreate)">{{ t('openPlatform.refresh') }}</button>
        </div>

        <form v-if="admin" class="flex flex-wrap items-center gap-2" @submit.prevent="applyFilter">
          <input v-model.trim="ownerInput" class="input max-w-48" pattern="[1-9][0-9]*" inputmode="numeric" placeholder="所属用户编号" aria-label="所属用户编号" />
          <input v-model.trim="appInput" class="input max-w-48" pattern="[1-9][0-9]*" inputmode="numeric" placeholder="应用编号" aria-label="应用编号" />
          <button class="btn btn-secondary" :disabled="busy">查询</button>
          <button class="btn btn-secondary" type="button" :disabled="busy" @click="ownerInput='';appInput='';applyFilter()">重置</button>
        </form>
        <DataTable :data="applications" :columns="applicationColumns" :loading="busy">
          <template #cell-owner_id="{ row }"><a class="text-primary-600 underline" :href="'/admin/users?user_id='+row.owner_id">#{{ row.owner_id }}</a></template>
          <template #cell-mode="{ row }">{{ t('openPlatform.' + row.mode) }}</template>
          <template #cell-status="{ row }">{{ t('openPlatform.status.' + row.status) }}</template>
          <template #cell-actions="{ row }">
            <div class="flex flex-wrap gap-2">
              <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="showApplication(row)">{{ t('openPlatform.details') }}</button>
              <button v-if="!admin && row.status === 'pending'" class="btn btn-primary btn-sm" :disabled="busy" @click="activate(row)">{{ t('openPlatform.activate') }}</button>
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
            <span v-if="(admin || finance) && wallet" class="text-sm">{{ t('openPlatform.available') }} {{ wallet.available }} · {{ t('openPlatform.reserved') }} {{ wallet.reserved }}</span>
          </div>
          <p v-if="selected.review_reason">{{ selected.review_reason }}</p>
          <div v-if="(admin || finance) && selected.has_application_wallet !== false" class="flex gap-2">
            <button type="button" :class="['btn', !showPayment ? 'btn-primary' : 'btn-secondary']" :disabled="busy" @click="showPayment = false">{{ t('openPlatform.details') }}</button>
            <button type="button" :class="['btn', showPayment ? 'btn-primary' : 'btn-secondary']" :disabled="busy" @click="openPaymentInfo">{{ t('openPlatform.paymentInfo') }}</button>
          </div>
          <template v-if="selected.status === 'active' && !showPayment && !finance">
            <form v-if="!admin" class="space-y-3" @submit.prevent="saveApplication">
              <label>{{ t('openPlatform.applicationName') }}<input v-model.trim="editedName" class="input" required maxlength="100"/></label>
              <fieldset class="flex flex-wrap gap-3">
                <legend class="input-label">{{ t('openPlatform.permissions') }}</legend>
                <label v-for="scope in keyScopes" :key="scope"><input v-model="editedPermissions" type="checkbox" :value="scope"/> {{ t('openPlatform.scope.' + scope) }}</label>
              </fieldset>
              <button :disabled="busy" class="btn btn-secondary btn-sm">{{ t('common.save') }}</button>
            </form>
            <p class="break-all text-sm">API Base URL · {{ modelBase }} · <a class="underline" href="/developer-docs/inference">{{ t('openPlatform.docs') }}</a></p>
            <p v-if="selected.smart_routing">{{ t('openPlatform.smart') }}</p>
            <p v-else-if="!inferenceGroups.length">{{ t('openPlatform.noGroup') }}</p>
            <form v-else class="flex flex-wrap items-end gap-2" @submit.prevent="saveInferenceKey">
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
                <div class="min-w-0 flex-1">
                  <strong>{{ item.name }}</strong>
                  <span v-if="item.runtime_store" class="ml-2 text-xs">{{ t('openPlatform.store') }} #{{ item.runtime_store.split(':').pop() }}</span>
                  <code class="mx-2 break-all">{{ revealed?.id === item.id ? revealed.secret : item.masked_key || t('openPlatform.legacyKey') }}</code>
                  <p class="my-2 flex flex-wrap gap-3 text-xs">
                    <span>{{ selected.smart_routing ? t('openPlatform.smart') : t('openPlatform.inferenceKey') + ' #' + (selected.inference_group_id ?? '—') }}</span>
                    <span>{{ t('openPlatform.concurrent') }} {{ item.current_concurrency ?? '—' }}</span>
                    <span>{{ t('openPlatform.created') }} {{ item.created_at ? new Date(item.created_at).toLocaleString() : '—' }}</span>
                  </p>
                  <p class="text-xs">{{ item.scopes.map(scope => t('openPlatform.scope.' + scope)).join(' · ') }}</p>
                </div>
                <template v-if="!admin && !item.revoked_at">
                  <template v-if="item.can_reveal">
                    <button class="btn btn-secondary btn-sm" :disabled="busy" @click="revealKey(item.id, false)">{{ t(revealed?.id === item.id ? 'openPlatform.hideKey' : 'openPlatform.showKey') }}</button>
                    <button class="btn btn-secondary btn-sm" :disabled="busy" @click="revealKey(item.id, true)">{{ t('openPlatform.copySecret') }}</button>
                  </template>
                  <button v-if="item.scopes.includes('inference') && selected.permissions?.includes('inference')" class="btn btn-secondary btn-sm" :disabled="busy || (!selected.smart_routing && !selected.inference_group_id)" @click="listModels(item.id)">{{ t('openPlatform.models') }}</button>
                </template>
                <button v-if="!item.revoked_at" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="revoke(item.id)">{{ t('openPlatform.deleteKey') }}</button>
                <span v-else class="text-sm">{{ t('openPlatform.revoked') }}</span>
              </li>
            </ul>
            <p v-if="copied" role="status">{{ t('openPlatform.copied') }}</p>
            <div v-if="models" class="space-y-2">
              <h3>{{ t('openPlatform.models') }} · {{ models.length }}</h3>
              <p v-if="!models.length">{{ t('openPlatform.noGroup') }}</p>
              <div v-for="model in models" :key="model" class="flex flex-wrap items-center gap-2">
                <code>{{ model }}</code>
                <button class="btn btn-secondary btn-sm" @click="copyText(model)">{{ t('openPlatform.copyModel') }}</button>
                <button class="btn btn-secondary btn-sm" @click="copyText(example(model))">{{ t('openPlatform.copy') }}</button>
                <a href="/developer-docs/inference" class="underline">{{ t('openPlatform.docs') }}</a>
              </div>
            </div>
            <button v-if="keys.length === 100" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="nextKeys">{{ t('openPlatform.next') }}</button>
            <button v-if="keysBefore" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="loadKeys(0)">{{ t('openPlatform.previous') }}</button>
          </template>
          <section v-if="showPayment" class="space-y-4">
            <p v-if="selected.status !== 'active'">{{ t('openPlatform.status.' + selected.status) }}</p>
            <template v-else>
              <h3 class="font-medium">{{ t('openPlatform.packages') }}</h3>
              <p v-if="!rechargePackages.length">{{ t('openPlatform.noPackages') }}</p>
              <DataTable v-else :data="rechargePackages" :columns="columns(['id', 'name', 'price', 'points', 'actions'])" :loading="busy">
                <template #cell-price="{ row }">{{ row.price }} CNY</template>
                <template #cell-actions="{ row }">
                  <button type="button" class="btn btn-secondary btn-sm" @click="copyText(String(row.id))">{{ t('openPlatform.copyID') }}</button>
                </template>
              </DataTable>
              <h3 class="font-medium">{{ t('openPlatform.method') }}</h3>
              <p v-if="!methods.length">{{ t(rechargePackage ? 'openPlatform.noPackageMethods' : 'openPlatform.noMethods') }}</p>
              <p v-else>{{ methods.map(item => item.payment_method).join(' · ') }}</p>
              <form v-if="rechargePackages.length" class="grid items-end gap-3 sm:grid-cols-3" @submit.prevent="recharge">
                <label>
                  <span class="input-label">{{ t('openPlatform.packages') }}</span>
                  <select v-model.number="rechargePackage" class="input" :disabled="busy" required @change="selectRechargePackage">
                    <option disabled :value="0">{{ t('openPlatform.selectPackage') }}</option>
                    <option v-for="item in rechargePackages" :key="item.id" :value="item.id">{{ item.name }} · {{ item.price }} {{ item.currency }}</option>
                  </select>
                </label>
                <label>
                  <span class="input-label">{{ t('openPlatform.method') }}</span>
                  <select v-model="paymentMethod" class="input" :disabled="busy" required @change="orderNumber = ''">
                    <option disabled value="">{{ t('openPlatform.selectMethod') }}</option>
                    <option v-for="item in methods" :key="item.payment_method" :value="item.payment_method">{{ item.payment_method }}</option>
                  </select>
                </label>
                <button class="btn btn-primary" :disabled="busy || !rechargePackage || !paymentMethod || !methods.length">{{ t('openPlatform.recharge') }}</button>
              </form>
              <div v-if="rechargePackageOffset || rechargePackages.length === 100" class="flex gap-2">
                <button v-if="rechargePackageOffset" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="loadRechargePackages(rechargePackageOffset - 100)">{{ t('openPlatform.previous') }}</button>
                <button v-if="rechargePackages.length === 100" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="loadRechargePackages(rechargePackageOffset + 100)">{{ t('openPlatform.next') }}</button>
              </div>
              <a v-if="checkoutURL" :href="checkoutURL" class="btn btn-primary" target="_blank" rel="noopener noreferrer">{{ t('openPlatform.openCheckout') }}</a>
            </template>
            <h3 class="font-medium">{{ t('openPlatform.paymentAPI') }}</h3>
            <p>{{ t('openPlatform.paymentAPIScope') }}</p>
            <code class="break-all">{{ paymentBaseURL }}</code>
            <div v-for="entry in paymentEndpoints" :key="entry[0]" class="flex flex-wrap items-center justify-between gap-2">
              <span><code>{{ entry[0] }}</code> · {{ t('openPlatform.' + entry[1]) }}</span>
            </div>
            <pre class="overflow-x-auto rounded-lg bg-gray-100 p-3 text-sm dark:bg-dark-800">{{ paymentExample }}</pre>
            <button type="button" class="btn btn-secondary btn-sm" @click="copyText(paymentExample)">{{ t('openPlatform.copy') }}</button>
            <span v-if="copied" role="status" class="ml-2">{{ t('openPlatform.copied') }}</span>
            <details class="space-y-2">
              <summary class="cursor-pointer font-medium">{{ t('openPlatform.paymentResponseExample') }}</summary>
              <pre class="overflow-x-auto rounded-lg bg-gray-100 p-3 text-sm dark:bg-dark-800">{{ paymentResponse }}</pre>
            </details>
            <a class="btn btn-secondary btn-sm" href="/developer-docs/payment">{{ t('openPlatform.docs') }}</a>
          </section>
          <template v-else-if="(finance || admin) && selected.status === 'active'">
            <OpenPlatformVideoRecovery v-if="admin" :key="selected.id" :path="applicationPath()" @changed="refreshWallet" />
            <OpenPlatformApplicationDetails :key="selected.id" :path="applicationPath()" :mode="selected.mode" :owner-only="selected.has_application_wallet === false" @changed="refreshWallet" />
          </template>
        </div>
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
      <BaseDialog :show="applicationDialogOpen" :title="t(admin ? 'openPlatform.createApp' : 'openPlatform.apply')"
        :close-on-escape="!creatingApplication" :show-close-button="!creatingApplication" @close="closeApplicationDialog">
        <form id="open-platform-create" novalidate @submit.prevent="createApplication">
          <fieldset class="grid gap-4 sm:grid-cols-2" :disabled="creatingApplication">
            <label v-if="admin">
              <span class="input-label">{{ t('openPlatform.owner') }}</span>
              <input v-model.number="application.owner_id" name="owner_id" class="input" type="number" min="1" step="1" required />
            </label>
            <label :class="{ 'sm:col-span-2': !admin }">
              <span class="input-label">{{ t('openPlatform.applicationName') }}</span>
              <input v-model.trim="application.name" name="name" class="input" required />
            </label>
            <label v-if="admin" class="sm:col-span-2">
              <span class="input-label">{{ t('openPlatform.mode') }}</span>
              <select v-model="application.mode" class="input" aria-describedby="open-platform-create-mode-hint">
                <option value="shared">{{ t('openPlatform.shared') }}</option>
                <option value="merchant">{{ t('openPlatform.merchant') }}</option>
              </select>
              <span id="open-platform-create-mode-hint" class="input-hint">
                {{ t(application.mode === 'shared' ? 'openPlatform.sharedModeHint' : 'openPlatform.merchantModeHint') }}
              </span>
            </label>
            <label class="sm:col-span-2">
              <span class="input-label">{{ t('openPlatform.purpose') }}</span>
              <textarea v-model.trim="application.purpose" name="purpose" class="input" rows="3"></textarea>
            </label>
            <fieldset class="flex flex-wrap gap-3">
              <legend>{{ t('openPlatform.permissions') }}</legend>
              <label v-for="scope in keyScopes" :key="scope"><input type="checkbox" v-model="createPermissions" :value="scope"/> {{ t('openPlatform.scope.' + scope) }}</label>
            </fieldset>
          </fieldset>
          <p v-if="applicationError" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ applicationError }}</p>
        </form>
        <template #footer>
          <button type="button" class="btn btn-secondary" :disabled="creatingApplication" @click="closeApplicationDialog">
            {{ t('common.cancel') }}
          </button>
          <button type="submit" form="open-platform-create" class="btn btn-primary" :disabled="creatingApplication || busy">
            {{ t(creatingApplication ? 'openPlatform.submittingApplication' : admin ? 'openPlatform.createApp' : 'openPlatform.submitApplication') }}
          </button>
        </template>
      </BaseDialog>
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
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { apiClient } from '@/api/client'
import { buildApiUrl } from '@/api/url'
import DataTable from '@/components/common/DataTable.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import OpenPlatformApplicationDetails from '@/components/payment/OpenPlatformApplicationDetails.vue'
import OpenPlatformVideoRecovery from '@/components/payment/OpenPlatformVideoRecovery.vue'

interface Application {
  has_application_wallet?: boolean
  smart_routing?: boolean
  created_at?: string
  permissions: string[]
  version: number
  masked_key?: string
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
  created_at?: string
  current_concurrency?: number | null
  runtime_store?: string
  masked_key?: string
  can_reveal?: boolean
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
const finance = computed(() => route.path === '/open-platform/finance')
const api = computed(() => (admin.value ? '/admin' : '/user') + '/open-platform')
const tabs = computed(() => admin.value ? ['applications', 'orders'] : ['applications'])
const tab = ref('applications')
const selected = ref<Application>()
const applications = ref<Application[]>([])
const ownerInput = ref(typeof route.query?.owner_id === 'string' ? route.query.owner_id : '')
const appInput = ref(typeof route.query?.app_id === 'string' ? route.query.app_id : '')
const filter = ref({owner_id: ownerInput.value || undefined, app_id: appInput.value || undefined})
function applyFilter() {
  selected.value = undefined
  applications.value = []
  filter.value = {owner_id: ownerInput.value || undefined, app_id: appInput.value || undefined}
  return load()
}
const makeApplication = () => ({ owner_id: undefined as number | undefined, name: '', purpose: '', mode: 'shared' as Application['mode'] })
const application = ref(makeApplication())
const applicationDialogOpen = ref(false)
const creatingApplication = ref(false)
const applicationError = ref('')
const applicationRefreshError = ref(false)
const wallet = ref<{ available: string; reserved: string }>()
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
const hasNextPage = computed(() => (tab.value === 'applications' ? applications.value.length : orders.value.length) === 100)
const orderFilter = ref('')
const busy = ref(false)
const error = ref('')
const keyName = ref('')
const inferenceKey = ref(0)
const inferenceGroups = ref<{ id: number; name: string; platform: string }[]>([])
const keyScopes = ['app:read', 'inference', 'recharge', 'merchants:manage', 'points:transfer', 'webhook:manage', 'usage:read']
const scopes = ref([...keyScopes])
const createPermissions = ref([...keyScopes])
const editedPermissions = ref<string[]>([])
const editedName = ref('')
const models = ref<string[]>()
const modelBase = new URL('/v1', window.location.origin).href
const revealed = ref<{id: number; secret: string}>()
let createRequest = ''
let createBody = ''
function example(model: string) {
  const body = JSON.stringify({ model, messages: [{ role: 'user', content: 'Hello' }] })
  const external = selected.value?.mode === 'merchant' && !selected.value.smart_routing ? ' -H "X-External-User-Id: $EXTERNAL_USER_ID"' : ''
  return `curl "${modelBase}/chat/completions" -H "Authorization: Bearer $APP_KEY"${external} -H "Content-Type: application/json" -d '${body.replace(/'/g, "\\u0027")}'`
}
function activate(row: Application) {
  return perform(async () => {
    await apiClient.post(api.value + '/applications/' + row.id + '/activate')
    await loadItems()
  })
}
function saveApplication() {
  return perform(async () => {
    if (!selected.value) return
    const { data } = await apiClient.patch<Application>(applicationPath(), { name: editedName.value, permissions: editedPermissions.value, version: selected.value.version })
    selected.value = data
    models.value = undefined
    await loadItems()
  })
}
function revealKey(id: number, copy: boolean) {
  return perform(async () => {
    if (!copy && revealed.value?.id === id) { revealed.value = undefined; return }
    const app = selected.value?.id
    const { data } = await apiClient.post<{secret:string}>(applicationPath() + '/keys/' + id + '/reveal')
    if (app !== selected.value?.id) return
    if (copy) {
      await navigator.clipboard.writeText(data.secret)
      copied.value = true
    } else revealed.value = { id, secret: data.secret }
  })
}
function listModels(id: number) {
  return perform(async () => {
    models.value = undefined
    models.value = (await apiClient.get<string[]>(applicationPath() + '/keys/' + id + '/models')).data
  })
}
const newSecret = ref('')
const rechargePackage = ref(0)
const paymentMethod = ref('')
const orderNumber = ref('')
const checkoutURL = ref('')
const showPayment = ref(false)
const copied = ref(false)
const paymentBaseURL = new URL(buildApiUrl('/open-platform'), window.location.origin).href
const paymentEndpoints = [
  ['GET /recharge-packages', 'packages'],
  ['GET /payment-methods?package_id=12', 'method'],
  ['POST /recharge-orders', 'createOrder'],
  ['POST /public/checkout/resolve', 'checkout'],
  ['GET /recharge-orders/{order_id}', 'verify'],
  ['POST /recharge-orders/{order_id}/verify', 'verifyChannel'],
]
const paymentResponse = JSON.stringify({
  code: 0, message: 'success', data: {
    order_id: 101, status: 'PENDING', pay_amount: '10.00', currency: 'CNY', points: '1000',
    checkout_url: '/open-platform/checkout?ticket=<ORDER_TICKET>',
  },
}, null, 2)
const paymentExample = computed(() => [
  'curl -X POST "' + paymentBaseURL + '/recharge-orders"',
  '-H "Authorization: Bearer <APP_KEY>"',
  '-H "Content-Type: application/json"',
  "-d '" + JSON.stringify({
    merchant_order_no: 'shop-001',
    package_id: rechargePackage.value || 12,
    payment_method: paymentMethod.value || methods.value[0]?.payment_method || '<PAYMENT_METHOD>',
    external_user_id: 'customer-001',
  }) + "'",
].join(' ' + String.fromCharCode(92) + '\n  '))

async function copyText(value: string) {
  await perform(async () => {
    await navigator.clipboard.writeText(value)
    copied.value = true
  })
}
const columns = (fields: string[]) => fields.map(key => ({ key, label: t('openPlatform.column.' + key) }))
const applicationColumns = computed(() => columns(['id', 'name', 'masked_key', ...(admin.value ? ['owner_id','mode'] : ['created_at']), 'status', 'actions']))
const orderColumns = computed(() => columns(['order_id', 'merchant_order_no', 'package_name', 'pay_amount', 'status', 'actions']))

async function perform(action: () => Promise<void>) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    await action()
  } catch (cause) {
    const message = (cause as { message?: unknown } | null)?.message
    error.value = typeof message === 'string' && message ? message : t('openPlatform.failed')
  } finally {
    busy.value = false
  }
}

async function loadItems(cursor = pageCursor.value) {
  if (tab.value === 'orders') {
    orders.value = (await apiClient.get<RechargeOrder[]>(api.value + '/recharge-orders', { params: { merchant_order_no: orderFilter.value, before: pageCursor.value } })).data
  } else {
    applications.value = (await apiClient.get<Application[]>(api.value + '/applications', { params: { before: cursor, ...(admin.value ? filter.value : {}) } })).data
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
    pageCursor.value = last || 0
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
  applicationRefreshError.value = false
  selected.value = undefined
  newSecret.value = ''
  checkoutURL.value = ''
  void load()
}

function openApplicationDialog() {
  application.value = makeApplication()
  applicationError.value = ''
  applicationDialogOpen.value = true
  createPermissions.value = [...keyScopes]
  createBody = ""
}

function closeApplicationDialog() {
  if (creatingApplication.value) return
  applicationDialogOpen.value = false
  application.value = makeApplication()
  applicationError.value = ''
}

async function refreshApplicationsAfterCreate() {
  try {
    await loadItems(0)
    pageCursor.value = 0
    pageHistory.value = []
    applicationRefreshError.value = false
  } catch {
    applicationRefreshError.value = true
  }
}

function createApplication(event: SubmitEvent) {
  if (busy.value || creatingApplication.value || !applicationDialogOpen.value) return
  const form = event.currentTarget as HTMLFormElement
  const { owner_id, mode } = application.value
  const name = application.value.name.trim()
  const purpose = application.value.purpose.trim()
  const invalid = (field: string, translation: string) => {
    applicationError.value = t('openPlatform.' + translation)
    const input = form.elements.namedItem(field)
    if (input instanceof HTMLElement) input.focus()
  }
  if (admin.value && (typeof owner_id !== 'number' || !Number.isSafeInteger(owner_id) || owner_id <= 0)) {
    return invalid('owner_id', 'invalidApplicationOwner')
  }
  if (!name || Array.from(name).length > 100) return invalid('name', 'invalidApplicationName')
  if (Array.from(purpose).length > 500) return invalid('purpose', 'invalidApplicationPurpose')

  const payload = admin.value ? { owner_id, name, purpose, mode } : { name, purpose }
  applicationError.value = ''
  return perform(async () => {
    creatingApplication.value = true
    try {
      const body = { ...payload, permissions: createPermissions.value }
      if (createBody !== JSON.stringify(body)) {
        createBody = JSON.stringify(body)
        createRequest = crypto.randomUUID()
      }
      await apiClient.post(api.value + '/applications', body, { headers: { 'Idempotency-Key': createRequest } })
    } catch (cause) {
      const message = (cause as { message?: unknown } | null)?.message
      applicationError.value = typeof message === 'string' && message ? message : t('openPlatform.failed')
      return
    } finally {
      creatingApplication.value = false
    }
    closeApplicationDialog()
    await refreshApplicationsAfterCreate()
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
    editedName.value = row.name
    editedPermissions.value = [...(row.permissions || keyScopes)]
    scopes.value = [...keyScopes]
    revealed.value = undefined
    models.value = undefined
    showPayment.value = false
    copied.value = false
    methods.value = []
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
    if (!admin.value && !finance.value) {
      keys.value = (await apiClient.get<ApplicationKey[]>(path + '/keys')).data
      if (!row.smart_routing) inferenceGroups.value = (await apiClient.get<typeof inferenceGroups.value>(path + '/inference-groups')).data
      return
    }
    if (row.has_application_wallet === false) {
      if (admin.value) keys.value = (await apiClient.get<ApplicationKey[]>(path + '/keys')).data
      return
    }
    if (finance.value) {
      wallet.value = (await apiClient.get<typeof wallet.value>(path + '/wallet')).data
      return
    }
    const [balance, issued] = await Promise.all([
      apiClient.get<{ available: string; reserved: string }>(path + '/wallet'),
      apiClient.get<ApplicationKey[]>(path + '/keys'),
    ])
    if (!row.smart_routing) inferenceGroups.value = (await apiClient.get<{ id: number; name: string; platform: string }[]>(path + '/inference-groups')).data
    if (!inferenceGroups.value.some(g => g.id === row.inference_group_id)) {
      inferenceKey.value = 0
      row.inference_group_id = undefined
    }
    wallet.value = balance.data
    keys.value = issued.data
  })
}

function saveInferenceKey() {
  if (selected.value?.inference_group_id && selected.value.inference_group_id !== inferenceKey.value &&
    !window.confirm(t('openPlatform.confirmGroupChange'))) return
  return perform(async () => {
    models.value = undefined
    await apiClient.put(applicationPath() + '/inference-group', { group_id: inferenceKey.value })
    if (selected.value) selected.value.inference_group_id = inferenceKey.value
    await loadItems()
  })
}

function refreshWallet() {
  if (selected.value?.has_application_wallet === false) return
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

async function fetchRechargeMethods() {
  methods.value = []
  methods.value = (await apiClient.get<typeof methods.value>(applicationPath() + '/payment-methods', {
    params: { package_id: rechargePackage.value || undefined },
  })).data
}

function openPaymentInfo() {
  if (selected.value?.has_application_wallet === false) return
  return perform(async () => {
    showPayment.value = true
    copied.value = false
    if (selected.value?.status === 'active') await fetchRechargePackages(0)
  })
}

function selectRechargePackage() {
  return perform(async () => {
    paymentMethod.value = ''
    orderNumber.value = ''
    checkoutURL.value = ''
    await fetchRechargeMethods()
  })
}

function loadRechargePackages(offset: number) {
  return perform(() => fetchRechargePackages(offset))
}

async function fetchRechargePackages(offset: number) {
  rechargePackages.value = (await apiClient.get<Package[]>(applicationPath() + '/recharge-packages', { params: { offset } })).data
  rechargePackageOffset.value = offset
  rechargePackage.value = 0
  paymentMethod.value = ''
  orderNumber.value = ''
  checkoutURL.value = ''
  await fetchRechargeMethods()
}

function issueKey() {
  return perform(async () => {
    const path = applicationPath() + '/keys'
    const { data } = await apiClient.post<ApplicationKey>(path, { name: keyName.value, scopes: scopes.value })
    newSecret.value = admin.value ? data.secret || '' : ''
    scopes.value = [...keyScopes]
    revealed.value = undefined
    keyName.value = ''
    keysBefore.value = 0
    keys.value = (await apiClient.get<ApplicationKey[]>(path)).data
  })
}

function revoke(id: number) {
  if (!window.confirm(t('openPlatform.deleteWarning'))) return
  return perform(async () => {
    const path = applicationPath() + '/keys'
    await apiClient.delete(path + '/' + id)
    revealed.value = undefined
    newSecret.value = ''
    models.value = undefined
    await loadItems()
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
let timer: ReturnType<typeof setInterval>
let polling = false
async function refreshSlots() {
  const current = keys.value
  if (polling || document.hidden || busy.value || !selected.value || !current.length || showPayment.value) return
  polling = true
  try {
    const { data } = await apiClient.get<ApplicationKey[]>(applicationPath() + '/keys', { params: { before: keysBefore.value } })
    if (keys.value !== current || busy.value) return
    if (!data.some(k => k.id === revealed.value?.id && !k.revoked_at)) revealed.value = undefined
    keys.value = data
  } catch {
    current.forEach(k => { k.current_concurrency = null })
  } finally {
    polling = false
  }
}
watch(finance, () => { selected.value = undefined; keys.value = []; revealed.value = undefined })
// 店铺链接仅预选本人应用和在售套餐，付款仍需本人提交。
async function loadCheckout() {
  await load()
  const app = Number(route.query?.app_id)
  const pack = Number(route.query?.package_id)
  if (!finance.value || admin.value || !Number.isSafeInteger(app) || app <= 0 || !Number.isSafeInteger(pack) || pack <= 0) return
  let item = applications.value.find(row => row.id === app)
  if (!item) {
    await perform(async () => {
      item = (await apiClient.get<Application>(api.value + '/applications/' + app + '/app')).data
    })
  }
  if (item?.id !== app || item.status !== 'active' || !finance.value) return
  await showApplication(item)
  if (selected.value?.id !== app || error.value) return
  await openPaymentInfo()
  if (selected.value?.id === app && rechargePackages.value.some(row => row.id === pack)) {
    rechargePackage.value = pack
    await selectRechargePackage()
  }
}

onMounted(() => {
  void loadCheckout()
  timer = setInterval(refreshSlots, 5000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>
