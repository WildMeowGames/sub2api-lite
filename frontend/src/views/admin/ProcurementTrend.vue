<template>
  <section class="text-xs tabular-nums text-gray-500 dark:text-gray-400" :aria-busy="loading">
    <header class="flex flex-wrap items-center gap-3">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('procurement.market') }}</h3>
      <span>PriceAI · {{ t(product === 'chatgpt-plus' ? 'procurement.unverifiedTrend' : 'procurement.phoneTrend') }}</span>
      <time v-if="trend" :datetime="trend.sampledAt">{{ t('procurement.updated', { time: formatDateTime(trend.sampledAt) }) }}</time>
      <div class="ml-auto flex items-center gap-1">
        <button v-for="n in [7, 0]" :key="n" type="button" :aria-pressed="days === n"
          class="rounded-md px-2.5 py-1 font-medium" :class="days === n ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/50 dark:text-primary-300' : 'hover:bg-gray-100 dark:hover:bg-dark-700'"
          @click="days = n">{{ t(n ? 'procurement.week' : 'procurement.fullRange') }}</button>
        <button type="button" class="ml-2 border-l border-gray-200 pl-3 font-medium text-primary-700 dark:border-dark-600 dark:text-primary-400"
          @click="table = !table; collapsed = false">{{ t(table ? 'procurement.trend' : 'procurement.table') }}</button>
        <button type="button" class="ml-2 rounded p-1 hover:bg-gray-100 dark:hover:bg-dark-700" :aria-expanded="!collapsed"
          :aria-label="t('procurement.market')" @click="collapsed = !collapsed">
          <Icon :name="collapsed ? 'chevronDown' : 'chevronUp'" size="sm" />
        </button>
      </div>
    </header>
    <div v-if="failed" role="alert" class="mt-3 text-amber-700 dark:text-amber-300">
      {{ t('procurement.historyError') }} <button type="button" class="underline" @click="load">{{ t('procurement.retry') }}</button>
    </div>
    <div v-if="!latest && !failed" class="py-4 text-center">{{ t(loading ? 'common.loading' : 'procurement.noTrend') }}</div>
    <div v-if="latest" class="mt-3 grid items-center gap-5" :class="collapsed ? 'grid-cols-2' : 'grid-cols-[minmax(160px,18%)_1fr]'">
      <div class="grid gap-4" :class="{ 'grid-cols-2': collapsed }">
        <div v-for="metric in metrics" :key="metric.key" class="space-y-1">
          <div class="flex items-center gap-1.5">
            <i class="h-2 w-2 rounded-full" :style="{ backgroundColor: metric.color }"></i>
            {{ t(metric.label) }} · {{ latest.date.slice(5) }}
          </div>
          <div class="text-xl font-semibold text-gray-900 dark:text-white">{{ price(latest[metric.key]) }}</div>
        </div>
      </div>
      <div v-if="!collapsed" class="min-w-0">
        <div v-if="table" class="max-h-44 overflow-auto">
          <table class="w-full whitespace-nowrap text-right">
            <thead class="sticky top-0 bg-gray-50 dark:bg-dark-700">
              <tr><th>{{ t('procurement.date') }}</th><th v-for="m in metrics" :key="m.key">{{ t(m.label) }}</th></tr>
            </thead>
            <tbody>
              <tr v-for="p in recent" :key="p.date" class="border-t border-gray-100 dark:border-dark-700">
                <td>{{ p.date }}</td><td>{{ price(p.lowest) }}</td><td>{{ price(p.average) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="relative h-40">
          <Line :data="data" :options="options" />
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useStorage } from '@vueuse/core'
import { Chart, CategoryScale, LinearScale, LineElement, PointElement, Tooltip, type ChartOptions } from 'chart.js'
import { Line } from 'vue-chartjs'
import Icon from '@/components/icons/Icon.vue'
import { workspaceAPI, type PriceTrend, type ProcurementProduct } from '@/api/workspace'
import { formatDateTime } from '@/utils/format'

Chart.register(CategoryScale, LinearScale, LineElement, PointElement, Tooltip)
const props = defineProps<{ product: ProcurementProduct; observedAt: string }>()
const { t } = useI18n()
const days = useStorage<number>('procurement.market.days', 7)
const table = useStorage('procurement.market.table', false)
const collapsed = useStorage('procurement.market.collapsed', false)
const trend = shallowRef<PriceTrend | null>(null)
const loading = ref(false)
const failed = ref(false)
let request = 0

async function load() {
  const id = ++request
  loading.value = true
  failed.value = false
  try {
    const result = await workspaceAPI.trend(props.product)
    if (request === id) trend.value = result
  } catch {
    if (request === id) failed.value = true
  } finally {
    if (request === id) loading.value = false
  }
}
watch(() => [props.product, props.observedAt], ([product], previous) => {
  if (product !== previous?.[0]) trend.value = null
  void load()
}, { immediate: true })

const metrics = [
  { key: 'lowest', label: 'procurement.low', color: '#059669' },
  { key: 'average', label: 'procurement.topFive', color: '#6366f1' }
] as const
// PriceAI supplies calendar dates and precomputed values. Keep gaps and date labels intact.
const points = computed(() => {
  const feed = trend.value
  if (!feed) return []
  return feed.dates.map((date, i) => ({ date, lowest: feed.lowest[i], average: feed.average[i] })).slice(-days.value)
})
const recent = computed(() => [...points.value].reverse())
const latest = computed(() => recent.value.find(p => p.lowest != null || p.average != null))
const priceFormat = new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 3 })
const price = (value: number | null) => value == null ? '—' : '¥' + priceFormat.format(value)
const data = computed(() => ({
  labels: points.value.map(p => p.date.slice(5)),
  datasets: metrics.map(m => ({
    label: t(m.label),
    data: points.value.map(p => p[m.key]),
    borderColor: m.color, backgroundColor: m.color, pointRadius: 3, pointHoverRadius: 5, borderWidth: 2, spanGaps: false
  }))
}))
const options: ChartOptions<'line'> = {
  responsive: true, maintainAspectRatio: false, animation: false,
  interaction: { mode: 'index', intersect: false },
  plugins: {
    legend: { display: false },
    tooltip: { callbacks: { label: item => item.dataset.label + '  ' + price(item.parsed.y) } }
  },
  scales: {
    x: { grid: { display: false }, ticks: { maxTicksLimit: 10, maxRotation: 0 } },
    y: { grace: '10%', grid: { color: 'rgba(148,163,184,0.15)' }, ticks: { maxTicksLimit: 5, callback: value => price(Number(value)) } }
  }
}
</script>

<style scoped>
th, td { @apply px-2.5 py-2 font-normal first:text-left; }
th { @apply font-medium; }
</style>
