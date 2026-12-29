<script setup lang="ts">
import { onMounted } from 'vue'

onMounted(() => {
  window.location.replace('https://platform.zoomtk.com/page/developer-platform.html#register')
})
</script>

<template>
  <main class="mx-auto max-w-xl px-6 py-20 text-center">
    <h1 class="text-2xl font-semibold">正在前往账号注册页</h1>
    <p class="mt-4 text-gray-500">注册后返回此站，通过 OAuth2/OIDC 授权登录。</p>
    <a class="mt-6 inline-block text-primary-600 underline" href="https://platform.zoomtk.com/page/developer-platform.html#register">继续前往平台</a>
  </main>
</template>
