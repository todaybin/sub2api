<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <BaseDialog :show="true" :title="t(account ? 'admin.accounts.editAccount' : 'admin.accounts.createAccount')"
    width="wide" @close="close">
    <form id="speech-account-form" class="space-y-5" @submit.prevent="save">
      <fieldset :disabled="saving" class="space-y-5">
        <label class="block">
          <span class="input-label">{{ t('admin.accounts.columns.name') }}</span>
          <input v-model.trim="name" class="input" required maxlength="100" />
        </label>
        <div>
          <span class="input-label">{{ t('speech.provider') }}</span>
          <div class="flex flex-wrap gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-700">
            <button v-for="option in providers" :key="option" type="button"
              class="flex-1 rounded-md px-3 py-2 text-sm font-medium"
              :class="provider === option ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-600 dark:text-primary-300' : 'text-gray-600 dark:text-gray-300'"
              :aria-pressed="provider === option" :disabled="!!account" @click="selectProvider(option)">
              {{ t('speech.' + option) }}
            </button>
          </div>
        </div>
        <label v-if="provider === 'aliyun'" class="block">
          <span class="input-label">{{ t('speech.kind') }}</span>
          <select v-model="kind" name="kind" class="input" :disabled="!!account" @change="clearCredentials">
            <option value="asr">{{ t('speech.asr') }}</option>
            <option value="tts">{{ t('speech.aliyunTts') }}</option>
          </select>
        </label>
        <label v-if="provider === 'aliyun' && kind === 'asr'" class="block">
          <span class="input-label">{{ t('speech.engine') }}</span>
          <select v-model="engine" name="engine" class="input" :disabled="!!account" @change="clearCredentials">
            <option value="dashscope">{{ t('speech.dashscopeAsr') }}</option>
            <option value="nls">{{ t('speech.aliyunAsr') }}</option>
          </select>
        </label>
        <div class="space-y-4">
          <p v-if="account" class="input-hint">{{ t('speech.keepCredentials') }}</p>
          <div v-for="field in credentialFields" :key="field.key">
            <label class="block">
              <span class="input-label">{{ t('speech.' + field.label) }}</span>
              <input v-model.trim="credentials[field.key]" :name="field.key" type="password"
                autocomplete="new-password" class="input" :required="!account" maxlength="1024"
                :aria-describedby="field.help ? 'speech-help-' + field.key : undefined" />
            </label>
            <p v-if="field.help" :id="'speech-help-' + field.key" class="input-hint">
              {{ t('speech.' + field.help.hint) }}
              <a :href="field.help.url" target="_blank" rel="noopener noreferrer"
                class="text-primary-600 underline hover:no-underline dark:text-primary-400">{{ t('speech.' + field.help.link) }}</a>
            </p>
          </div>
          <div v-if="provider === 'aliyun' && (kind === 'tts' || engine === 'dashscope')">
            <label class="block">
              <span class="input-label">{{ t(engine === 'dashscope' && kind === 'asr' ? 'speech.workspaceIdRequired' : 'speech.workspaceId') }}</span>
              <input v-model.trim="workspace" name="workspace_id" class="input" :required="kind === 'asr' && engine === 'dashscope'" maxlength="80"
                pattern="[a-zA-Z0-9\-]+" aria-describedby="speech-help-workspace-id" />
            </label>
            <p id="speech-help-workspace-id" class="input-hint">
              {{ t(engine === 'dashscope' && kind === 'asr' ? 'speech.dashscopeWorkspaceHint' : 'speech.workspaceIdHint') }}
              <a href="https://bailian.console.aliyun.com/settings/workspace" target="_blank" rel="noopener noreferrer"
                class="text-primary-600 underline hover:no-underline dark:text-primary-400">{{ t('speech.workspaceIdLink') }}</a>
            </p>
          </div>
        </div>
      </fieldset>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('speech.cancel') }}</button>
      <button type="submit" form="speech-account-form" class="btn btn-primary" :disabled="saving">{{ t('speech.save') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { speechAPI, type SpeechAccount, type SpeechAccountInput, type SpeechKind, type SpeechProvider, type SpeechEngine } from '@/api/speech'

const props = defineProps<{ account?: SpeechAccount }>()
const emit = defineEmits<{ close: []; saved: [SpeechAccount]; busy: [boolean] }>()
const { t } = useI18n()
const providers = ['aliyun', 'volcengine'] as const
const provider = ref<SpeechProvider>(props.account?.provider ?? 'aliyun')
const kind = ref<SpeechKind>(props.account?.kinds[0] ?? 'asr')
const engine = ref<SpeechEngine>(props.account ? props.account.engine ?? 'nls' : 'dashscope')
const name = ref(props.account?.name ?? '')
const workspace = ref(props.account?.workspace_id ?? '')
const credentials = reactive({ api_key: '', app_key: '', access_key_id: '', access_key_secret: '' })
const saving = ref(false)
const error = ref('')
let request: { payload: SpeechAccountInput; key: string } | undefined

const credentialFields = computed<{
  key: keyof typeof credentials
  label: string
  help?: { hint: string; link: string; url: string }
}[]>(() => {
  if (provider.value === 'volcengine') {
    return [{
      key: 'api_key', label: 'apiKey',
      help: { hint: 'volcengineApiKeyHint', link: 'volcengineApiKeyLink', url: 'https://console.volcengine.com/speech/new/setting/apikeys?projectName=default' },
    }]
  }
  if (kind.value === 'tts' || engine.value === 'dashscope') {
    return [{
      key: 'api_key', label: 'dashScopeKey',
      help: { hint: 'dashScopeKeyHint', link: 'dashScopeKeyLink', url: 'https://bailian.console.aliyun.com/cn-beijing/settings/api-key' },
    }]
  }
  return [
    {
      key: 'app_key', label: 'appKey',
      help: { hint: 'nlsAppKeyHint', link: 'nlsProjectsLink', url: 'https://nls-portal.console.aliyun.com/applist' },
    },
    {
      key: 'access_key_id', label: 'accessKeyId',
      help: { hint: 'nlsAccessKeyHint', link: 'nlsAccessKeyLink', url: 'https://ram.console.aliyun.com/users' },
    },
    { key: 'access_key_secret', label: 'accessKeySecret' },
  ]
})

function clearCredentials() {
  Object.assign(credentials, { api_key: '', app_key: '', access_key_id: '', access_key_secret: '' })
  workspace.value = ''
  error.value = ''
}

function selectProvider(value: SpeechProvider) {
  if (provider.value === value) return
  provider.value = value
  kind.value = 'asr'
  clearCredentials()
}

function close() {
  if (!saving.value) emit('close')
}

async function save() {
  if (saving.value) return
  const payload: SpeechAccountInput = { name: name.value, provider: provider.value, kind: kind.value }
  if (provider.value === 'aliyun' && kind.value === 'asr') payload.engine = engine.value
  if (!payload.name || (!props.account && credentialFields.value.some(({ key }) => !credentials[key]))) {
    error.value = t('speech.accountCredentialsInvalid')
    return
  }
  for (const { key } of credentialFields.value) {
    if (credentials[key]) payload[key] = credentials[key]
  }
  if (provider.value === 'aliyun' && (kind.value === 'tts' || engine.value === 'dashscope') && workspace.value !== (props.account?.workspace_id ?? '')) {
    payload.workspace_id = workspace.value
  }
  if (props.account) payload.expected_version = props.account.version
  if (!request || JSON.stringify(request.payload) !== JSON.stringify(payload)) {
    const bytes = crypto.getRandomValues(new Uint8Array(16))
    request = { payload, key: Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('') }
  }
  saving.value = true
  emit('busy', true)
  error.value = ''
  try {
    emit('saved', await speechAPI.saveAccount(payload, request.key, props.account?.id))
  } catch (err) {
    const message = (err as { message?: string }).message
    error.value = t(message === 'SPEECH_ACCOUNT_CONFLICT' ? 'speech.accountConflict'
      : message === 'SPEECH_CREDENTIALS_INVALID' ? 'speech.accountCredentialsInvalid' : 'speech.accountSaveFailed')
  } finally {
    saving.value = false
    emit('busy', false)
  }
}
</script>
