<!-- 版权所有 (c) 2026 WorkMesh。保留所有权利。 -->
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { apiClient } from '@/api/client'
import { isTotp2FARequired, type LoginResponse } from '@/api'

const router = useRouter()
const auth = useAuthStore()
const message = ref('正在验证 ZoomTK 平台授权…')
const temp = ref('')
const otp = ref('')
const busy = ref(true)

onMounted(async () => {
  const query = new URLSearchParams(location.search)
  history.replaceState(history.state, '', location.pathname)
  try {
    if (query.has('error') || query.getAll('state').length !== 1 || query.getAll('code').length !== 1) {
      message.value = '未完成授权，请重新登录。'
      return
    }
    const { data } = await apiClient.post<LoginResponse>('/auth/platform/complete', {
      code: query.get('code'), state: query.get('state')
    })
    if (isTotp2FARequired(data)) {
      if (!data.temp_token) throw new Error('缺少二步登录凭据')
      temp.value = data.temp_token
      message.value = '请输入验证器中的六位动态码。'
      return
    }
    auth.acceptPlatformLogin(data)
    await router.replace('/open-platform')
  } catch {
    message.value = '平台登录已失效或账号不可用，请重新登录。'
  } finally {
    busy.value = false
  }
})

async function verify() {
  if (busy.value) return
  busy.value = true
  try {
    await auth.login2FA(temp.value, otp.value)
    await router.replace('/open-platform')
  } catch {
    message.value = '验证失败，请检查动态码或重新登录。'
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <main class="mx-auto max-w-md space-y-5 px-6 py-20 text-center">
    <h1 class="text-2xl font-semibold">ZoomTK 平台登录</h1>
    <p role="status">{{ message }}</p>
    <form v-if="temp" class="space-y-4" @submit.prevent="verify">
      <input v-model="otp" required class="input" aria-label="动态码" autocomplete="one-time-code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" />
      <button type="submit" class="btn btn-primary" :disabled="busy">验证并登录</button>
    </form>
    <router-link v-if="!busy" to="/login" class="text-primary-600">返回登录</router-link>
  </main>
</template>
