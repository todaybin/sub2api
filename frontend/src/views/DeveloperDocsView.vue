<!-- Copyright (c) 2026 WorkMesh. 保留所有权利。 -->
<template>
  <main class="mx-auto max-w-5xl space-y-6 px-4 py-8 sm:px-6">
    <div class="flex flex-wrap gap-2">
      <router-link to="/" class="btn btn-secondary">{{ t('openPlatform.home') }}</router-link>
      <a v-if="vitePressURL" class="btn btn-secondary" :href="vitePressURL">{{ t('openPlatform.reference') }}</a>
      <a class="btn btn-secondary" href="/open-platform.openapi.json" download>{{ t('openPlatform.download') }}</a>
    </div>
    <article class="prose max-w-none dark:prose-invert" v-html="renderedGuide"></article>
  </main>
</template>

<script setup lang="ts">
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { useI18n } from 'vue-i18n'
import guide from '../../../docs/open-platform.zh.md?raw'

const { t } = useI18n()
const vitePressURL = import.meta.env.VITE_DEVELOPER_DOCS_URL
const renderedGuide = DOMPurify.sanitize(marked.parse(guide, { async: false, gfm: true }))
</script>
