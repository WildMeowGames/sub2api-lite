<template>
  <section class="card min-w-0 p-4 sm:p-5" aria-labelledby="token-trend" :aria-busy="loading">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-3">
      <h2 id="token-trend" class="mr-auto flex items-center gap-2 font-semibold text-gray-900 dark:text-white">
        <Icon name="chart" size="sm" class="text-primary-500" />
        {{ t('admin.dashboard.tokenUsageTrend') }}
      </h2>
      <div class="trend-controls order-last flex w-full flex-wrap items-center justify-between gap-2 sm:order-none sm:w-auto sm:gap-3">
        <DateRangePicker
          :start-date="range.startDate"
          :end-date="range.endDate"
          @change="onDateRangeChange"
        />
        <div class="inline-flex rounded-lg bg-gray-100 p-1 dark:bg-dark-900" role="group" :aria-label="t('admin.dashboard.granularity')">
          <button v-for="unit in units" :key="unit" type="button" :aria-pressed="range.granularity === unit"
            class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
            :class="range.granularity === unit
              ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300'
              : 'text-gray-500 hover:text-gray-800 dark:text-dark-400 dark:hover:text-white'"
            @click="setGranularity(unit)">
            {{ t('admin.dashboard.' + unit) }}
          </button>
        </div>
      </div>
      <button type="button" :title="t('common.refresh')" :aria-label="t('common.refresh')"
        class="rounded-lg border border-gray-200 p-2 text-gray-500 hover:text-primary-600 disabled:opacity-50 dark:border-dark-600 dark:text-gray-400"
        :disabled="loading" @click="emit('refresh')">
        <Icon name="refresh" size="md" :class="{ 'animate-spin': loading }" />
      </button>
    </div>

    <div v-if="loading" class="flex h-80 items-center justify-center"><LoadingSpinner /></div>
    <div v-else-if="failed" class="flex h-64 items-center justify-center text-sm text-gray-500" role="alert">
      {{ t(errorKey) }}
    </div>
    <ModelTokenTrend v-else v-bind="range" :points="points" :generated-at="generatedAt"
      :show-account-cost="showAccountCost" />
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import type { TrendDataPoint } from '@/types'
import ModelTokenTrend from './ModelTokenTrend.vue'
import type { TrendRange } from './modelTokenTrend'

const { t } = useI18n()
const range = defineModel<TrendRange>({ required: true })
withDefaults(defineProps<{
  points: TrendDataPoint[]
  generatedAt: string
  loading: boolean
  failed: boolean
  showAccountCost?: boolean
  errorKey?: string
}>(), { showAccountCost: true, errorKey: 'admin.dashboard.failedToLoad' })

const emit = defineEmits<{
  change: [field: 'dates' | 'granularity']
  refresh: []
}>()

const units = ['hour', 'day'] as const

function setGranularity(unit: 'hour' | 'day') {
  if (range.value.granularity === unit) return
  range.value = { ...range.value, granularity: unit }
  emit('change', 'granularity')
}

function onDateRangeChange({ startDate, endDate, preset }: {
  startDate: string
  endDate: string
  preset: string | null
}) {
  const rolling = preset === 'last24Hours'
  const days = (Date.parse(endDate) - Date.parse(startDate)) / 86_400_000
  range.value = { startDate, endDate, rolling, granularity: rolling || days <= 1 ? 'hour' : 'day' }
  emit('change', 'dates')
}
</script>

<style scoped>
.trend-controls :deep(.date-picker-dropdown) {
  min-width: min(320px, calc(100vw - 48px));
  width: max-content;
  max-width: calc(100vw - 48px);
}
.trend-controls :deep(.date-picker-field) {
  min-width: 0;
}
@media (min-width: 640px) {
  .trend-controls :deep(.date-picker-dropdown) {
    left: auto;
    right: 0;
  }
}
</style>
