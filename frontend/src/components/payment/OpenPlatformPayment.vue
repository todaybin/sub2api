<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <div class="space-y-4">
    <div v-if="payment.provider === 'stripe'" ref="mount" class="min-h-40"></div>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <button type="button" class="btn btn-primary" :disabled="busy || !ready" @click="pay">
      {{ t(busy ? 'common.processing' : 'openPlatform.pay') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { invokeWechatJsapiPayment } from './wechatJsapi'
import type { WechatJSAPIPayload } from '@/types/payment'
import type { Stripe, StripeElements, StripePaymentElement } from '@stripe/stripe-js'

interface Payment {
  provider: string
  client_secret: string
  jsapi?: WechatJSAPIPayload
  publishable_key?: string
  intent_id?: string
  currency?: string
  country_code?: string
  payment_env?: string
}
const props = defineProps<{ payment: Payment; returnURL: string }>()
const emit = defineEmits<{ paid: [] }>()
const { t, locale } = useI18n()
const mount = ref<HTMLElement>()
const busy = ref(false)
const ready = ref(false)
const error = ref('')
let stripe: Stripe | null = null
let elements: StripeElements | undefined
let element: StripePaymentElement | undefined
let disposed = false

onMounted(async () => {
  try {
    if (props.payment.provider === 'stripe') {
      const { loadStripe } = await import('@stripe/stripe-js/pure')
      if (disposed) return
      stripe = await loadStripe(props.payment.publishable_key || '')
      if (disposed) return
      if (!stripe || !mount.value) throw new Error(t('payment.stripeLoadFailed'))
      elements = stripe.elements({ clientSecret: props.payment.client_secret })
      element = elements.create('payment', { layout: 'tabs' })
      element.on('ready', () => { ready.value = true })
      element.mount(mount.value)
    } else {
      ready.value = true
    }
  } catch (cause) {
    if (!disposed) error.value = cause instanceof Error ? cause.message : t('openPlatform.failed')
  }
})
onUnmounted(() => {
  disposed = true
  element?.destroy()
})

async function pay() {
  if (busy.value || !ready.value) return
  busy.value = true
  error.value = ''
  try {
    if (props.payment.provider === 'stripe') {
      if (!stripe || !elements) return
      const result = await stripe.confirmPayment({
        elements,
        confirmParams: { return_url: props.returnURL },
        redirect: 'if_required',
      })
      if (result.error) throw new Error(result.error.message)
      emit('paid')
    } else if (props.payment.jsapi) {
      const result = await invokeWechatJsapiPayment({ ...props.payment.jsapi })
      if (String(result.err_msg || '').endsWith(':ok')) emit('paid')
      else if (!String(result.err_msg || '').endsWith(':cancel')) throw new Error(t('openPlatform.failed'))
    } else if (props.payment.provider === 'airwallex') {
      const airwallex = await import('@airwallex/components-sdk')
      if (disposed) return
      const result = await airwallex.init({
        env: props.payment.payment_env === 'prod' ? 'prod' : 'demo',
        enabledElements: ['payments'],
        locale: locale.value.startsWith('zh') ? 'zh' : 'en',
      })
      if (disposed) return
      if (!result.payments) throw new Error(t('payment.airwallexLoadFailed'))
      const target = result.payments.redirectToCheckout({
        intent_id: props.payment.intent_id || '',
        client_secret: props.payment.client_secret,
        currency: props.payment.currency || 'CNY',
        country_code: props.payment.country_code || 'CN',
        successUrl: props.returnURL,
      })
      if (typeof target === 'string' && target) window.location.assign(target)
    }
  } catch (cause) {
    if (!disposed) error.value = cause instanceof Error ? cause.message : t('openPlatform.failed')
  } finally {
    busy.value = false
  }
}
</script>
