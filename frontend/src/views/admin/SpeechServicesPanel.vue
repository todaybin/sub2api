<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <TablePageLayout class="!h-auto">
    <template #actions>
      <div class="grid w-full grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-center">
        <SearchInput v-model="search" class="col-span-2 sm:w-52" :placeholder="t('speech.serviceSearch')" />
        <Select v-model="provider" class="min-w-0 sm:w-40" :options="providerOptions" :searchable="false" :aria-label="t('speech.provider')" />
        <Select v-model="capability" class="min-w-0 sm:w-40" :options="capabilityOptions" :searchable="false" :aria-label="t('speech.kind')" />
        <Select v-model="status" class="min-w-0 sm:w-40" :options="statusOptions" :searchable="false" :aria-label="t('speech.state')" />
        <Select v-model="group" class="min-w-0 sm:w-40" :options="groupOptions" :searchable="false" :aria-label="t('speech.authorizedGroups')" />
        <div class="col-span-2 ml-auto flex items-center gap-2">
          <button type="button" class="btn btn-secondary" :disabled="loading || formOpen || saving" :aria-label="t('speech.reload')" @click="load">
            <Icon name="refresh" size="sm" />
          </button>
          <button type="button" class="btn btn-primary" :disabled="loading || !loaded || saving || formOpen || models.length >= 100"
            aria-haspopup="dialog" @click="open()">
            <Icon name="plus" size="sm" class="mr-1.5" />{{ t('speech.addService') }}
          </button>
        </div>
      </div>
      <p v-if="error && !formOpen" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ t('speech.' + error) }}</p>
      <p v-if="saved" role="status" class="mt-3 text-sm text-primary-700 dark:text-primary-300">{{ t('speech.saved') }}</p>
    </template>
    <template #table>
      <DataTable :columns="columns" :data="visibleModels" :loading="loading" row-key="id">
        <template #cell-label="{ row }">
          <span class="font-medium">{{ row.label }}</span>
          <span v-if="row.default" class="badge badge-success ml-2">{{ t('speech.defaultModel') }}</span>
          <span class="block text-xs text-gray-500 dark:text-gray-400">{{ row.id }}</span>
        </template>
        <template #cell-provider="{ row }">{{ t('speech.' + row.provider) }}</template>
        <template #cell-kind="{ row }">{{ t('speech.' + modelCapability(row)) }}</template>
        <template #cell-accountId="{ row }">{{ supplierAccountIds(row).map(id => `#${id}`).join(' · ') }}</template>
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
            <button type="button" class="btn btn-secondary btn-sm" :disabled="formOpen || loading || saving" @click="open(row)">{{ t('common.edit') }}</button>
            <button v-if="row.enabled && !row.default" type="button" class="btn btn-secondary btn-sm" :disabled="formOpen || loading || saving" @click="setDefault(row)">{{ t('speech.setDefault') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="formOpen || loading || saving" @click="toggle(row)">{{ t(row.enabled ? 'speech.disableService' : 'speech.enableService') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="formOpen || loading || saving" @click="removing = row">{{ t('common.delete') }}</button>
          </div>
        </template>
        <template #empty>
          <p class="py-8 text-center text-sm text-gray-500">{{ t('speech.serviceEmpty') }}</p>
        </template>
      </DataTable>
    </template>
  </TablePageLayout>
  <SpeechServiceForm v-if="formOpen" :model="editing" :groups="groups" :saving="saving" :loading="loading" :error="error"
    @save="saveModel" @close="closeForm" @refresh="refreshDraft" />
  <ConfirmDialog v-if="removing" :show="true" danger :title="t('speech.removeTitle')"
    :message="t('speech.removeMessage', { name: removing.label })" @cancel="removing = undefined" @confirm="remove" />
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getAll as groupList } from '@/api/admin/groups'
import { speechAPI, type SpeechModel } from '@/api/speech'
import { defaultSpeechMinimum, speechMode, supplierAccountIds, validateSpeechModels } from '@/api/speech-config'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Select from '@/components/common/Select.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import SpeechServiceForm from './SpeechServiceForm.vue'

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
const group = ref<number | ''>('')
const providerOptions = computed(() => [
  { value: '', label: t('speech.allProviders') },
  ...['aliyun', 'volcengine'].map(value => ({ value, label: t('speech.' + value) })),
])
const capabilityOptions = computed(() => [
  { value: '', label: t('speech.allCapabilities') },
  ...capabilities.map(value => ({ value, label: t('speech.' + value) })),
])
const statusOptions = computed(() => [
  { value: '', label: t('speech.allStatuses') },
  ...['enabled', 'disabled'].map(value => ({ value, label: t('speech.' + value) })),
])
const groupOptions = computed(() => [
  { value: '', label: t('admin.accounts.allGroups') },
  ...groups.value.map(group => ({ value: group.id, label: group.name })),
])
const error = ref('')
const loading = ref(false)
const loaded = ref(false)
const saving = ref(false)
const saved = ref(false)
const formOpen = ref(false)
const editing = ref<SpeechModel>()
const removing = ref<SpeechModel>()
const visibleModels = computed(() => {
  const term = search.value.trim().toLowerCase()
  return models.value.filter(model =>
    (!provider.value || model.provider === provider.value) &&
    (!capability.value || modelCapability(model) === capability.value) &&
    (!status.value || model.enabled === (status.value === 'enabled')) &&
    (!group.value || model.groups.includes(group.value)) &&
    (model.label.toLowerCase().includes(term) || model.id.toLowerCase().includes(term))
  )
})
watch(() => formOpen.value || saving.value || !!removing.value, value => emit('busy', value))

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
  saved.value = false
  formOpen.value = true
}

function closeForm() {
  if (saving.value) return
  formOpen.value = false
  editing.value = undefined
  error.value = ''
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
      SPEECH_DEFAULT_INVALID: 'configDefault',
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
  if (await persist(model.default ? applyDefault(next, model) : next)) closeForm()
}

function applyDefault(items: SpeechModel[], selected: SpeechModel) {
  return items.map(model => model.kind === selected.kind && speechMode(model) === speechMode(selected)
    ? { ...model, default: model.id === selected.id } : model)
}

function setDefault(row: SpeechModel) {
  void persist(applyDefault(models.value, row))
}

function toggle(row: SpeechModel) {
  if (!row.enabled && (row.pointsPerMinute ?? row.usdPerUnit) === 0) {
    open(row)
    return
  }
  void persist(models.value.map(model => model.id === row.id ? { ...row, enabled: !row.enabled, default: false } : model))
}

function remove() {
  const row = removing.value
  if (!row) return
  removing.value = undefined
  void persist(models.value.filter(model => model.id !== row.id))
}

onMounted(load)
</script>
