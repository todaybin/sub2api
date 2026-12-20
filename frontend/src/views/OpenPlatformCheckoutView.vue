<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <main class="mx-auto flex min-h-screen max-w-lg flex-col justify-center px-4 py-8">
    <section class="card space-y-5 p-6">
      <h1 class="text-xl font-semibold">{{ t('openPlatform.checkout') }}</h1>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="loading" role="status">{{ t('common.loading') }}</p>
      <template v-if="order">
        <div class="space-y-1">
          <h2 class="font-medium">{{ order.package_name }}</h2>
          <p class="text-2xl font-semibold">{{ order.pay_amount }} {{ order.currency }}</p>
          <p>{{ order.points }} {{ t('openPlatform.points') }}</p>
          <p v-if="order.credited_at" role="status">{{ t('openPlatform.credited') }}</p>
          <p v-else role="status">{{ t('openPlatform.orderStatus.' + order.status) }}</p>
        </div>
        <img v-if="qrImage && pending" :src="qrImage" :alt="t('payment.qr.scanToPay')" class="mx-auto h-56 w-56" />
        <a v-if="payURL && pending" :href="payURL" class="btn btn-primary" rel="noreferrer">{{ t('openPlatform.pay') }}</a>
        <a v-if="order.oauth_url && pending" :href="order.oauth_url" class="btn btn-primary">{{ t('openPlatform.pay') }}</a>
        <OpenPlatformPayment v-if="pending && (order.payment?.client_secret || order.payment?.jsapi)"
          :key="order.payment.client_secret || order.payment.jsapi?.package" :payment="order.payment" :return-u-r-l="returnURL" @paid="checkPayment" />
        <p v-if="pending && !qrImage && !payURL && !order.payment?.client_secret && !order.payment?.jsapi && !order.oauth_url">{{ t('openPlatform.waitingCheckout') }}</p>
        <button v-if="!order.credited_at" type="button" class="btn btn-secondary" :disabled="loading" @click="checkPayment">
          {{ t('openPlatform.verify') }}
        </button>
      </template>
    </section>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import QRCode from 'qrcode'
import { buildApiUrl } from '@/api/url'
import { sanitizeUrl } from '@/utils/url'
import OpenPlatformPayment from '@/components/payment/OpenPlatformPayment.vue'
import type { WechatJSAPIPayload } from '@/types/payment'

interface Checkout {
  package_name: string
  pay_amount: string
  currency: string
  points: string
  status: string
  expires_at: string
  credited_at?: string
  oauth_url?: string
  payment?: { provider: string; client_secret: string; jsapi?: WechatJSAPIPayload; pay_url?: string; qr_code?: string; publishable_key?: string; intent_id?: string; currency?: string; country_code?: string; payment_env?: string }
}

const route = useRoute()
const { t } = useI18n()
const order = ref<Checkout>()
const qrImage = ref('')
const error = ref('')
const loading = ref(false)
const ticket = typeof route.query.ticket === 'string' ? route.query.ticket : ''
const wechatResume = new URLSearchParams(route.hash.slice(1)).get('wechat_resume_token') || ''
const returnURL = window.location.origin + '/open-platform/checkout?ticket=' + encodeURIComponent(ticket)
const payURL = computed(() => sanitizeUrl(order.value?.payment?.pay_url || ''))
const pending = computed(() => order.value?.status === 'PENDING' && Date.parse(order.value.expires_at) > Date.now())
const controller = new AbortController()
let timer: ReturnType<typeof setTimeout> | undefined
let currentQRCode = ''

async function load(verify = false) {
  if (loading.value || controller.signal.aborted) return
  loading.value = true
  try {
    const result = await fetch(buildApiUrl('/open-platform/public/checkout/resolve'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ticket, verify, wechat_resume_token: wechatResume || undefined }),
      credentials: 'omit',
      referrerPolicy: 'no-referrer',
      signal: controller.signal,
    })
    const payload = await result.json()
    if (!result.ok || payload.code !== 0) throw new Error(payload.message)
    order.value = payload.data
    error.value = ''
    const code = order.value?.payment?.qr_code || ''
    if (code !== currentQRCode) {
      qrImage.value = code ? await QRCode.toDataURL(code, { width: 256 }) : ''
      currentQRCode = code
    }
  } catch (cause) {
    if (!controller.signal.aborted) error.value = cause instanceof Error ? cause.message : t('openPlatform.failed')
  } finally {
    loading.value = false
  }
}

async function checkPayment() {
  await load(true)
  if (!controller.signal.aborted && !timer && (pending.value || ['PAID', 'RECHARGING'].includes(order.value?.status || ''))) timer = setTimeout(poll, 5000)
}

async function poll() {
  timer = undefined
  await load()
  if (!controller.signal.aborted && (!order.value || pending.value || ['PAID', 'RECHARGING'].includes(order.value.status))) {
    timer = setTimeout(poll, 5000)
  }
}

let referrerMeta: HTMLMetaElement | undefined
let previousReferrerPolicy: string | null = null
let createdReferrerMeta = false
onMounted(() => {
  referrerMeta = document.querySelector<HTMLMetaElement>('meta[name="referrer"]') || undefined
  if (!referrerMeta) {
    referrerMeta = document.createElement('meta')
    referrerMeta.name = 'referrer'
    document.head.append(referrerMeta)
    createdReferrerMeta = true
  } else {
    previousReferrerPolicy = referrerMeta.getAttribute('content')
  }
  referrerMeta.content = 'no-referrer'
  void poll()
})
onUnmounted(() => {
  controller.abort()
  clearTimeout(timer)
  if (createdReferrerMeta) referrerMeta?.remove()
  else if (previousReferrerPolicy === null) referrerMeta?.removeAttribute('content')
  else referrerMeta?.setAttribute('content', previousReferrerPolicy)
})
</script>
