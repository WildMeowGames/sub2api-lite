<template>
  <AppLayout>
    <section class="mx-auto max-w-3xl space-y-5">
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '本机接口' : 'Local endpoint' }}</h2>
        <div class="mt-3 flex items-center gap-3">
          <code class="min-w-0 flex-1 break-all rounded-lg bg-gray-100 px-3 py-2 text-sm dark:bg-dark-800 dark:text-gray-200">{{ endpoint }}</code>
          <button class="btn btn-secondary" @click="copyEndpoint">{{ t('common.copy') }}</button>
        </div>
        <p class="mt-3 text-sm text-gray-500">{{ zh ? '管理页面仅限本机访问。应用调用模型时需提供 API 密钥。' : 'The console is local only. Apps still need an API key to call models.' }}</p>
      </div>
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '上游请求冷却' : 'Upstream cooldowns' }}</h2>
        <p v-if="failed" role="alert" class="my-3 text-sm text-red-600">{{ zh ? '未能加载冷却设置' : 'Could not load cooldown settings' }}</p>
        <form v-for="item in rows" :key="item.code" class="mt-4 flex flex-wrap items-center gap-3 border-t border-gray-100 pt-4 dark:border-dark-700" @submit.prevent="save(item)">
          <label class="flex flex-1 items-center gap-2 whitespace-nowrap text-sm dark:text-gray-200">
            <input v-model="item.enabled" type="checkbox" class="accent-primary-600" />
            {{ item.code === 429 ? (zh ? '限流' : 'Rate limit') : (zh ? '过载' : 'Overload') }} ({{ item.code }})
          </label>
          <label class="flex items-center gap-2 text-sm dark:text-gray-200">
            <input v-model.number="item.value" class="input w-24" :disabled="!item.enabled" type="number" min="1" step="1" required />
            {{ item.code === 429 ? (zh ? '秒' : 'sec') : (zh ? '分钟' : 'min') }}
          </label>
          <button class="btn btn-primary" type="submit" :disabled="item.saving">{{ t('common.save') }}</button>
        </form>
      </div>
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import AppLayout from '@/components/layout/AppLayout.vue'
import { getOverloadCooldownSettings, getRateLimit429CooldownSettings, updateOverloadCooldownSettings, updateRateLimit429CooldownSettings } from '@/api/admin/settings'

const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const app = useAppStore()
const endpoint = window.location.origin + '/v1'
type Cooldown = { code: number; enabled: boolean; value: number; saving: boolean }
const rows = ref<Cooldown[]>([])
const failed = ref(false)

async function copyEndpoint() {
  try {
    await navigator.clipboard.writeText(endpoint)
    app.showSuccess(zh.value ? '已复制接口地址' : 'Endpoint copied')
  } catch {
    app.showError(zh.value ? '请手动复制接口地址' : 'Please copy the address manually')
  }
}

onMounted(async () => {
  try {
    const [rate, overload] = await Promise.all([getRateLimit429CooldownSettings(), getOverloadCooldownSettings()])
    rows.value = [
      { code: 429, enabled: rate.enabled, value: rate.cooldown_seconds, saving: false },
      { code: 529, enabled: overload.enabled, value: overload.cooldown_minutes, saving: false }
    ]
  } catch {
    failed.value = true
  }
})

async function save(item: Cooldown) {
  item.saving = true
  try {
    if (item.code === 429) {
      const result = await updateRateLimit429CooldownSettings({ enabled: item.enabled, cooldown_seconds: item.value })
      item.value = result.cooldown_seconds
    } else {
      const result = await updateOverloadCooldownSettings({ enabled: item.enabled, cooldown_minutes: item.value })
      item.value = result.cooldown_minutes
    }
    app.showSuccess(zh.value ? '已保存' : 'Saved')
  } catch (e) {
    app.showError((e as Error).message || (zh.value ? '保存失败' : 'Could not save'))
  } finally {
    item.saving = false
  }
}
</script>
