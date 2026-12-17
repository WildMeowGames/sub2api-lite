<script setup lang="ts">
import { onMounted, watchEffect } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import Toast from '@/components/common/Toast.vue'

const route = useRoute()
const appStore = useAppStore()
const { t } = useI18n()

watchEffect(() => {
  document.title = t(String(route.meta.titleKey || 'nav.dashboard')) + ' · Sub2API Lite'
})

onMounted(() => {
  void appStore.fetchPublicSettings()
})
</script>

<template>
  <RouterView />
  <Toast />
</template>
