<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <AppLayout>
    <section class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('openPlatform.packages') }}</h1>
        <button class="btn btn-primary" type="button" :disabled="busy" @click="editPackage()">{{ t('openPlatform.createPackage') }}</button>
      </div>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <DataTable :data="items" :columns="columns" :loading="busy">
        <template #cell-price="{ row }">{{ row.price }} {{ row.currency }}</template>
        <template #cell-enabled="{ row }">
          {{ t(row.currency !== 'CNY' ? 'openPlatform.legacyPackage' : row.enabled ? 'openPlatform.forSale' : 'openPlatform.offSale') }}
        </template>
        <template #cell-actions="{ row }">
          <div class="flex flex-wrap gap-2">
            <button v-if="row.currency === 'CNY'" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="editPackage(row)">{{ t('common.edit') }}</button>
            <button v-if="row.currency === 'CNY' || row.enabled" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="setEnabled(row)">
              {{ t(row.enabled ? 'openPlatform.offSale' : 'openPlatform.forSale') }}
            </button>
          </div>
        </template>
      </DataTable>
      <div class="flex gap-2">
        <button v-if="offset" class="btn btn-secondary" :disabled="busy" @click="load(offset - 100)">{{ t('openPlatform.previous') }}</button>
        <button v-if="items.length === 100" class="btn btn-secondary" :disabled="busy" @click="load(offset + 100)">{{ t('openPlatform.next') }}</button>
      </div>
    </section>
    <BaseDialog :show="editing" :title="t(packageID ? 'openPlatform.editPackage' : 'openPlatform.createPackage')" @close="close">
      <form id="open-platform-package-form" class="space-y-4" @submit.prevent="save">
        <p v-if="formError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ formError }}</p>
        <label class="block">
          <span class="input-label">{{ t('openPlatform.amountCNY') }}</span>
          <input v-model.trim="draft.price" inputmode="decimal" class="input" required :disabled="busy" />
        </label>
        <label class="block">
          <span class="input-label">{{ t('openPlatform.points') }}</span>
          <input v-model.trim="draft.points" inputmode="decimal" class="input" required :disabled="busy" />
        </label>
      </form>
      <template #footer>
        <button class="btn btn-secondary" type="button" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" type="submit" form="open-platform-package-form" :disabled="busy">{{ t('common.save') }}</button>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'

interface Package {
  id: number
  name: string
  price: string
  points: string
  currency: string
  enabled: boolean
}

const { t } = useI18n()
const path = '/admin/open-platform/recharge-packages'
const items = ref<Package[]>([])
const offset = ref(0)
const busy = ref(false)
const error = ref('')
const formError = ref('')
const editing = ref(false)
const packageID = ref(0)
const draft = ref({ price: '', points: '' })
const columns = computed(() => ['id', 'name', 'price', 'points', 'enabled', 'actions'].map(key => ({
  key, label: t('openPlatform.column.' + key),
})))

function errorMessage(cause: unknown) {
  const message = (cause as { message?: unknown } | null)?.message
  return typeof message === 'string' && message ? message : t('openPlatform.failed')
}

async function refresh(next: number) {
  items.value = (await apiClient.get<Package[]>(path, { params: { offset: next } })).data
  offset.value = next
}

async function perform(action: () => Promise<void>) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try { await action() }
  catch (cause) { error.value = errorMessage(cause) }
  finally { busy.value = false }
}

function load(next: number) {
  return perform(() => refresh(next))
}

function editPackage(row?: Package) {
  packageID.value = row?.id || 0
  draft.value = { price: row?.price || '', points: row?.points || '' }
  formError.value = ''
  editing.value = true
}

function close() {
  if (!busy.value) editing.value = false
}

async function save() {
  const { price, points } = draft.value
  formError.value = ''
  if (!/^\d+(\.\d{1,2})?$/.test(price) || !/^\d+(\.\d{1,8})?$/.test(points) || Number(price) <= 0 || Number(points) <= 0) {
    formError.value = t('openPlatform.invalidPackage')
    return
  }
  await perform(async () => {
    try {
      if (packageID.value) await apiClient.patch(path + '/' + packageID.value, { price, points })
      else await apiClient.post(path, { price, points })
    } catch (cause) {
      formError.value = errorMessage(cause)
      return
    }
    editing.value = false
    await refresh(packageID.value ? offset.value : 0)
  })
}

function setEnabled(row: Package) {
  return perform(async () => {
    await apiClient.patch(path + '/' + row.id + '/status', { enabled: !row.enabled })
    await refresh(offset.value)
  })
}

onMounted(() => load(0))
</script>
