<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <BaseDialog :show="true" :title="t(model ? 'speech.editService' : 'speech.addService')" width="wide" @close="close">
    <form id="speech-service-form" class="space-y-5" @submit.prevent="submit">
      <fieldset :disabled="saving" class="space-y-5">
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block">
            <span class="input-label">{{ t('speech.provider') }}</span>
            <select v-model="provider" class="input" name="provider" @change="changeProvider">
              <option value="" disabled>{{ t('speech.selectProvider') }}</option>
              <option value="aliyun">{{ t('speech.aliyun') }}</option>
              <option value="volcengine">{{ t('speech.volcengine') }}</option>
            </select>
          </label>
          <label v-if="provider" class="block">
            <span class="input-label">{{ t('speech.kind') }}</span>
            <select v-model="capability" class="input" name="capability" @change="changeCapability">
              <option value="" disabled>{{ t('speech.selectCapability') }}</option>
              <option v-for="option in capabilities" :key="option" :value="option">{{ t('speech.' + option) }}</option>
            </select>
          </label>
        </div>
        <template v-if="capability">
          <div class="grid gap-4 sm:grid-cols-2">
            <label v-for="field in fields" :key="field" class="block">
              <span class="input-label">{{ t('speech.' + field) }}</span>
              <input v-model.trim="draft[field]" class="input" :name="field" :disabled="!!model && field === 'id'" maxlength="100" required />
            </label>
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
            <label v-if="provider === 'volcengine'" class="block">
              <span class="input-label">{{ t('speech.resourceId') }}</span>
              <input v-model.trim="draft.resourceId" class="input" maxlength="100" required />
            </label>
            <label v-if="provider === 'aliyun' && draft.kind === 'tts'" class="block">
              <span class="input-label">{{ t('speech.upstreamModel') }}</span>
              <input v-model.trim="draft.upstreamModel" class="input" maxlength="100" required />
            </label>
            <label v-if="draft.kind === 'asr'" class="block">
              <span class="input-label">{{ t('speech.languages') }}</span>
              <select v-model="language" class="input">
                <option v-if="provider === 'volcengine'" value="auto">{{ t('speech.autoLanguage') }}</option>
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
          <div>
            <label class="block">
              <span class="input-label">{{ t('speech.accountSearch') }}</span>
              <input v-model.trim="accountSearch" class="input" maxlength="100" @change="loadAccounts(true)" />
            </label>
            <label class="mt-3 block">
              <span class="input-label">{{ t('speech.accountId') }}</span>
              <select v-model.number="draft.accountId" class="input" name="accountId">
                <option :value="0">{{ t('speech.selectAccount') }}</option>
                <option v-if="draft.accountId && !accounts.some(account => account.id === draft.accountId)" :value="draft.accountId">
                  {{ t('speech.currentAccount', { id: draft.accountId }) }}
                </option>
                <option v-for="account in accounts" :key="account.id" :value="account.id">{{ account.name }}</option>
              </select>
            </label>
            <p v-if="accountError" role="alert" class="input-hint text-red-600">{{ t('speech.accountLoadFailed') }}</p>
            <button v-if="hasMore || accountError" type="button" class="btn btn-secondary btn-sm mt-2" :disabled="accountLoading"
              @click="loadAccounts(false)">{{ t(accountError ? 'speech.retry' : 'speech.more') }}</button>
          </div>
          <label class="block">
            <span class="input-label">{{ t('speech.authorizedGroups') }}</span>
            <select v-model="draft.groups" class="input" multiple name="groups">
              <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
            </select>
          </label>
          <label class="flex items-center gap-2"><input v-model="draft.enabled" type="checkbox" />{{ t('speech.enabled') }}</label>
          <label v-if="minutePrice === 0" class="flex items-center gap-2">
            <input v-model="confirmedFree" type="checkbox" name="confirmedFree" />{{ t('speech.zeroConfirm') }}
          </label>
        </template>
      </fieldset>
      <p v-if="validation || error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('speech.' + (validation || error)) }}</p>
      <button v-if="error === 'configConflict'" type="button" class="btn btn-secondary" @click="emit('refresh')">{{ t('speech.refreshDraft') }}</button>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('speech.cancel') }}</button>
      <button type="submit" form="speech-service-form" class="btn btn-primary" :disabled="saving || !capability || error === 'configConflict'">
        {{ t(error === 'draftConflict' ? 'speech.applyDraft' : 'speech.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { speechAPI, type SpeechAccount, type SpeechKind, type SpeechMode, type SpeechModel, type SpeechProvider } from '@/api/speech'
import { defaultSpeechMinimum, speechMode, validateSpeechModels } from '@/api/speech-config'

const props = defineProps<{ model?: SpeechModel; groups: { id: number; name: string }[]; saving: boolean; error: string }>()
const emit = defineEmits<{ close: []; save: [SpeechModel]; refresh: [] }>()
const { t } = useI18n()
const capabilities = ['realtime_asr', 'single_asr', 'realtime_tts', 'single_tts'] as const
const fields = ['id', 'label', 'version'] as const
const provider = ref<SpeechProvider | ''>(props.model?.provider ?? '')
const capability = ref(props.model ? speechMode(props.model) + '_' + props.model.kind : '')
const draft = ref<SpeechModel>(props.model ? { ...props.model, groups: [...props.model.groups] } : {
  id: '', label: '', version: 'v1', provider: 'aliyun', kind: 'asr', mode: 'realtime', accountId: 0,
  upstreamModel: '', resourceId: '', region: '', groups: [], languages: [], voices: [],
  usdPerUnit: null, unit: 'seconds', enabled: false,
})
const minutePrice = ref<number | string>(props.model?.pointsPerMinute ?? "")
const minimumSeconds = ref<number | string>(props.model?.minimumBillableSeconds ?? defaultSpeechMinimum)
const language = ref(props.model?.languages[0] ?? '')
const languages = ref(props.model?.languages.join(', ') ?? '')
const voices = ref(props.model?.voices.join(', ') ?? '')
const confirmedFree = ref(false)
const validation = ref('')
const accountSearch = ref('')
const accounts = ref<SpeechAccount[]>([])
const page = ref(0)
const hasMore = ref(false)
const accountLoading = ref(false)
const accountError = ref(false)
let request: AbortController | undefined

function changeProvider() {
  draft.value.accountId = 0
  capability.value = ''
  accounts.value = []
  request?.abort()
}

function changeCapability() {
  if (!provider.value || !capability.value) return
  const [mode, kind] = capability.value.split('_') as [SpeechMode, SpeechKind]
  Object.assign(draft.value, {
    provider: provider.value, kind, mode, accountId: 0, resourceId: '', upstreamModel: '',
    region: provider.value === 'aliyun' ? (kind === 'asr' ? 'cn-shanghai' : 'cn-beijing') : '',
    unit: 'seconds',
  })
  language.value = provider.value === 'volcengine' ? 'auto' : 'zh-CN'
  voices.value = ''
  languages.value = ''
  accountSearch.value = ''
  void loadAccounts(true)
}

async function loadAccounts(reset: boolean) {
  if (!provider.value || !capability.value || (!reset && accountLoading.value)) return
  if (reset) {
    request?.abort()
    page.value = 0
    accounts.value = []
    hasMore.value = false
  }
  const current = new AbortController()
  request = current
  accountLoading.value = true
  accountError.value = false
  try {
    const result = await speechAPI.accounts({
      provider: provider.value, kind: draft.value.kind, page: page.value + 1,
      active: true, search: accountSearch.value,
    }, current.signal)
    if (current.signal.aborted) return
    accounts.value.push(...result.items.filter(account => !accounts.value.some(item => item.id === account.id)))
    page.value++
    hasMore.value = result.hasMore
  } catch {
    if (!current.signal.aborted) accountError.value = true
  } finally {
    if (request === current) accountLoading.value = false
  }
}

function split(value: string) {
  return [...new Set(value.split(/[,，]/).map(item => item.trim()).filter(Boolean))]
}

function submit() {
  if (props.saving || !capability.value || props.error === 'configConflict') return
  if (typeof minutePrice.value !== "number" || typeof minimumSeconds.value !== "number") {
    validation.value = typeof minutePrice.value !== "number" ? "configPrice" : "configMinimum"
    return
  }
  const model: SpeechModel = {
    ...draft.value,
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

onMounted(() => { if (props.model) void loadAccounts(true) })
onBeforeUnmount(() => request?.abort())
</script>
