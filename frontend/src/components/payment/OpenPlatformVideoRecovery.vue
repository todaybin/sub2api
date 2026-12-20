<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <section class="space-y-3">
    <h3 class="font-semibold">{{ t('openPlatform.videoTasks') }}</h3>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <DataTable :data="tasks" :columns="columns" :loading="busy">
      <template #cell-external_user_id="{ row }"><span class="whitespace-pre-wrap">{{ row.external_user_id }}</span></template>
      <template #cell-actions="{ row }">
        <button v-if="row.state === 'submitting'" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="open(row)">{{ t('openPlatform.reconcile') }}</button>
      </template>
    </DataTable>
    <div class="flex flex-wrap gap-2">
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="refresh">{{ t('openPlatform.refresh') }}</button>
      <button v-if="tasks.length === 100" type="button" class="btn btn-secondary" :disabled="busy" @click="next">{{ t('openPlatform.next') }}</button>
    </div>
    <BaseDialog :show="!!selected" :title="t('openPlatform.reconcile')" @close="close">
      <form class="space-y-4" @submit.prevent="resolve">
        <p class="text-sm text-gray-500">{{ t('openPlatform.videoReconcileHelp') }}</p>
        <p v-if="dialogError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ dialogError }}</p>
        <label class="block"><span class="input-label">{{ t('openPlatform.resolution') }}</span>
          <select v-model="resolution" class="input">
            <option value="attach">{{ t('openPlatform.attachVideo') }}</option>
            <option value="failed">{{ t('openPlatform.confirmVideoFailed') }}</option>
          </select>
        </label>
        <label v-if="resolution === 'attach'" class="block"><span class="input-label">{{ t('openPlatform.column.task_id') }}</span>
          <input v-model="taskID" class="input" required maxlength="256" />
        </label>
        <label class="block"><span class="input-label">{{ t('openPlatform.reviewReason') }}</span>
          <textarea v-model.trim="reason" class="input" required maxlength="500" rows="3" />
        </label>
        <button type="submit" class="btn btn-primary" :disabled="busy">{{ t('common.confirm') }}</button>
      </form>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'

interface VideoTask {
  reservation_id: string
  task_id?: string
  account_id: number
  external_user_id: string
  state: string
  reserved_points: string
}
const props = defineProps<{ path: string }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const tasks = ref<VideoTask[]>([])
const busy = ref(false)
const error = ref('')
const dialogError = ref('')
const before = ref('')
const selected = ref<VideoTask>()
const resolution = ref('attach')
const taskID = ref('')
const reason = ref('')
const columns = computed(() => ['reservation_id', 'task_id', 'account_id', 'external_user_id', 'state', 'reserved_points', 'actions']
  .map(key => ({ key, label: t('openPlatform.column.' + key) })))

async function load() {
  tasks.value = (await apiClient.get<VideoTask[]>(props.path + '/video-tasks', { params: { before: before.value } })).data
}
async function refresh() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await load() }
  catch (cause) { error.value = cause instanceof Error ? cause.message : t('openPlatform.failed') }
  finally { busy.value = false }
}
function next() {
  before.value = tasks.value.at(-1)?.reservation_id || ''
  return refresh()
}
function open(task: VideoTask) {
  selected.value = task
  resolution.value = 'attach'
  taskID.value = ''
  reason.value = ''
  dialogError.value = ''
}
function close() { if (!busy.value) selected.value = undefined }
async function resolve() {
  if (busy.value || !selected.value) return
  busy.value = true
  dialogError.value = ''
  try {
    await apiClient.post(props.path + '/video-tasks/' + encodeURIComponent(selected.value.reservation_id) + '/resolve', {
      task_id: resolution.value === 'attach' ? taskID.value : '',
      failure_confirmed: resolution.value === 'failed',
      reason: reason.value,
    })
    selected.value = undefined
    emit('changed')
    await load()
  } catch (cause) { dialogError.value = cause instanceof Error ? cause.message : t('openPlatform.failed') }
  finally { busy.value = false }
}
onMounted(refresh)
</script>
