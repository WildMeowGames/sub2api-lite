<template>
  <select
    v-model="mode"
    class="input"
    :id="id"
    :aria-label="t('admin.accounts.concurrencyMode')"
    :disabled="disabled"
  >
    <option value="auto">{{ t('admin.accounts.autoConcurrency') }}</option>
    <option value="fixed">{{ t('admin.accounts.fixedConcurrency') }}</option>
  </select>
  <label v-if="mode === 'fixed'" class="mt-2 block text-xs text-gray-500 dark:text-gray-400">
    {{ t('admin.accounts.concurrencyLimit') }}
    <input v-model.number="limit" class="input mt-1" type="number" min="1" step="1"
      :disabled="disabled" required />
  </label>
  <p v-else-if="!disabled" class="input-hint">{{ t('admin.accounts.autoConcurrencyHint') }}</p>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ id: string; disabled?: boolean }>()
const { t } = useI18n()
const mode = defineModel<'auto' | 'fixed'>('mode', { required: true })
const limit = defineModel<number>('limit', { required: true })
</script>
