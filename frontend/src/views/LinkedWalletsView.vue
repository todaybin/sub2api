<!-- 版权所有 (c) 2026 WorkMesh。保留所有权利。 -->
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiClient } from '@/api/client'
import { buildApiUrl } from '@/api/url'
import { useAuthStore } from '@/stores/auth'

type Wallet = { app_id:number; app:string; account_no:string; available:string; grant_id:number; cap:string; spent:string; expires_at:string }
type Entry = { id:number; kind:string; amount:string; created_at:string }
type Request = { app:string; account_no:string; delegated:boolean; code?:string }
const auth = useAuthStore()
const ticket = location.hash.slice(1)
if (/^wlt_[0-9a-f]{64}$/.test(ticket)) {
  sessionStorage.setItem('pendingWallet',ticket)
  history.replaceState(history.state,'',location.pathname)
}
const pending = ref(sessionStorage.getItem('pendingWallet'))
const wallets = ref<Wallet[]>([])
const consent = ref<Request>()
const cap = ref('')
const ledger = ref<Entry[]>([])
const selected = ref(0)
const busy = ref(false)
const message = ref('')
const base = '/user/open-platform'

async function run(action:()=>Promise<void>){
  if(busy.value)return
  busy.value=true
  message.value=''
  try { await action() }
  catch { message.value='操作未完成。请核对积分限额、关联链接有效期，并使用统一账号重新登录。' }
  finally { busy.value=false }
}
async function reload(){
  wallets.value=(await apiClient.get<Wallet[]>(base+'/wallets')).data
}
function clearRequest(){
  pending.value=null
  sessionStorage.removeItem('pendingWallet')
}
async function confirmWallet(approve:boolean){
  consent.value=(await apiClient.post<Request>(base+'/wallet-consent',{ticket:pending.value,approve,cap:cap.value})).data
  if(approve) clearRequest()
}
function showLedger(app:number,before=0){
  run(async()=>{
    const rows=(await apiClient.get<Entry[]>(base+'/wallets/'+app+'/ledger',{params:{before}})).data
    selected.value=app
    ledger.value=before?[...ledger.value,...rows]:rows
  })
}
function revoke(id:number){
  run(async()=>{
    await apiClient.delete(base+'/wallet-grants/'+id)
    await reload()
    message.value='授权已撤销。已开始的调用仍按实际用量结算。'
  })
}
onMounted(()=>{
  if(auth.isAuthenticated) run(async()=>{
    await reload()
    if(pending.value) await confirmWallet(false)
  })
})
</script>

<template>
  <main class="mx-auto max-w-3xl space-y-6 px-5 py-10 text-gray-900 dark:text-gray-100">
    <router-link v-if="auth.isAuthenticated" to="/dashboard" class="text-primary-600">返回个人中心</router-link>
    <h1 class="text-2xl font-bold">应用钱包</h1>
    <p v-if="message" role="status">{{message}}</p>
    <a v-if="!auth.isAuthenticated || (pending && !consent && !busy)" class="btn btn-primary" :href="buildApiUrl('/auth/platform/start')">使用统一账号登录</a>
    <section v-if="pending && consent" class="card space-y-4 p-5">
      <h2 class="font-semibold">关联「{{consent.app}}」的会员钱包</h2>
      <p>统一账号 {{consent.account_no}} 将看到该应用的原钱包和历史流水。请仅确认您本人发起的请求。</p>
      <template v-if="consent.delegated">
        <p>授权该应用后端查看余额、模型和本钱包用量，并在 30 天内调用对话和 Responses 接口。费用从本应用子钱包扣除，可随时撤销。再次授权会替换原授权并重新计算限额。</p>
        <label>本次授权的累计消费上限（积分）<input v-model="cap" inputmode="decimal" class="input" /></label>
      </template>
      <p v-else>本次仅关联钱包。商城内的调用仍按店铺设置结算。</p>
      <button class="btn btn-primary" :disabled="busy || (consent.delegated && !cap)" @click="run(()=>confirmWallet(true))">确认并生成关联码</button>
      <button class="btn btn-secondary" @click="clearRequest">取消</button>
    </section>
    <section v-if="consent?.code" class="card space-y-3 p-5">
      <p>请在发起申请的会员账户中粘贴以下一次性关联码，完成后刷新本页。请勿转发。</p>
      <code class="block select-all break-all">{{consent.code}}</code>
      <button class="btn btn-secondary" @click="run(reload)">刷新钱包</button>
    </section>
    <p v-if="auth.isAuthenticated && !busy && !wallets.length && !pending">暂无已关联钱包。请在原应用发起关联。</p>
    <section v-for="w in wallets" :key="w.app_id" class="card space-y-3 p-5">
      <h2 class="text-lg font-semibold">{{w.app}} · {{w.account_no}}</h2>
      <p>可用 {{w.available}} 积分</p>
      <template v-if="w.grant_id">
        <p>已使用 {{w.spent}} / {{w.cap}} 积分，授权至 {{new Date(w.expires_at).toLocaleString()}}</p>
        <button class="btn btn-secondary" :disabled="busy" @click="revoke(w.grant_id)">撤销授权</button>
      </template>
      <button class="btn btn-secondary" :disabled="busy" @click="showLedger(w.app_id)">查看流水</button>
      <div v-if="selected===w.app_id">
        <p v-if="!ledger.length">暂无流水</p>
        <p v-for="entry in ledger" :key="entry.id">{{new Date(entry.created_at).toLocaleString()}} · {{entry.kind}} · {{entry.amount}}</p>
        <button v-if="ledger.length && ledger.length % 100===0" :disabled="busy" @click="showLedger(w.app_id,ledger[ledger.length-1].id)">更多</button>
      </div>
    </section>
  </main>
</template>
