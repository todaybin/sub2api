<!-- 版权所有 (c) 2026 WorkMesh。保留所有权利。 -->
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { apiClient } from '@/api/client'
import { isTotp2FARequired, type LoginResponse } from '@/api'

const router = useRouter()
const auth = useAuthStore()
const message = ref('正在验证 OAuth2/OIDC 授权…')
const temp = ref('')
const otp = ref('')
const busy = ref(true)

const central = location.pathname === '/auth/ucenter/callback'
const query = new URLSearchParams(location.search)
const consent = ref<{store:string;client:string;csrf:string}|null>(null)
const confirmLink = ref(false)
const platformLink = central && query.getAll('state').length === 1 && /^pl_link_[A-Za-z0-9_-]{35}$/.test(query.get('state') ?? '')
function returnToPlatform(result: 'complete' | 'cancel' | 'retry') {
  // 只回到固定授权页，原始请求留在发起授权的浏览器标签页。
  location.replace('https://platform.zoomtk.com/openapi/v2/authorize?login=1#link=' + result)
}
onMounted(async () => {
  history.replaceState(history.state, '', location.pathname)
  if (query.has('error')) {
    await cancel()
    return
  }
  if (central && query.getAll('code').length===1 && query.getAll('state').length===1) {
    confirmLink.value = true
    busy.value = false
    message.value = '确认使用当前统一账号关联个人 AI 服务。已有账号将保留原编号和余额，新用户将开通个人账号。'
    return
  }
  await complete()
})
async function cancel() {
  if (platformLink) return returnToPlatform('cancel')
  busy.value = true
  confirmLink.value = false
  message.value = '已取消授权。'
  try {
    const { data } = await apiClient.post<{ redirect: string }>('/open-platform/oauth/cancel', {})
    if (data.redirect && new URL(data.redirect).protocol === 'https:') location.replace(data.redirect)
  } catch {
    message.value = '已取消授权，请返回原页面。'
  } finally {
    busy.value = false
  }
}

async function complete() {
  busy.value = true
  confirmLink.value = false
  try {
    if (query.has('error') || query.getAll('state').length !== 1 || query.getAll('code').length !== 1) {
      message.value = '未完成授权，请重新登录。'
      return
    }
    const { data } = await apiClient.post<LoginResponse | {ucenter_url:string}>(central ? '/auth/ucenter/complete' : '/auth/platform/complete', {
      code: query.get('code'), state: query.get('state'), ...(central ? {accepted:true}: {})
    })
    if ('ucenter_url' in data) {
      const target = new URL(data.ucenter_url)
      if (target.origin !== 'https://ucenter.zoomtk.com' || target.pathname !== '/oauth/authorize') throw Error()
      location.replace(target.href)
      return
    }
    if (isTotp2FARequired(data)) {
      if (!data.temp_token) throw new Error('缺少二步登录凭据')
      temp.value = data.temp_token
      message.value = '请输入验证器中的六位动态码。'
      return
    }
    auth.acceptPlatformLogin(data)
    await finish()
  } catch (error) {
    const failure = error as { reason?: string }
    message.value = failure.reason === 'UCENTER_ACCOUNT_PENDING'
      ? '模型账号正在同步，请稍后重新发起授权。'
      : failure.reason === 'UCENTER_IDENTITY_CONFLICT'
        ? '统一账号与历史账号不一致，请核对登录账号或联系管理员。'
        : '平台登录已失效或账号不可用，请重新登录。'
  } finally {
    busy.value = false
  }
}
async function finish() {
  if (platformLink) return returnToPlatform('complete')
  if (central) {
    const { data } = await apiClient.get<{pending:boolean;store:string;client:string;csrf:string}>('/open-platform/oauth/consent')
    if (data.pending) {
      consent.value = data
      temp.value = ''
      message.value = '授权该商城管理您名下全部开放平台应用，包括新增应用、绑定专属模型分组、签发及吊销密钥、充值查账、管理回调和划拨子账户积分。管理权限最长一小时，绑定助手后专用密钥持续有效。'
      return
    }
  }
  await router.replace(sessionStorage.getItem('pendingWallet') ? '/open-platform/wallets' : '/open-platform')
}
async function decide(approve:boolean) {
  busy.value = true
  try {
    const {data} = await apiClient.post<{redirect:string}>('/open-platform/oauth/consent',{approve,csrf:consent.value?.csrf})
    if (new URL(data.redirect).protocol !== 'https:') throw Error()
    location.replace(data.redirect)
  } catch {
    message.value='授权已失效，请返回商城重试'
    consent.value=null
  } finally { busy.value=false }
}

async function verify() {
  if (busy.value) return
  busy.value = true
  try {
    await auth.login2FA(temp.value, otp.value)
    await finish()
  } catch {
    message.value = '验证失败，请检查动态码或重新登录。'
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <main class="mx-auto max-w-md space-y-5 px-6 py-20 text-center">
    <h1 class="text-2xl font-semibold">统一账号登录</h1>
    <p role="status">{{ message }}</p>
    <button v-if="confirmLink" :disabled="busy" class="btn btn-primary" @click="complete">同意并继续</button>
    <button v-if="confirmLink" :disabled="busy" class="btn" @click="cancel">取消</button>
    <button v-if="platformLink && !confirmLink && !busy" class="btn" @click="returnToPlatform('retry')">返回授权页</button>
    <section v-if="consent" class="space-y-4">
      <h2>{{ consent.client }} · {{ consent.store }}</h2>
      <p>当前 AI 账号 #{{ auth.user?.id }}</p>
      <button class="btn btn-primary" :disabled="busy" @click="decide(true)">同意授权</button>
      <button class="btn" :disabled="busy" @click="decide(false)">拒绝</button>
    </section>
    <form v-if="temp" class="space-y-4" @submit.prevent="verify">
      <input v-model="otp" required class="input" aria-label="动态码" autocomplete="one-time-code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" />
      <button type="submit" class="btn btn-primary" :disabled="busy">验证并登录</button>
    </form>
    <router-link v-if="!busy && !consent && !confirmLink" to="/login" class="text-primary-600">返回登录</router-link>
  </main>
</template>
