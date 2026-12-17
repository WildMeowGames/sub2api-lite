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

        <TokenTrendCard v-model="range" :points="trendData" :generated-at="generatedAt"
          :loading="chartsLoading" :failed="chartFailed" @change="loadChartData" @refresh="loadDashboardStats" />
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
import TokenTrendCard from '@/components/charts/TokenTrendCard.vue'
import { lastDayRange } from '@/components/charts/modelTokenTrend'
import ApiAccessCard from './ApiAccessCard.vue'

const { t, locale } = useI18n()
const appStore = useAppStore()
const stats = ref<DashboardStats | null>(null)
const loading = ref(false)
const chartsLoading = ref(false)
const chartFailed = ref(false)
const trendData = shallowRef<TrendDataPoint[]>([])
const generatedAt = ref('')
const range = ref(lastDayRange())
let chartLoadSeq = 0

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
      start_date: range.value.startDate,
      end_date: range.value.endDate,
      granularity: range.value.granularity,
      include_stats: includeStats,
      include_trend: true,
      period: range.value.rolling ? 'last24h' : undefined,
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
