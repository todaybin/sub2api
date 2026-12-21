<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <BaseDialog :show="true" :title="t(model ? 'speech.editService' : 'speech.addService')" width="wide" @close="close">
    <form id="speech-service-form" class="space-y-5" novalidate @submit.prevent="submit">
      <fieldset :disabled="disabled" class="space-y-5">
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block">
            <span class="input-label">{{ t('speech.provider') }}</span>
            <select v-model="provider" class="input" name="provider" @change="changeCapability">
                <option value="aliyun">{{ t('speech.aliyun') }}</option>
              <option value="volcengine">{{ t('speech.volcengine') }}</option>
            </select>
          </label>
          <label class="block">
            <span class="input-label">{{ t('speech.kind') }}</span>
            <select v-model="capability" class="input" name="capability" @change="changeCapability">
                <option v-for="option in capabilities" :key="option" :value="option">{{ t('speech.' + option) }}</option>
            </select>
          </label>
        </div>
        <label v-if="provider === 'aliyun' && draft.kind === 'asr'" class="block">
          <span class="input-label">{{ t('speech.engine') }}</span>
          <select v-model="engine" name="engine" class="input" @change="changeCapability">
            <option value="dashscope">{{ t('speech.dashscopeAsr') }}</option>
            <option value="nls">{{ t('speech.aliyunAsr') }}</option>
          </select>
        </label>
        <div class="grid gap-4 sm:grid-cols-2">
          <label v-for="field in fields" :key="field" class="block">
            <span class="input-label">{{ t('speech.' + field) }}</span>
            <input v-model.trim="draft[field]" class="input" :name="field" :disabled="!!model && field === 'id'" maxlength="100" required />
          </label>
          <label v-if="provider === 'volcengine'" class="block">
            <span class="input-label">{{ t('speech.resourceId') }}</span>
            <input v-model.trim="draft.resourceId" class="input" maxlength="100" required />
          </label>
          <label v-if="provider === 'aliyun' && (draft.kind === 'tts' || engine === 'dashscope')" class="block">
            <span class="input-label">{{ t('speech.upstreamModel') }}</span>
            <select v-model="draft.upstreamModel" class="input" name="upstreamModel" required @change="loadCandidates(1)">
              <option v-if="draft.upstreamModel && !presetModels.includes(draft.upstreamModel)" :value="draft.upstreamModel">{{ draft.upstreamModel }}</option>
              <option v-for="modelId in presetModels" :key="modelId" :value="modelId">{{ modelId }}</option>
            </select>
            <a :href="draft.kind === 'tts' ? 'https://help.aliyun.com/zh/model-studio/cosyvoice-v3-flash' : 'https://help.aliyun.com/zh/model-studio/asr-model'" target="_blank" rel="noopener noreferrer" class="input-hint text-primary-600 underline dark:text-primary-400">{{ t('speech.modelHelp') }}</a>
          </label>
          <label v-if="draft.kind === 'asr'" class="block">
            <span class="input-label">{{ t('speech.languages') }}</span>
            <select v-model="language" class="input">
              <option v-if="provider === 'volcengine' || engine === 'dashscope'" value="auto">{{ t('speech.autoLanguage') }}</option>
              <template v-else>
                <option value="zh-CN">中文</option>
                <option value="en-US">English</option>
              </template>
            </select>
          </label>
          <template v-else>
            <label class="block">
              <span class="input-label">{{ t('speech.languages') }}</span>
              <input v-model.trim="languages" class="input" />
            </label>
            <label class="block">
              <span class="input-label">{{ t('speech.voices') }}</span>
              <input v-model.trim="voices" class="input" required />
            </label>
          </template>
        </div>
        <div class="space-y-2">
          <label for="speech-supplier-picker" class="input-label">{{ t('speech.accountId') }}</label>
          <p class="input-hint">{{ t('speech.supplierHint') }}</p>
          <Select id="speech-supplier-picker" :model-value="null" :options="candidateOptions" :searchable="false"
            :aria-label="t('speech.selectAccount')" :placeholder="t('speech.selectAccount')"
            :disabled="accountLoading || !candidateOptions.length || selectedIds.length >= maxSpeechSupplierAccounts"
            @update:model-value="addAccount" />
          <p v-if="accountLoading" role="status" class="input-hint">{{ t('speech.accountMatching') }}</p>
          <p v-else-if="accountError" role="alert" class="input-hint text-red-600 dark:text-red-400">{{ t('speech.accountLoadFailed') }}</p>
          <p v-else-if="!candidates.length && !hasMore" class="input-hint">
            {{ t('speech.accountNoMatch') }}
            <a class="text-primary-600 underline dark:text-primary-400" :href="accountsHref" target="_blank" rel="noopener">{{ t('speech.accounts') }}</a>
          </p>
          <button v-if="accountError || hasMore" type="button" class="btn btn-secondary btn-sm"
            :disabled="accountLoading" @click="loadCandidates(accountError ? failedPage : page + 1)">
            {{ t(accountError ? 'speech.retry' : 'speech.more') }}
          </button>
          <ol v-if="selectedIds.length" class="divide-y divide-gray-200 rounded-lg border border-gray-200 dark:divide-dark-700 dark:border-dark-700">
            <li v-for="(id, index) in selectedIds" :key="id" class="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
              <span class="min-w-0 flex-1 break-words" data-testid="speech-bound-account">{{ summaries[id]?.name ?? t('speech.currentAccount', { id }) }}</span>
              <span v-if="index === 0" class="badge badge-success">{{ t('speech.primaryAccount') }}</span>
              <span v-if="summaries[id] && summaries[id].status !== 'active'" class="badge badge-gray">{{ t('speech.disabled') }}</span>
              <span v-else-if="!summaries[id] && !accountLoading && !accountError" class="badge badge-gray">{{ t('speech.accountUnavailable') }}</span>
              <button type="button" class="btn btn-secondary btn-sm" :disabled="index === 0"
                :aria-label="t('speech.moveAccountUp')" :title="t('speech.moveAccountUp')" @click="moveAccount(index, -1)">
                <Icon name="chevronDown" size="sm" class="rotate-180" />
              </button>
              <button type="button" class="btn btn-secondary btn-sm" :disabled="index === selectedIds.length - 1"
                :aria-label="t('speech.moveAccountDown')" :title="t('speech.moveAccountDown')" @click="moveAccount(index, 1)">
                <Icon name="chevronDown" size="sm" />
              </button>
              <button type="button" class="btn btn-secondary btn-sm" @click="selectedIds = selectedIds.filter(value => value !== id)">
                {{ t('common.delete') }}
              </button>
            </li>
          </ol>
        </div>
        <label class="block">
          <span class="input-label">{{ t('speech.authorizedGroups') }}</span>
          <select v-model="draft.groups" class="input" multiple name="groups">
            <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
          </select>
        </label>
        <label class="flex items-center gap-2"><input v-model="draft.enabled" type="checkbox" />{{ t('speech.enabled') }}</label>
        <label class="flex items-center gap-2"><input v-model="draft.default" type="checkbox" name="default" :disabled="!draft.enabled" />{{ t('speech.defaultModel') }}</label>
        <fieldset class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <legend class="px-1 text-sm font-medium text-gray-900 dark:text-white">{{ t('speech.pointsRule') }}</legend>
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block">
              <span class="input-label">{{ t('speech.pointsPerMinute') }}</span>
              <input v-model.number="minutePrice" name="price" type="number" min="0" step="0.00000001" class="input" required />
              <span v-if="model && model.pointsPerMinute === undefined" class="input-hint">{{ t('speech.legacyPriceHint') }}</span>
            </label>
            <label class="block">
              <span class="input-label">{{ t('speech.minimumBillableSeconds') }}</span>
              <input v-model.number="minimumSeconds" name="minimumBillableSeconds" type="number" min="0" step="1" class="input" required />
              <span class="input-hint">{{ t('speech.minimumHint') }}</span>
            </label>
          </div>
          <p class="input-hint">{{ t(draft.kind === 'asr' ? 'speech.asrDurationRule' : 'speech.ttsDurationRule') }}</p>
          <button type="button" class="btn btn-secondary btn-sm" @click="applyDefaultPointsRule">
            {{ t('speech.applyDefaultPointsRule', { points: defaultSpeechMinutePoints, seconds: defaultSpeechMinimum }) }}
          </button>
          <label v-if="minutePrice === 0" class="flex items-center gap-2">
            <input v-model="confirmedFree" type="checkbox" name="confirmedFree" />{{ t('speech.zeroConfirm') }}
          </label>
        </fieldset>
      </fieldset>
    </form>
    <template #footer>
      <p v-if="validation || error" role="alert" class="mr-auto text-sm text-red-600 dark:text-red-400">{{ t('speech.' + (validation || error)) }}</p>
      <button v-if="error === 'configConflict'" type="button" class="btn btn-secondary" :disabled="disabled" @click="emit('refresh')">{{ t('speech.refreshDraft') }}</button>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('speech.cancel') }}</button>
      <button type="submit" form="speech-service-form" class="btn btn-primary" :disabled="disabled || error === 'configConflict'">
        {{ t(error === 'draftConflict' ? 'speech.applyDraft' : 'speech.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { speechAPI, type SpeechAccount, type SpeechKind, type SpeechMode, type SpeechModel, type SpeechProvider, type SpeechEngine } from '@/api/speech'
import { defaultSpeechMinimum, defaultSpeechMinutePoints, maxSpeechSupplierAccounts, speechMode, supplierAccountIds, validateSpeechModels } from '@/api/speech-config'

const props = defineProps<{ model?: SpeechModel; groups: { id: number; name: string }[]; saving: boolean; loading: boolean; error: string }>()
const emit = defineEmits<{ close: []; save: [SpeechModel]; refresh: [] }>()
const { t } = useI18n()
const router = useRouter()
const accountsHref = router.resolve({ path: '/admin/speech', query: { tab: 'accounts' } }).href
const capabilities = ['realtime_asr', 'single_asr', 'realtime_tts', 'single_tts'] as const
const fields = ['id', 'label', 'version'] as const
const provider = ref<SpeechProvider>(props.model?.provider ?? 'aliyun')
const capability = ref(props.model ? speechMode(props.model) + '_' + props.model.kind : 'realtime_asr')
const draft = ref<SpeechModel>(props.model ? { ...props.model, groups: [...props.model.groups] } : {
  id: '', label: '', version: 'v1', provider: 'aliyun', kind: 'asr', mode: 'realtime', accountId: 0,
  upstreamModel: '', resourceId: '', region: '', groups: [], languages: [], voices: [],
  usdPerUnit: null, unit: 'seconds', enabled: false,
})
const disabled = computed(() => props.saving || props.loading)
const minutePrice = ref<number | string>(props.model?.pointsPerMinute ?? (props.model ? '' : defaultSpeechMinutePoints))
const minimumSeconds = ref<number | string>(props.model?.minimumBillableSeconds ?? defaultSpeechMinimum)
const language = ref(props.model?.languages[0] ?? '')
const languages = ref(props.model?.languages.join(', ') ?? '')
const voices = ref(props.model?.voices.join(', ') ?? '')
const engine = ref<SpeechEngine>(props.model ? props.model.engine ?? 'nls' : 'dashscope')
const presetModels = computed(() => draft.value.kind === 'tts' ? ['cosyvoice-v3-flash'] : engine.value === 'dashscope' ? ['qwen-audio-3.1-asr-flash-streaming', 'fun-asr-realtime'] : [])
const confirmedFree = ref(false)
const validation = ref('')
const selectedIds = ref(props.model ? [...supplierAccountIds(props.model)] : [])
const candidates = ref<SpeechAccount[]>([])
const summaries = ref<Record<number, SpeechAccount>>({})
const accountLoading = ref(false)
const accountError = ref(false)
const page = ref(1)
const failedPage = ref(1)
const hasMore = ref(false)
const candidateOptions = computed(() => candidates.value
  .filter(account => !selectedIds.value.includes(account.id))
  .map(account => ({ value: account.id, label: account.name })))
let request: AbortController | undefined

function clearAccounts() {
  request?.abort()
  request = undefined
  selectedIds.value = []
  candidates.value = []
  summaries.value = {}
  accountLoading.value = false
  accountError.value = false
  hasMore.value = false
}

function changeCapability() {
  const [mode, kind] = capability.value.split('_') as [SpeechMode, SpeechKind]
  validation.value = ''
  Object.assign(draft.value, {
    provider: provider.value, kind, mode, accountId: 0, resourceId: '', upstreamModel: '',
    engine: provider.value === 'aliyun' && kind === 'asr' ? engine.value : undefined,
    region: provider.value === 'aliyun' ? (kind === 'asr' && engine.value !== 'dashscope' ? 'cn-shanghai' : 'cn-beijing') : '',
    unit: 'seconds',
  })
  draft.value.upstreamModel = provider.value === 'aliyun' ? (kind === 'tts' ? 'cosyvoice-v3-flash' : engine.value === 'dashscope' ? 'qwen-audio-3.1-asr-flash-streaming' : '') : ''
  language.value = provider.value === 'volcengine' || engine.value === 'dashscope' ? 'auto' : 'zh-CN'
  voices.value = ''
  languages.value = ''
  clearAccounts()
  void loadCandidates(1)
}

async function loadCandidates(nextPage: number) {
  request?.abort()
  const current = new AbortController()
  request = current
  const { provider, kind, engine } = draft.value
  const unknownIds = selectedIds.value.filter(id => !summaries.value[id])
  accountLoading.value = true
  accountError.value = false
  try {
    const [result, bound] = await Promise.all([
      speechAPI.candidates({ page: nextPage, provider, kind, engine }, current.signal),
      unknownIds.length ? speechAPI.boundAccounts(unknownIds, current.signal) : Promise.resolve([]),
    ])
    if (current.signal.aborted) return
    const known = new Map((nextPage === 1 ? [] : candidates.value).map(account => [account.id, account]))
    for (const account of result.items) known.set(account.id, account)
    candidates.value = [...known.values()]
    for (const account of [...bound, ...result.items]) summaries.value[account.id] = account
    page.value = nextPage
    hasMore.value = result.hasMore
  } catch {
    if (!current.signal.aborted) {
      failedPage.value = nextPage
      accountError.value = true
    }
  } finally {
    if (request === current) accountLoading.value = false
  }
}

function addAccount(value: string | number | boolean | null) {
  if (typeof value !== 'number' || selectedIds.value.includes(value) ||
      selectedIds.value.length >= maxSpeechSupplierAccounts) return
  selectedIds.value.push(value)
  validation.value = ''
}

function moveAccount(index: number, offset: number) {
  const target = index + offset
  if (target < 0 || target >= selectedIds.value.length) return
  const [id] = selectedIds.value.splice(index, 1)
  selectedIds.value.splice(target, 0, id)
}

function split(value: string) {
  return [...new Set(value.split(/[,，]/).map(item => item.trim()).filter(Boolean))]
}

function applyDefaultPointsRule() {
  minutePrice.value = defaultSpeechMinutePoints
  minimumSeconds.value = defaultSpeechMinimum
  confirmedFree.value = false
  validation.value = ''
}

function submit() {
  if (disabled.value || props.error === 'configConflict') return
  if (!selectedIds.value.length) {
    validation.value = 'configAccount'
    return
  }
  if (typeof minutePrice.value !== "number" || typeof minimumSeconds.value !== "number") {
    validation.value = typeof minutePrice.value !== "number" ? "configPrice" : "configMinimum"
    return
  }
  const model: SpeechModel = {
    ...draft.value,
    accountId: selectedIds.value[0],
    accountIds: [...selectedIds.value],
    default: draft.value.enabled && draft.value.default === true,
    pointsPerMinute: minutePrice.value,
    minimumBillableSeconds: minimumSeconds.value,
    usdPerUnit: null,
    unit: "seconds",
    groups: [...draft.value.groups],
    languages: draft.value.kind === 'asr' ? [language.value] : split(languages.value),
    voices: draft.value.kind === 'tts' ? split(voices.value) : [],
  }
  validation.value = validateSpeechModels([model], props.model && props.error !== 'draftConflict' ? [props.model] : [])?.key ?? ''
  if (!validation.value && model.pointsPerMinute === 0 && !confirmedFree.value) validation.value = 'zeroConfirm'
  if (!validation.value) emit('save', model)
}

function close() {
  if (!props.saving) emit('close')
}

onMounted(() => {
  if (props.model) void loadCandidates(1)
  else changeCapability()
})
onBeforeUnmount(() => request?.abort())
</script>
