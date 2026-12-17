<template>
  <fieldset :disabled="disabled" class="min-w-0 space-y-2">
    <legend class="text-sm font-medium text-gray-900 dark:text-gray-100">
      {{ t('admin.accounts.trainingSharing') }}
    </legend>
    <div class="grid grid-cols-2 gap-2">
      <label v-for="value in [true, false]" :key="String(value)"
        class="flex cursor-pointer items-center justify-center gap-2 rounded-lg border px-3 py-2 text-sm"
        :class="modelValue === value
          ? 'border-primary-500 bg-primary-50 text-primary-800 dark:bg-primary-900/30 dark:text-primary-200'
          : 'border-gray-200 text-gray-700 dark:border-dark-600 dark:text-gray-200'">
        <input type="radio" class="accent-primary-600" :name="name" :value="value"
          :checked="modelValue === value" @change="$emit('update:modelValue', value)" />
        {{ t(value ? 'admin.accounts.trainingAllow' : 'admin.accounts.trainingDeny') }}
      </label>
    </div>
    <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('admin.accounts.trainingHint') }}</p>
  </fieldset>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ modelValue: boolean; disabled?: boolean; name: string }>()
defineEmits<{ 'update:modelValue': [allowed: boolean] }>()
const { t } = useI18n()
</script>
