<template>
  <header class="glass sticky top-0 z-30 border-b border-gray-200/50 dark:border-dark-700/50">
    <div class="flex h-16 items-center justify-between gap-3 px-4 md:px-6 lg:px-8">
      <div class="flex items-center gap-3">
        <button type="button" class="btn-ghost btn-icon lg:hidden" :aria-label="t('common.toggleMenu')" @click="app.toggleMobileSidebar">
          <Icon name="menu" size="md" />
        </button>
        <h1 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t(String(route.meta.titleKey || 'nav.dashboard')) }}</h1>
      </div>
      <LocaleSwitcher />
    </div>
  </header>
</template>

<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'

const app = useAppStore()
const route = useRoute()
const { t } = useI18n()
</script>
