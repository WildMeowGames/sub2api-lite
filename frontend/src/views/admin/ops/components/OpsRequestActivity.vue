<template>
  <div class="relative h-56 min-w-0">
    <Bar :data="data" :options="options" :aria-label="t('admin.ops.personal.activity')" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useMutationObserver } from '@vueuse/core'
import { Bar } from 'vue-chartjs'
import { BarElement, CategoryScale, Chart, LinearScale, Tooltip, type ChartOptions } from 'chart.js'
import type { OpsErrorTrendPoint, OpsThroughputTrendPoint } from '@/api/admin/ops'
import { formatDateTime } from '../utils/opsFormatters'

Chart.register(BarElement, CategoryScale, LinearScale, Tooltip)

const props = defineProps<{
  traffic: OpsThroughputTrendPoint[]
  errors: OpsErrorTrendPoint[]
}>()
const { t } = useI18n()
const root = document.documentElement
const dark = ref(root.classList.contains('dark'))
useMutationObserver(root, () => { dark.value = root.classList.contains('dark') }, { attributeFilter: ['class'] })

const data = computed(() => {
  // Throughput includes failed requests. Match buckets by timestamp even when a series has gaps.
  const counts = new Map(props.errors.map(p => [Date.parse(p.bucket_start), p.error_count_total]))
  const failed = props.traffic.map(p => counts.get(Date.parse(p.bucket_start)) ?? 0)
  const succeeded = props.traffic.map((p, i) => Math.max(0, p.request_count - failed[i]))
  const style = { borderRadius: 3, borderSkipped: 'middle' as const, maxBarThickness: 42, categoryPercentage: 0.92 }
  return {
    labels: props.traffic.map(p => formatDateTime(p.bucket_start).slice(0, 11)),
    datasets: [
      { ...style, label: t('admin.ops.personal.succeeded'), data: succeeded, backgroundColor: '#0dad9c' },
      { ...style, label: t('admin.ops.personal.failed'), data: failed, backgroundColor: '#ef6479' }
    ]
  }
})

const options = computed<ChartOptions<'bar'>>(() => {
  const color = dark.value ? '#94a3b8' : '#64748b'
  const labels = data.value.labels
  const showDay = labels.length > 1 && labels[0].slice(0, 5) !== labels[labels.length - 1].slice(0, 5)
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: false,
    interaction: { mode: 'index', intersect: false },
    plugins: {
      legend: { display: false },
      tooltip: { padding: 12, bodySpacing: 5, cornerRadius: 9, boxHeight: 9, boxWidth: 9, boxPadding: 4 }
    },
    scales: {
      x: {
        stacked: true,
        grid: { display: false },
        border: { display: false },
        ticks: {
          color, maxRotation: 0, autoSkipPadding: 14, font: { size: 11 },
          callback(value) {
            const label = this.getLabelForValue(Number(value))
            return showDay ? label.split(' ') : label.slice(-5)
          }
        }
      },
      y: {
        stacked: true,
        beginAtZero: true,
        grid: { drawTicks: false, color: dark.value ? '#334155' : '#e5eaf0' },
        border: { display: false, dash: [4, 4] },
        ticks: { color, precision: 0, maxTicksLimit: 5, padding: 10, font: { size: 11 } }
      }
    }
  }
})
</script>
