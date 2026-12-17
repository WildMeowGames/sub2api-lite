<template>
  <AppLayout>
    <div class="space-y-5">
      <ApiAccessCard />
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <div v-else-if="!stats && chartFailed" class="card flex items-center justify-center gap-3 p-6 text-sm text-gray-500" role="alert">
        {{ t('admin.dashboard.failedToLoad') }}
        <button type="button" class="btn btn-secondary" @click="loadDashboardStats">{{ t('common.refresh') }}</button>
      </div>
      <template v-else-if="stats">
        <div class="grid grid-cols-2 gap-3 xl:grid-cols-4">
          <router-link v-for="item in metrics" :key="item.label" :to="item.to"
            class="card min-w-0 p-4 transition-colors hover:border-primary-400">
            <div class="flex items-center justify-between gap-2 text-sm text-gray-500 dark:text-gray-400">
              {{ item.label }}<Icon :name="item.icon" size="sm" class="text-primary-500" />
            </div>
            <div class="my-1 text-2xl font-semibold tabular-nums text-gray-900 dark:text-white">{{ item.value }}</div>
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ item.hint }}</div>
          </router-link>
        </div>

        <section class="card min-w-0 p-4 sm:p-5" aria-labelledby="token-trend" :aria-busy="chartsLoading">
          <div class="flex flex-wrap items-center gap-x-3 gap-y-3">
            <h2 id="token-trend" class="mr-auto flex items-center gap-2 font-semibold text-gray-900 dark:text-white">
              <Icon name="chart" size="sm" class="text-primary-500" />
              {{ t('admin.dashboard.tokenUsageTrend') }}
            </h2>
            <div class="trend-controls order-last flex w-full flex-wrap items-center justify-between gap-2 sm:order-none sm:w-auto sm:gap-3">
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
              <div class="inline-flex rounded-lg bg-gray-100 p-1 dark:bg-dark-900" role="group" :aria-label="t('admin.dashboard.granularity')">
                <button v-for="unit in units" :key="unit" type="button" :aria-pressed="granularity === unit"
                  class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
                  :class="granularity === unit
                    ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300'
                    : 'text-gray-500 hover:text-gray-800 dark:text-dark-400 dark:hover:text-white'"
                  @click="setGranularity(unit)">
                  {{ t('admin.dashboard.' + unit) }}
                </button>
              </div>
            </div>
            <button type="button" :title="t('common.refresh')" :aria-label="t('common.refresh')"
              class="rounded-lg border border-gray-200 p-2 text-gray-500 hover:text-primary-600 disabled:opacity-50 dark:border-dark-600 dark:text-gray-400"
              :disabled="chartsLoading" @click="loadDashboardStats">
              <Icon name="refresh" size="md" :class="{ 'animate-spin': chartsLoading }" />
            </button>
          </div>

          <div v-if="chartsLoading" class="flex h-80 items-center justify-center"><LoadingSpinner /></div>
          <div v-else-if="chartFailed" class="flex h-64 items-center justify-center text-sm text-gray-500" role="alert">
            {{ t('admin.dashboard.failedToLoad') }}
          </div>
          <ModelTokenTrend v-else :points="trendData" :granularity="granularity" :start-date="startDate"
            :end-date="endDate" :rolling="last24Hours" :generated-at="generatedAt" />
        </section>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, shallowRef, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type { DashboardStats, TrendDataPoint } from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import ModelTokenTrend from '@/components/charts/ModelTokenTrend.vue'
import ApiAccessCard from './ApiAccessCard.vue'

const { t, locale } = useI18n()
const appStore = useAppStore()
const stats = ref<DashboardStats | null>(null)
const loading = ref(false)
const chartsLoading = ref(false)
const chartFailed = ref(false)
const trendData = shallowRef<TrendDataPoint[]>([])
const generatedAt = ref('')
const last24Hours = ref(true)
let chartLoadSeq = 0

const formatLocalDate = (date: Date): string => {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLocalDate(start),
    end: formatLocalDate(end)
  }
}

// Date range
const granularity = ref<'day' | 'hour'>('hour')
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)

const units = ['hour', 'day'] as const
const setGranularity = (unit: 'hour' | 'day') => {
  if (unit === granularity.value) return
  granularity.value = unit
  void loadChartData()
}

const formatTokens = (value: number | undefined): string => {
  if (value === undefined || value === null) return '0'
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatNumber = (value: number | null | undefined): string => {
  return toFiniteNumber(value).toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  const safeValue = toFiniteNumber(value)
  if (safeValue >= 1000) {
    return (safeValue / 1000).toFixed(2) + 'K'
  } else if (safeValue >= 1) {
    return safeValue.toFixed(2)
  } else if (safeValue >= 0.01) {
    return safeValue.toFixed(3)
  }
  return safeValue.toFixed(4)
}

const formatDuration = (ms: number): string => {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`
  }
  return `${Math.round(ms)}ms`
}

const metrics = computed(() => {
  const s = stats.value
  if (!s) return []
  const zh = locale.value.startsWith('zh')
  return [
    { label: zh ? '正常账号 / 全部' : 'Healthy / total', icon: 'users', to: '/admin/accounts',
      value: formatNumber(s.normal_accounts) + ' / ' + formatNumber(s.total_accounts),
      hint: zh ? '异常 ' + s.error_accounts + ' · 限流 ' + s.ratelimit_accounts : s.error_accounts + ' errors · ' + s.ratelimit_accounts + ' limited' },
    { label: t('admin.dashboard.todayRequests'), icon: 'chart', to: '/usage', value: formatNumber(s.today_requests),
      hint: (zh ? '累计 ' : 'Total ') + formatNumber(s.total_requests) },
    { label: zh ? '今日 Token' : 'Tokens today', icon: 'bolt', to: '/usage', value: formatTokens(s.today_tokens),
      hint: (zh ? '累计 ' : 'Total ') + formatTokens(s.total_tokens) },
    { label: zh ? '今日账号成本' : 'Account cost today', icon: 'clock', to: '/usage', value: '$' + formatCost(s.today_account_cost),
      hint: (zh ? '平均耗时 ' : 'Avg. duration ') + formatDuration(s.average_duration_ms) }
  ] as const
})

const onDateRangeChange = (range: {
  startDate: string
  endDate: string
  preset: string | null
}) => {
  last24Hours.value = range.preset === 'last24Hours'
  const days = (Date.parse(range.endDate) - Date.parse(range.startDate)) / 86_400_000
  granularity.value = last24Hours.value || days <= 1 ? 'hour' : 'day'
  void loadChartData()
}

// Load data
const loadDashboardSnapshot = async (includeStats: boolean) => {
  const currentSeq = ++chartLoadSeq
  if (includeStats && !stats.value) {
    loading.value = true
  }
  chartsLoading.value = true
  chartFailed.value = false
  try {
    const response = await adminAPI.dashboard.getSnapshotV2({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      include_stats: includeStats,
      include_trend: true,
      period: last24Hours.value ? 'last24h' : undefined,
      trend_by_model: true,
      include_model_stats: false,
      include_group_stats: false
    })
    if (currentSeq !== chartLoadSeq) return
    if (includeStats && response.stats) {
      stats.value = response.stats
    }
    trendData.value = response.trend || []
    generatedAt.value = response.generated_at
  } catch (error) {
    if (currentSeq !== chartLoadSeq) return
    chartFailed.value = true
    appStore.showError(t('admin.dashboard.failedToLoad'))
    console.error('Error loading dashboard snapshot:', error)
  } finally {
    if (currentSeq === chartLoadSeq) {
      loading.value = false
      chartsLoading.value = false
    }
  }
}

const loadDashboardStats = () => loadDashboardSnapshot(true)
const loadChartData = () => loadDashboardSnapshot(false)

onMounted(loadDashboardStats)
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
