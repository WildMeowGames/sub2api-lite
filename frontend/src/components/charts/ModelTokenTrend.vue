<template>
  <div v-if="!points.length" class="flex h-64 flex-col items-center justify-center gap-3 text-sm text-gray-500 dark:text-dark-400">
    <Icon name="chartBar" class="h-9 w-9 text-gray-300 dark:text-dark-600" />
    {{ t('admin.dashboard.noUsageRecords') }}
  </div>
  <div v-else class="mt-4">
    <div class="flex flex-wrap items-baseline gap-x-5 gap-y-1 text-xs text-gray-500 tabular-nums dark:text-dark-400" aria-live="polite">
      <span :title="number(summary.tokens) + ' Token'" class="text-sm">
        <strong class="mr-1 text-2xl font-semibold tracking-tight text-gray-900 dark:text-white">{{ compact(summary.tokens) }}</strong>
        {{ t('admin.dashboard.tokens') }}
      </span>
      <span>{{ t('admin.dashboard.requests') }} <b>{{ number(summary.requests) }}</b></span>
      <span>{{ t('usage.cacheHitRate') }} <b>{{ percent(summary.hitRate) }}</b></span>
      <span :title="costDetails(summary)">{{ costLabel }} <b>{{ displayedCost(summary) }}</b></span>
      <button v-if="focused" type="button" class="inline-flex max-w-full items-center gap-1 rounded-md bg-primary-50 px-2 py-1 font-medium text-primary-700 dark:bg-primary-950 dark:text-primary-300"
        :aria-label="t('admin.dashboard.showAllModels')" @click="selected = null">
        <span class="truncate">{{ modelName(focused.name) }}</span><Icon name="x" size="xs" />
      </button>
    </div>
    <div class="relative mt-4 h-56 sm:h-64">
      <Bar :data="chartData" :options="options" :aria-label="t('admin.dashboard.tokenUsageTrend')" />
    </div>
    <div class="mt-3 flex flex-col gap-2 border-t border-gray-100 pt-3 sm:flex-row sm:items-baseline sm:gap-5 dark:border-dark-700">
      <div class="flex shrink-0 flex-wrap items-center gap-2">
        <h3 class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ t('admin.dashboard.modelDistribution') }}</h3>
        <div v-if="!showAccountCost" class="inline-flex rounded-lg bg-gray-100 p-0.5 dark:bg-dark-900">
          <button v-for="metric in metrics" :key="metric" type="button" :aria-pressed="distribution === metric"
            class="rounded-md px-2 py-1 text-xs"
            :class="distribution === metric ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500 dark:text-dark-400'"
            @click="distribution = metric">
            {{ t(metric === 'tokens' ? 'admin.dashboard.metricTokens' : 'admin.dashboard.metricActualCost') }}
          </button>
        </div>
      </div>
      <div class="flex min-w-0 flex-wrap gap-x-3 gap-y-1" role="group" :aria-label="t('admin.dashboard.modelDistribution')">
        <button v-for="model in models" :key="model.name" type="button"
          :aria-pressed="selected === model.name" :title="modelDetails(model)"
          class="inline-flex min-w-0 max-w-full items-center gap-2 rounded-lg px-2 py-1.5 text-xs tabular-nums transition-colors hover:bg-gray-50 dark:hover:bg-dark-700"
          :class="{ 'bg-gray-100 dark:bg-dark-700': selected === model.name, 'opacity-60 hover:opacity-100': focused && selected !== model.name }"
          @click="selected = selected === model.name ? null : model.name">
          <span class="h-2.5 w-2.5 shrink-0 rounded-[3px]" :style="{ backgroundColor: model.color }" />
          <span class="truncate font-medium text-gray-800 dark:text-gray-200">{{ modelName(model.name) }}</span>
          <span class="text-gray-500 dark:text-dark-400">{{ distribution === 'tokens' ? tokenAmount(model.totals.tokens) : money(model.totals.actual) }}</span>
          <b>{{ percent(total[distribution] ? model.totals[distribution] / total[distribution] : 0) }}</b>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useMutationObserver } from '@vueuse/core'
import { Bar } from 'vue-chartjs'
import { BarElement, CategoryScale, Chart, LinearScale, Tooltip, type ChartOptions } from 'chart.js'
import Icon from '@/components/icons/Icon.vue'
import { groupByModel, sumUsage, trendLabels, type ModelTrendProps } from './modelTokenTrend'

Chart.register(BarElement, CategoryScale, LinearScale, Tooltip)

const props = withDefaults(defineProps<ModelTrendProps>(), { showAccountCost: true })
const { t, locale } = useI18n()
const metrics = ['tokens', 'actual'] as const
const distribution = ref<typeof metrics[number]>('tokens')
const selected = ref<string | null>(null)
const labels = computed(() => trendLabels(props))
const models = computed(() => groupByModel(props.points))
const focused = computed(() => models.value.find(model => model.name === selected.value))
const visible = computed(() => focused.value ? [focused.value] : models.value)
const total = computed(() => sumUsage(props.points))
const summary = computed(() => focused.value?.totals ?? total.value)

const dark = ref(document.documentElement.classList.contains('dark'))
useMutationObserver(document.documentElement, () => {
  dark.value = document.documentElement.classList.contains('dark')
}, { attributeFilter: ['class'] })

const notation = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 2 })
const compact = (value: number) => notation.format(value)
const tokenAmount = (value: number) => compact(value) + ' Token'
const number = (value: number) => value.toLocaleString(locale.value)
const percent = (value: number) => (value * 100).toFixed(1) + '%'
const money = (value: number) => '$' + value.toFixed(value > 0 && value < 0.01 ? 4 : 2)
const modelName = (name: string) => name || t('usage.unknown')
const costLabel = computed(() => t(props.showAccountCost ? 'admin.dashboard.accountCost' : 'usage.totalCost'))
const displayedCost = (s: ReturnType<typeof sumUsage>) => money(props.showAccountCost ? s.account : s.actual)
const costDetails = (s: ReturnType<typeof sumUsage>) => [
  t('admin.dashboard.actual') + ' ' + money(s.actual),
  ...(props.showAccountCost ? [t('admin.dashboard.accountCost') + ' ' + money(s.account)] : []),
  t('admin.dashboard.standard') + ' ' + money(s.cost)
].join('  ·  ')

function modelDetails({ name, totals }: ReturnType<typeof groupByModel>[number]) {
  return [
    modelName(name),
    tokenAmount(totals.tokens) + '  ·  ' + t('admin.dashboard.requests') + ' ' + number(totals.requests),
    costDetails(totals),
    t('admin.dashboard.filterModelHint')
  ].join('\n')
}

const chartData = computed(() => ({
  labels: labels.value,
  datasets: visible.value.map(model => ({
    label: modelName(model.name),
    data: labels.value.map(key => model.rows.get(key)?.total_tokens ?? 0),
    backgroundColor: model.color,
    borderRadius: 4,
    borderSkipped: 'middle' as const,
    maxBarThickness: 80,
    categoryPercentage: 0.82,
    barPercentage: 0.9
  }))
}))

const options = computed<ChartOptions<'bar'>>(() => {
  const tick = dark.value ? '#94a3b8' : '#64748b'
  const dates = labels.value
  const hourly = props.granularity === 'hour'
  const spansDays = dates[0]?.slice(0, 10) !== dates[dates.length - 1]?.slice(0, 10)
  const longRange = hourly && dates.length > 48
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: false,
    interaction: { intersect: false, mode: 'index' },
    plugins: {
      legend: { display: false },
      tooltip: {
        backgroundColor: '#0f172aee',
        padding: 12,
        cornerRadius: 10,
        bodySpacing: 5,
        boxWidth: 9,
        boxHeight: 9,
        boxPadding: 5,
        footerFont: { weight: 'normal' },
        footerColor: '#cbd5e1',
        footerSpacing: 5,
        filter: item => Number(item.raw) > 0,
        callbacks: {
          label: item => {
            const name = item.dataset.label ?? ''
            return (name.length > 28 ? name.slice(0, 27) + '…' : name) + '   ' + tokenAmount(Number(item.raw))
          },
          footer: items => {
            if (!items.length) return ''
            const key = dates[items[0].dataIndex]
            const data = sumUsage(visible.value.flatMap(model => model.rows.get(key) ?? []))
            return [
              t('admin.dashboard.totalTokens') + ' ' + tokenAmount(data.tokens) + '  ·  ' + t('admin.dashboard.requests') + ' ' + number(data.requests),
              t('admin.dashboard.input') + ' ' + compact(data.input) + '  ·  ' + t('admin.dashboard.output') + ' ' + compact(data.output),
              t('usage.cacheReadTokensLabel') + ' ' + compact(data.read) + '  ·  ' + t('usage.cacheCreationTokensLabel') + ' ' + compact(data.created),
              t('usage.cacheHitRate') + ' ' + percent(data.hitRate) + '  ·  ' + costLabel.value + ' ' + displayedCost(data)
            ]
          }
        }
      }
    },
    scales: {
      x: {
        stacked: true,
        grid: { display: false },
        border: { display: false },
        ticks: {
          color: tick, maxRotation: 0, autoSkipPadding: 16, padding: 6, font: { size: 11 },
          callback: value => {
            const key = dates[Number(value)]
            const day = key.slice(5, 10).replace('-', '/')
            if (!hourly) return day
            const hour = key.slice(11)
            const showDay = longRange || (spansDays && (value === 0 || hour === '00:00'))
            return showDay ? [hour, day] : hour
          }
        }
      },
      y: {
        stacked: true,
        beginAtZero: true,
        border: { display: false, dash: [4, 4] },
        grid: { color: dark.value ? '#334155' : '#e5eaf0', drawTicks: false },
        ticks: { color: tick, precision: 0, maxTicksLimit: 6, padding: 10, font: { size: 11 }, callback: value => tokenAmount(Number(value)) }
      }
    }
  }
})
</script>

<style scoped>
b {
  @apply font-medium text-gray-700 dark:text-gray-200;
}
</style>
