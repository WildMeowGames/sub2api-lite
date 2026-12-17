<template>
  <AppLayout>
    <section class="mx-auto max-w-3xl space-y-5">
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '全局 HTTP 代理' : 'Global HTTP proxy' }}</h2>
        <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">
          {{ zh ? '所有账号共用，长期有效。两项留空并保存即可恢复直连。' : 'Shared by all accounts with no expiry. Clear both fields and save to connect directly.' }}
        </p>
        <form class="mt-4 grid grid-cols-[minmax(0,1fr)_6.5rem] items-end gap-3 sm:grid-cols-[1fr_7rem_auto]" @submit.prevent="saveProxy">
          <label class="text-sm dark:text-gray-200">{{ zh ? '主机' : 'Host' }}
            <input v-model.trim="host" class="input mt-1" autocomplete="off" placeholder="127.0.0.1" maxlength="255"
              :disabled="!proxyReady || savingProxy" :required="!!port" />
          </label>
          <label class="text-sm dark:text-gray-200">{{ zh ? '端口' : 'Port' }}
            <input v-model.number="port" class="input mt-1" type="number" min="1" max="65535" placeholder="7890"
              :disabled="!proxyReady || savingProxy" :required="!!host" />
          </label>
          <button type="submit" class="btn btn-primary" :disabled="!proxyReady || savingProxy">{{ t('common.save') }}</button>
        </form>
        <p v-if="proxyFailed" role="alert" class="mt-2 text-sm text-red-600">{{ zh ? '无法加载代理设置' : 'Could not load proxy' }}
          <button class="underline" @click="loadProxy">{{ zh ? '重试' : 'Retry' }}</button>
        </p>
        <p v-else class="mt-3 text-xs text-gray-500 dark:text-gray-400">
          {{ zh ? '使用本机代理时，直接运行 Lite 请填 127.0.0.1，通过 Docker Desktop 运行请填 host.docker.internal。' : 'For a proxy on this computer, use 127.0.0.1 when running Lite directly or host.docker.internal when running Lite in Docker Desktop.' }}
        </p>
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
import { workspaceAPI } from '@/api/workspace'
import AppLayout from '@/components/layout/AppLayout.vue'
import { getOverloadCooldownSettings, getRateLimit429CooldownSettings, updateOverloadCooldownSettings, updateRateLimit429CooldownSettings } from '@/api/admin/settings'

const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const app = useAppStore()

type Cooldown = { code: number; enabled: boolean; value: number; saving: boolean }
const rows = ref<Cooldown[]>([])
const failed = ref(false)

const host = ref('')
const port = ref<number | ''>('')
const savingProxy = ref(false)
const proxyReady = ref(false)
const proxyFailed = ref(false)

async function loadProxy() {
  proxyFailed.value = false
  try {
    const endpoint = await workspaceAPI.proxy()
    host.value = endpoint.host
    port.value = endpoint.port || ''
    proxyReady.value = true
  } catch {
    proxyFailed.value = true
  }
}

async function saveProxy() {
  if (!proxyReady.value || savingProxy.value) return
  savingProxy.value = true
  try {
    const result = await workspaceAPI.saveProxy({ host: host.value.trim(), port: Number(port.value) })
    host.value = result.host
    port.value = result.port || ''
    app.showSuccess(zh.value ? '代理设置已保存' : 'Proxy saved')
  } catch {
    app.showError(zh.value ? '保存失败，请检查主机和端口' : 'Could not save. Check host and port.')
  } finally {
    savingProxy.value = false
  }
}

onMounted(loadProxy)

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
