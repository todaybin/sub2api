<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <TablePageLayout class="speech-accounts-layout">
    <template #actions>
      <div class="grid w-full grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-center">
        <SearchInput v-model="draftSearch" class="col-span-2 sm:w-52" :placeholder="t('speech.accountSearch')" @search="search" />
        <Select v-model="provider" class="min-w-0 sm:w-40" :options="providerOptions" :searchable="false"
          :aria-label="t('speech.provider')" @change="search" />
        <div class="col-span-2 ml-auto flex items-center gap-2">
          <button type="button" class="btn btn-secondary" :disabled="loading"
            :aria-label="t('speech.reload')" :title="t('speech.reload')" @click="load(page)">
            <Icon name="refresh" size="sm" class="pointer-events-none" />
          </button>
          <button type="button" class="btn btn-primary" @click="openDialog()">
            <Icon name="plus" size="sm" class="pointer-events-none mr-1.5" />{{ t('admin.accounts.createAccount') }}
          </button>
        </div>
      </div>
      <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p role="status" class="mt-3 text-sm text-primary-700 empty:mt-0 dark:text-primary-300">{{ saved }}</p>
    </template>
    <template #table>
      <DataTable :columns="columns" :data="accounts" :loading="loading" row-key="id">
        <template #cell-name="{ row }">
          <span class="break-all font-medium">{{ row.name }}</span>
        </template>
        <template #cell-provider="{ row }">{{ t('speech.' + row.provider) }}</template>
        <template #cell-kinds="{ row }">
          {{ row.kinds.map((kind: string) => t('speech.' + kind)).join(' / ') }}
          <span v-if="row.provider === 'aliyun' && row.kinds.includes('asr')" class="block text-xs text-gray-500">{{ t(row.engine === 'dashscope' ? 'speech.dashscopeAsr' : 'speech.aliyunAsr') }}</span>
        </template>
        <template #cell-status="{ row }">
          <span class="badge" :class="row.status === 'active' ? 'badge-success' : 'badge-gray'">
            {{ t('admin.accounts.status.' + row.status, row.status) }}
          </span>
        </template>
        <template #cell-actions="{ row }">
          <button type="button" class="btn btn-secondary btn-sm" @click="openDialog(row)">{{ t('common.edit') }}</button>
        </template>
        <template #empty>
          <p class="py-8 text-center text-sm text-gray-500">{{ t(error ? 'speech.accountLoadFailed' : 'speech.accountEmpty') }}</p>
        </template>
      </DataTable>
    </template>
    <template v-if="page > 1 || hasMore" #pagination>
      <div class="flex flex-wrap items-center justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="loading || page === 1" @click="load(page - 1)">
          {{ t('common.points.previous') }}
        </button>
        <span class="text-sm">{{ t('speech.accountPage', { page }) }}</span>
        <button type="button" class="btn btn-secondary" :disabled="loading || !hasMore" @click="load(page + 1)">
          {{ t('common.points.next') }}
        </button>
      </div>
    </template>
  </TablePageLayout>
  <SpeechAccountDialog v-if="dialogOpen" :account="editing" @close="dialogOpen = false"
    @busy="emit('busy', $event)" @saved="onSaved" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Select from '@/components/common/Select.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Icon from '@/components/icons/Icon.vue'
import { speechAPI, type SpeechAccount, type SpeechProvider } from '@/api/speech'
import SpeechAccountDialog from './SpeechAccountDialog.vue'

const emit = defineEmits<{ busy: [boolean]; changed: [] }>()
const { t } = useI18n()
const columns = computed(() => [
  { key: 'name', label: t('admin.accounts.columns.name') },
  { key: 'provider', label: t('speech.provider') },
  { key: 'kinds', label: t('speech.kind') },
  { key: 'status', label: t('admin.accounts.columns.status') },
  { key: 'actions', label: t('common.actions') },
])
const accounts = ref<SpeechAccount[]>([])
const draftSearch = ref('')
const provider = ref<SpeechProvider | ''>('')
const providerOptions = computed(() => [
  { value: '', label: t('speech.allProviders') },
  ...['aliyun', 'volcengine'].map(value => ({ value, label: t('speech.' + value) })),
])
const loading = ref(false)
const page = ref(1)
const hasMore = ref(false)
const error = ref('')
const saved = ref('')
const dialogOpen = ref(false)
const editing = ref<SpeechAccount>()
let activeSearch = ''
let request: AbortController | undefined

async function load(nextPage: number) {
  request?.abort()
  const current = new AbortController()
  request = current
  loading.value = true
  error.value = ''
  try {
    const result = await speechAPI.accounts({ page: nextPage, provider: provider.value || undefined, search: activeSearch }, current.signal)
    if (current.signal.aborted) return
    accounts.value = result.items
    hasMore.value = result.hasMore
    page.value = nextPage
  } catch {
    if (!current.signal.aborted) error.value = t('speech.accountLoadFailed')
  } finally {
    if (request === current) loading.value = false
  }
}

function search() {
  activeSearch = draftSearch.value.trim().slice(0, 100)
  accounts.value = []
  page.value = 1
  hasMore.value = false
  saved.value = ''
  void load(1)
}

function openDialog(account?: SpeechAccount) {
  editing.value = account
  saved.value = ''
  dialogOpen.value = true
}

function onSaved() {
  dialogOpen.value = false
  const nextPage = editing.value ? page.value : 1
  if (!editing.value) {
    provider.value = ''
    draftSearch.value = ''
    activeSearch = ''
  }
  saved.value = t('speech.accountSaved')
  emit('changed')
  void load(nextPage)
}

onMounted(() => void load(1))
onBeforeUnmount(() => request?.abort())
</script>

<style scoped>
.speech-accounts-layout {
  height: auto;
}
</style>
