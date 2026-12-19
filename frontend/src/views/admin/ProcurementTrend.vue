<template>
  <section class="text-xs tabular-nums text-gray-500 dark:text-gray-400" :aria-busy="loading">
    <header class="mb-3 flex flex-wrap items-center gap-3">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t(link ? 'procurement.history' : 'procurement.market') }}</h3>
      <span v-if="latestMarket">{{ t('procurement.sample', { count: latestMarket.samples }) }}</span>
      <template v-if="latestQuote">
        <span class="inline-flex items-center gap-1.5"><i class="h-2 w-2 rounded-full" :style="{ backgroundColor: colors.price }"></i>
          {{ t('procurement.price') }} {{ formatQuote(latestQuote.price, latestQuote.currency) }}
        </span>
        <span class="inline-flex items-center gap-1.5"><i class="h-2 w-2 rounded-full" :style="{ backgroundColor: colors.stock }"></i>
          {{ t('procurement.inventory') }} {{ formatStock(latestQuote.stock) }}
        </span>
      </template>
      <span v-if="!link" class="inline-flex items-center gap-1.5">
        <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>{{ t('procurement.automatic', { n: intervalMinutes }) }}
      </span>
      <div class="ml-auto flex items-center gap-1">
        <button v-for="n in ranges" :key="n" type="button" :aria-pressed="n === hours"
          class="rounded-md px-2.5 py-1 font-medium" :class="n === hours ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/50 dark:text-primary-300' : 'hover:bg-gray-100 dark:hover:bg-dark-700'"
          @click="hours = n">{{ n === 168 ? t('procurement.week') : t('procurement.hours', { n }) }}</button>
        <button type="button" class="ml-2 border-l border-gray-200 pl-3 font-medium text-primary-700 dark:border-dark-600 dark:text-primary-400"
          @click="table = !table">{{ t(table ? 'procurement.trend' : 'procurement.table') }}</button>
        <button v-if="!link" type="button" class="ml-2 rounded p-1 hover:bg-gray-100 dark:hover:bg-dark-700" :aria-expanded="!collapsed"
          :aria-label="t('procurement.market')" @click="collapsed = !collapsed">
          <Icon :name="collapsed ? 'chevronDown' : 'chevronUp'" size="sm" />
        </button>
      </div>
    </header>
    <div v-if="failed" role="alert" class="pb-2 text-amber-700 dark:text-amber-300">
      {{ t('procurement.historyError') }} <button type="button" class="underline" @click="load">{{ t('procurement.retry') }}</button>
    </div>
    <div v-if="!points.length" class="py-4 text-center">{{ t(loading ? 'common.loading' : 'procurement.collecting') }}</div>
    <div v-else :class="!link && !collapsed ? 'grid grid-cols-[minmax(280px,32%)_1fr] gap-6' : ''">
      <div v-if="latestMarket" class="grid items-center gap-3" :class="collapsed ? 'grid-cols-5' : 'grid-cols-2'">
        <div v-for="item in stats" :key="item.title" class="space-y-1" :title="item.hint">
          <div class="flex items-center gap-1.5">
            <i v-if="item.color" class="h-2 w-2 rounded-full" :style="{ backgroundColor: item.color }"></i>
            {{ item.title }}
          </div>
          <div class="text-xl font-semibold text-gray-900 dark:text-white">{{ item.value }}</div>
        </div>
        <div class="space-y-1" :class="{ 'col-span-2': !collapsed }" :title="t('procurement.compared')">
          <div>{{ t('procurement.moves') }}</div>
          <div v-if="latestMarket.up + latestMarket.down + latestMarket.flat" class="flex gap-2 text-base font-semibold">
            <span class="text-rose-600 dark:text-rose-400">↑{{ latestMarket.up }}</span>
            <span class="text-emerald-600 dark:text-emerald-400">↓{{ latestMarket.down }}</span>
            <span>— {{ latestMarket.flat }}</span>
          </div>
          <span v-else class="block text-lg">—</span>
        </div>
      </div>
      <div v-if="!collapsed" class="min-w-0">
        <div v-if="table" class="overflow-auto" :class="link ? 'max-h-80' : 'max-h-40'">
          <table class="w-full whitespace-nowrap text-right">
            <thead class="sticky top-0 bg-gray-50 dark:bg-dark-700">
              <tr><th v-for="key in columns" :key="key">{{ t('procurement.' + key) }}</th></tr>
            </thead>
            <tbody>
              <tr v-for="p in recent" :key="p.at" class="border-t border-gray-100 dark:border-dark-700">
                <td>{{ localTime(p.at, true) }}</td>
                <template v-if="'price' in p">
                  <td>{{ formatQuote(p.price, p.currency) }}</td>
                  <td>{{ formatStock(p.stock) }}</td>
                  <td>{{ t(p.available ? 'procurement.inStock' : 'procurement.unavailable') }}</td>
                </template>
                <template v-else>
                  <td>{{ formatQuote(p.low) }}</td><td>{{ formatQuote(p.median) }}</td><td>{{ p.shops }}</td>
                  <td :title="coverage(p)">{{ formatStock(p.stock) }}</td>
                  <td>{{ p.up + p.down + p.flat ? '↑' + p.up + '  ↓' + p.down + '  — ' + p.flat : '—' }}</td>
                </template>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="points.length > 1" class="relative" :class="link ? 'h-52' : 'h-36'">
          <Line :data="data" :options="options" />
        </div>
        <div v-else class="flex min-h-28 flex-col items-center justify-center gap-2 rounded-lg bg-gray-50 px-4 dark:bg-dark-700">
          <strong class="font-medium text-gray-700 dark:text-gray-200">{{ localTime(points[0].at, true) }}</strong>
          {{ t('procurement.firstPoint') }}
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useStorage } from '@vueuse/core'
import { Chart, LinearScale, LineElement, PointElement, Tooltip, type ChartOptions, type ScriptableLineSegmentContext } from 'chart.js'
import { Line } from 'vue-chartjs'
import Icon from '@/components/icons/Icon.vue'
import { workspaceAPI, type MarketPoint, type PricePoint, type ProcurementProduct } from '@/api/workspace'
import { formatQuote } from './procurement'

Chart.register(LinearScale, LineElement, PointElement, Tooltip)
const props = defineProps<{ product: ProcurementProduct; observedAt: string; intervalMinutes: number; link?: string }>()
const { t } = useI18n()
const ranges = [1, 6, 24, 168]
// Share the same history settings across item links, independently of the market overview.
const scope = props.link ? 'procurement.history' : 'procurement.market'
const hours = useStorage<number>(scope + '.hours', 168)
if (!ranges.includes(hours.value)) hours.value = 168
const table = useStorage<boolean>(scope + '.table', false)
const collapsed = props.link ? ref(false) : useStorage<boolean>(scope + '.collapsed', false)
const points = shallowRef<(MarketPoint | PricePoint)[]>([])
const loading = ref(false)
const failed = ref(false)
let request = 0

async function load() {
  const id = ++request
  loading.value = true
  failed.value = false
  try {
    const result = props.link
      ? await workspaceAPI.priceHistory(props.product, hours.value, props.link)
      : await workspaceAPI.market(props.product, hours.value)
    if (request === id) points.value = result
  } catch {
    if (request === id) failed.value = true
  } finally {
    if (request === id) loading.value = false
  }
}
watch([() => props.product, () => props.link, hours], () => {
  points.value = []
  void load()
}, { immediate: true })
watch(() => props.observedAt, load)
watch(table, () => { collapsed.value = false })

const recent = computed(() => [...points.value].reverse())
const latestMarket = computed(() => {
  const last = points.value[points.value.length - 1]
  return last && 'low' in last ? last : null
})
const latestQuote = computed(() => {
  const last = points.value[points.value.length - 1]
  return last && 'price' in last ? last : null
})
const colors = { price: '#059669', low: '#059669', median: '#6366f1', stock: '#d97706' }
const formatStock = (stock: number | null) => stock == null ? '—' : stock.toLocaleString()
const coverage = (point: MarketPoint) => t('procurement.stockCoverage', { known: point.stock_samples, total: point.samples })
const stats = computed(() => [
  { title: t('procurement.low'), value: formatQuote(latestMarket.value?.low), color: colors.low },
  { title: t('procurement.median'), value: formatQuote(latestMarket.value?.median), color: colors.median },
  { title: t('procurement.shops'), value: latestMarket.value?.shops },
  { title: t('procurement.knownStock'), value: formatStock(latestMarket.value?.stock ?? null), color: colors.stock,
    hint: latestMarket.value ? coverage(latestMarket.value) : '' }
])
const columns = computed(() => props.link ? ['recorded', 'price', 'inventory', 'status'] : ['recorded', 'low', 'median', 'shops', 'knownStock', 'moves'])

function localTime(value: string | number, long = false, seconds = long) {
  const d = new Date(value)
  const pad = (n: number) => String(n).padStart(2, '0')
  return (long || (hours.value > 24 && !seconds) ? pad(d.getMonth() + 1) + '/' + pad(d.getDate()) + ' ' : '') +
    pad(d.getHours()) + ':' + pad(d.getMinutes()) + (seconds ? ':' + pad(d.getSeconds()) : '')
}

const data = computed(() => ({
  datasets: (props.link ? ['price', 'stock'] as const : ['low', 'median', 'stock'] as const).map(key => ({
    label: t('procurement.' + (key === 'stock' ? (props.link ? 'inventory' : 'knownStock') : key)),
    yAxisID: key === 'stock' ? 'stock' : 'y',
    data: points.value.map(p => ({
      x: Date.parse(p.at),
      y: key === 'stock' ? p.stock : 'price' in p ? p.price : key === 'median' ? p.median : p.low
    })),
    borderColor: colors[key],
    backgroundColor: colors[key],
    pointRadius: points.value.length > 48 ? 0 : 2.5,
    pointHoverRadius: 4,
    borderWidth: 2,
    spanGaps: false,
    segment: {
      borderColor: ({ p0, p1, p0DataIndex, p1DataIndex }: ScriptableLineSegmentContext) => {
        // Use the interval at collection time so a new setting can't split old lines.
        const minutes = Math.max(points.value[p0DataIndex].interval_minutes, points.value[p1DataIndex].interval_minutes)
        const from = p0.parsed.x
        const to = p1.parsed.x
        return from != null && to != null && to - from > minutes * 60_000 * 1.5 ? 'transparent' : colors[key]
      }
    }
  }))
}))
const options: ChartOptions<'line'> = {
  responsive: true, maintainAspectRatio: false, animation: false,
  interaction: { mode: 'index', intersect: false },
  plugins: {
    legend: { display: false },
    tooltip: { callbacks: {
      title: items => items[0]?.parsed.x == null ? '' : localTime(items[0].parsed.x, true),
      label: item => {
        const point = points.value[item.dataIndex]
        if (item.dataset.yAxisID === 'stock') {
          const hint = 'stock_samples' in point ? ' · ' + coverage(point) : ''
          return item.dataset.label + '  ' + formatStock(point.stock) + hint
        }
        return item.dataset.label + '  ' + formatQuote(item.parsed.y, 'currency' in point ? point.currency : 'CNY')
      }
    } }
  },
  scales: {
    x: { type: 'linear', grid: { display: false }, ticks: {
      callback: (value, _index, ticks) => localTime(Number(value), false, ticks.length > 1 && ticks[1].value - ticks[0].value < 60_000),
      maxTicksLimit: 6, maxRotation: 0
    } },
    stock: { type: 'linear', position: 'right', display: 'auto', beginAtZero: true, grid: { display: false },
      ticks: { maxTicksLimit: 5, precision: 0, color: colors.stock, callback: value => formatStock(Number(value)) } },
    y: { grace: '10%', grid: { color: 'rgba(148,163,184,0.15)' }, ticks: { maxTicksLimit: 5, callback: value => formatQuote(Number(value), latestQuote.value?.currency) } }
  }
}
</script>

<style scoped>
th, td { @apply px-2.5 py-2 font-normal first:text-left; }
th { @apply font-medium; }
</style>
