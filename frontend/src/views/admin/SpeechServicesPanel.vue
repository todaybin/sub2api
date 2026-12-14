<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <TablePageLayout class="!h-auto">
    <template #actions>
      <div class="flex flex-wrap items-center gap-3">
        <input v-model.trim="search" class="input min-w-0 flex-1 sm:max-w-72"
          :aria-label="t('speech.serviceSearch')" :placeholder="t('speech.serviceSearch')" />
        <select v-model="provider" class="input w-auto" :aria-label="t('speech.provider')">
          <option value="">{{ t('speech.allProviders') }}</option>
          <option value="aliyun">{{ t('speech.aliyun') }}</option>
          <option value="volcengine">{{ t('speech.volcengine') }}</option>
        </select>
        <select v-model="capability" class="input w-auto" :aria-label="t('speech.kind')">
          <option value="">{{ t('speech.allCapabilities') }}</option>
          <option v-for="option in capabilities" :key="option" :value="option">{{ t('speech.' + option) }}</option>
        </select>
        <select v-model="status" class="input w-auto" :aria-label="t('speech.state')">
          <option value="">{{ t('speech.allStatuses') }}</option>
          <option value="enabled">{{ t('speech.enabled') }}</option>
          <option value="disabled">{{ t('speech.disabled') }}</option>
        </select>
        <div class="ml-auto flex items-center gap-2">
          <button type="button" class="btn btn-secondary" :disabled="loading || saving" :aria-label="t('speech.reload')" @click="load">
            <Icon name="refresh" size="sm" />
          </button>
          <button type="button" class="btn btn-primary" :disabled="loading || !loaded || saving || models.length >= 100" @click="open()">
            <Icon name="plus" size="sm" class="mr-1.5" />{{ t('speech.addService') }}
          </button>
        </div>
      </div>
      <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ t('speech.' + error) }}</p>
      <p v-if="saved" role="status" class="mt-3 text-sm text-primary-700 dark:text-primary-300">{{ t('speech.saved') }}</p>
    </template>
    <template #table>
      <DataTable :columns="columns" :data="visibleModels" :loading="loading" row-key="id">
        <template #cell-label="{ row }">
          <span class="font-medium">{{ row.label }}</span>
          <span class="block text-xs text-gray-500 dark:text-gray-400">{{ row.id }}</span>
        </template>
        <template #cell-provider="{ row }">{{ t('speech.' + row.provider) }}</template>
        <template #cell-kind="{ row }">{{ t('speech.' + modelCapability(row)) }}</template>
        <template #cell-accountId="{ row }">{{ t('speech.currentAccount', { id: row.accountId }) }}</template>
        <template #cell-usdPerUnit="{ row }">
          <template v-if="row.pointsPerMinute !== undefined">{{ t('speech.minutePriceValue', { price: row.pointsPerMinute }) }}</template>
          <template v-else>USD {{ row.usdPerUnit }} / {{ t('speech.' + row.unit) }}</template>
        </template>
        <template #cell-minimumBillableSeconds="{ row }">
          {{ row.pointsPerMinute === undefined ? '—' : t('speech.secondsValue', { seconds: row.minimumBillableSeconds ?? defaultSpeechMinimum }) }}
        </template>
        <template #cell-enabled="{ row }">
          <span class="badge" :class="row.enabled ? 'badge-success' : 'badge-gray'">
            {{ t(row.enabled ? 'speech.enabled' : 'speech.disabled') }}
          </span>
        </template>
        <template #cell-actions="{ row }">
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="open(row)">{{ t('common.edit') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="toggle(row)">{{ t(row.enabled ? 'speech.disableService' : 'speech.enableService') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="removing = row">{{ t('common.delete') }}</button>
          </div>
        </template>
        <template #empty>
          <p class="py-8 text-center text-sm text-gray-500">{{ t('speech.serviceEmpty') }}</p>
        </template>
      </DataTable>
    </template>
  </TablePageLayout>
  <SpeechServiceDialog v-if="dialog" :model="editing" :groups="groups" :saving="saving" :error="error"
    @save="saveModel" @close="dialog = false" @refresh="refreshDraft" />
  <ConfirmDialog v-if="removing" :show="true" danger :title="t('speech.removeTitle')"
    :message="t('speech.removeMessage', { name: removing.label })" @cancel="removing = undefined" @confirm="remove" />
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getAll as groupList } from '@/api/admin/groups'
import { speechAPI, type SpeechModel } from '@/api/speech'
import { defaultSpeechMinimum, speechMode, validateSpeechModels } from '@/api/speech-config'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import SpeechServiceDialog from './SpeechServiceDialog.vue'

const emit = defineEmits<{ busy: [boolean] }>()
const { t } = useI18n()
const capabilities = ['realtime_asr', 'single_asr', 'realtime_tts', 'single_tts'] as const
const columns = computed(() => [
  { key: 'label', label: t('speech.label') },
  { key: 'provider', label: t('speech.provider') },
  { key: 'kind', label: t('speech.kind') },
  { key: 'accountId', label: t('speech.accountId') },
  { key: 'usdPerUnit', label: t('speech.price') },
  { key: 'minimumBillableSeconds', label: t('speech.minimumBillableSeconds') },
  { key: 'enabled', label: t('speech.state') },
  { key: 'actions', label: t('common.actions') },
])
const models = ref<SpeechModel[]>([])
const groups = ref<{ id: number; name: string }[]>([])
const version = ref('')
const search = ref('')
const provider = ref('')
const capability = ref('')
const status = ref('')
const error = ref('')
const loading = ref(false)
const loaded = ref(false)
const saving = ref(false)
const saved = ref(false)
const dialog = ref(false)
const editing = ref<SpeechModel>()
const removing = ref<SpeechModel>()
const visibleModels = computed(() => {
  const term = search.value.toLowerCase()
  return models.value.filter(model =>
    (!provider.value || model.provider === provider.value) &&
    (!capability.value || modelCapability(model) === capability.value) &&
    (!status.value || model.enabled === (status.value === 'enabled')) &&
    (model.label.toLowerCase().includes(term) || model.id.toLowerCase().includes(term))
  )
})
watch(() => dialog.value || saving.value || !!removing.value, value => emit('busy', value))

function modelCapability(model: SpeechModel) {
  return speechMode(model) + '_' + model.kind
}

async function load() {
  if (loading.value) return false
  loading.value = true
  error.value = ''
  saved.value = false
  try {
    const [catalog, allowedGroups] = await Promise.all([speechAPI.config(), groupList()])
    models.value = catalog.items
    version.value = catalog.version
    groups.value = allowedGroups.filter(group => group.allow_points_billing)
    loaded.value = true
    return true
  } catch {
    error.value = 'loadFailed'
    return false
  } finally {
    loading.value = false
  }
}

function open(model?: SpeechModel) {
  editing.value = model
  error.value = ''
  dialog.value = true
}

async function refreshDraft() {
  if (!(await load())) {
    error.value = 'configConflict'
    return
  }
  if (editing.value) {
    const current = models.value.find(model => model.id === editing.value?.id)
    if (JSON.stringify(current) !== JSON.stringify(editing.value)) {
      error.value = 'draftConflict'
    }
  }
}

async function persist(next: SpeechModel[]) {
  if (saving.value || loading.value) return false
  error.value = validateSpeechModels(next, models.value)?.key ?? ''
  saved.value = false
  if (error.value) return false
  saving.value = true
  try {
    const result = await speechAPI.save(next, version.value)
    models.value = next
    version.value = result.version
    saved.value = true
    return true
  } catch (cause) {
    const code = (cause as { message?: string }).message
    const errors: Record<string, string> = {
      SPEECH_CONFIG_CONFLICT: 'configConflict',
      SPEECH_PRICE_VERSION_REQUIRED: 'configVersion',
      SPEECH_ACCOUNT_INVALID: 'configAccount',
      SPEECH_GROUP_INVALID: 'configGroups',
    }
    error.value = errors[code ?? ''] ?? 'saveFailed'
    return false
  } finally {
    saving.value = false
  }
}

async function saveModel(model: SpeechModel) {
  if (!editing.value && (models.value.length >= 100 || models.value.some(row => row.id === model.id))) {
    error.value = 'configRequired'
    return
  }
  if (editing.value && !models.value.some(row => row.id === editing.value?.id)) {
    error.value = 'draftConflict'
    return
  }
  const next = editing.value ? models.value.map(row => row.id === editing.value?.id ? model : row) : [...models.value, model]
  if (await persist(next)) dialog.value = false
}

function toggle(row: SpeechModel) {
  if (!row.enabled && (row.pointsPerMinute ?? row.usdPerUnit) === 0) {
    open(row)
    return
  }
  void persist(models.value.map(model => model.id === row.id ? { ...row, enabled: !row.enabled } : model))
}

function remove() {
  const row = removing.value
  if (!row) return
  removing.value = undefined
  void persist(models.value.filter(model => model.id !== row.id))
}

onMounted(load)
</script>
