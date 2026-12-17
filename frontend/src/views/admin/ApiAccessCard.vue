<template>
  <section class="card p-4 sm:px-5" aria-labelledby="api-access">
    <div class="mb-3 flex items-center justify-between">
      <h2 id="api-access" class="flex items-center gap-2 font-semibold text-gray-900 dark:text-white">
        <Icon name="key" size="sm" class="text-primary-500" />
        {{ zh ? 'API 接入' : 'API access' }}
      </h2>
      <button type="button" class="text-xs font-medium text-gray-500 hover:text-red-600 disabled:opacity-50 dark:text-gray-400"
        :disabled="!masked || busy" @click="confirmReset = true">{{ zh ? '重置密钥' : 'Reset key' }}</button>
    </div>
    <div class="grid gap-3 md:grid-cols-2">
      <div v-for="field in fields" :key="field.id" class="flex min-w-0 items-center gap-2 rounded-lg bg-gray-50 py-2 pl-3 pr-2 dark:bg-dark-900">
        <span class="shrink-0 text-xs text-gray-500 dark:text-gray-400">{{ field.label }}</span>
        <code class="min-w-0 flex-1 break-all text-xs text-gray-900 dark:text-gray-100 sm:text-sm">{{ field.value }}</code>
        <button v-if="field.id === 'key' && failed" class="text-sm text-primary-600" @click="load">{{ zh ? '重试' : 'Retry' }}</button>
        <button v-else class="inline-flex shrink-0 items-center gap-1 rounded-md border border-gray-200 bg-white px-2 py-1 text-xs font-medium text-gray-700 hover:text-primary-600 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
          :aria-label="t('common.copy') + field.label" :disabled="busy || (field.id === 'key' && !masked)" @click="copy(field.id)">
          <Icon name="copy" size="xs" />{{ t('common.copy') }}
        </button>
      </div>
    </div>
    <ConfirmDialog :show="confirmReset" :danger="true" :title="zh ? '重置 API 密钥？' : 'Reset API key?'"
      :message="zh ? '旧密钥将立即失效。请在所有客户端更新密钥，历史用量会保留。' : 'The old key will stop working immediately. Update all clients with the new key. Usage history will be preserved.'"
      :confirm-text="zh ? '确认重置' : 'Reset key'" @cancel="confirmReset = false" @confirm="reset" />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { workspaceAPI } from '@/api/workspace'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const app = useAppStore()
const endpoint = window.location.origin + '/v1'
const masked = ref('')
const busy = ref(false)
const failed = ref(false)
const confirmReset = ref(false)
const fields = computed(() => [
  { id: 'endpoint', label: zh.value ? '接口地址' : 'Base URL', value: endpoint },
  { id: 'key', label: zh.value ? '密钥' : 'API key', value: masked.value || (failed.value ? (zh.value ? '加载失败' : 'Unavailable') : '…') }
])

async function load() {
  failed.value = false
  try {
    masked.value = (await workspaceAPI.access()).masked_key
  } catch {
    failed.value = true
  }
}

async function copy(id: string) {
  busy.value = true
  try {
    await navigator.clipboard.writeText(id === 'key' ? await workspaceAPI.copyKey() : endpoint)
    app.showSuccess(zh.value ? '已复制到剪贴板' : 'Copied to clipboard')
  } catch {
    app.showError(zh.value ? '复制失败，请检查浏览器的剪贴板权限' : 'Could not copy. Check clipboard permissions.')
  } finally {
    busy.value = false
  }
}

async function reset() {
  if (busy.value) return
  confirmReset.value = false
  busy.value = true
  try {
    masked.value = (await workspaceAPI.resetKey()).masked_key
    app.showSuccess(zh.value ? '密钥已重置，请复制新密钥' : 'Key reset. Copy the new key to your clients.')
  } catch {
    await load()
    app.showError(zh.value ? '未能确认重置结果，请检查当前密钥' : 'Could not confirm the reset. Check the current key.')
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
