<template>
  <AppLayout>
    <header class="mb-5">
      <h1 class="text-xl font-semibold text-gray-900 dark:text-white">自动登录</h1>
      <p class="mt-1.5 text-sm text-gray-500 dark:text-gray-400">选择账号后批量登录，后台自动处理。已登录、已确认封禁或需二验的账号会自动跳过。</p>
    </header>
    <WriteRecovery />
    <PurchaseBooks section="stock" />
  </AppLayout>
</template>

<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import PurchaseBooks from './PurchaseBooks.vue'
import WriteRecovery from './WriteRecovery.vue'
</script>
