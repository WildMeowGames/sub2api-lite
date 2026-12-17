<template>
  <div v-if="!overview && loading" class="space-y-5" role="status" :aria-label="t('common.loading')">
    <div class="card h-32 animate-pulse" />
    <div class="card h-80 animate-pulse" />
  </div>
  <div v-else-if="!overview" class="card flex items-center justify-center gap-3 p-8 text-sm" role="alert">
    {{ t('admin.ops.failedToLoadOverview') }}
    <button class="btn btn-secondary" type="button" @click="emit('refresh')">{{ t('common.refresh') }}</button>
  </div>
  <div v-else class="space-y-5" :aria-busy="loading">
    <section class="card grid grid-cols-2 gap-px overflow-hidden bg-gray-100 lg:grid-cols-4 dark:bg-dark-700"
      :aria-label="t('admin.ops.overview')">
      <component v-for="item in metrics" :key="item.label" :is="item.preset ? 'button' : 'div'"
        :type="item.preset ? 'button' : undefined"
        class="group min-w-0 bg-white p-4 text-left tabular-nums sm:p-5 dark:bg-dark-800"
        :class="{ 'transition-colors hover:bg-gray-50 dark:hover:bg-dark-700': item.preset }"
        @click="item.preset && emit('openRequestDetails', item.preset)">
        <span class="flex items-center justify-between gap-1 text-xs font-medium text-gray-500 sm:text-sm dark:text-dark-400">
          {{ item.label }}
          <Icon v-if="item.preset" name="chevronRight" size="sm" class="shrink-0 text-gray-400 group-hover:text-primary-500" />
        </span>
        <strong class="mt-2 block text-2xl font-semibold tracking-tight text-gray-900 dark:text-white">
          {{ item.value }} <span v-if="item.unit" class="text-sm font-normal tracking-normal text-gray-500 dark:text-dark-400">{{ item.unit }}</span>
        </strong>
        <span class="mt-1 block text-xs text-gray-500 dark:text-dark-400">{{ item.hint }}</span>
      </component>
    </section>

    <div class="grid min-w-0 gap-5 xl:grid-cols-[minmax(0,1.8fr)_minmax(320px,1fr)]">
      <section class="card min-w-0 p-4 sm:p-5" aria-labelledby="ops-activity">
        <div class="mb-5 flex flex-wrap items-center justify-between gap-3">
          <h2 id="ops-activity" class="flex items-center gap-2 font-semibold text-gray-900 dark:text-white">
            <Icon name="chartBar" size="sm" class="text-primary-500" />{{ t('admin.ops.personal.activity') }}
          </h2>
          <div class="flex items-center gap-4 text-xs tabular-nums">
            <button class="inline-flex items-center gap-1.5 hover:underline" type="button"
              @click="emit('openRequestDetails', { title: t('admin.ops.personal.succeeded'), kind: 'success' })">
              <span class="h-2.5 w-2.5 rounded-[3px] bg-[#0dad9c]" />
              {{ t('admin.ops.personal.succeeded') }} {{ number(overview.success_count) }}
            </button>
            <button class="inline-flex items-center gap-1.5 hover:underline" type="button" @click="emit('openErrorDetails', 'request')">
              <span class="h-2.5 w-2.5 rounded-[3px] bg-[#ef6479]" />
              {{ t('admin.ops.personal.failed') }} {{ number(overview.error_count_total) }}
            </button>
          </div>
        </div>
        <OpsRequestActivity v-if="overview.request_count_total && traffic?.points?.length && errors && traffic.bucket === errors.bucket"
          :traffic="traffic.points" :errors="errors.points ?? []" />
        <div v-else class="flex h-56 items-center justify-center text-sm text-gray-500 dark:text-dark-400">
          {{ t(overview.request_count_total ? 'admin.ops.failedToLoadThroughputTrend' : 'admin.ops.personal.idle') }}
        </div>
      </section>

      <section class="card flex min-w-0 flex-col p-4 sm:p-5" aria-labelledby="ops-recent">
        <div class="flex items-center justify-between gap-2">
          <h2 id="ops-recent" class="font-semibold text-gray-900 dark:text-white">{{ t('admin.ops.personal.recent') }}</h2>
          <button type="button" class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
            @click="emit('openErrorDetails', 'request')">{{ t('admin.ops.personal.viewAll') }}</button>
        </div>
        <div v-if="recent.length" class="mt-2 flex-1 divide-y divide-gray-100 dark:divide-dark-700">
          <button v-for="row in recent" :key="row.id" type="button" class="group block w-full py-3 text-left text-xs"
            @click="emit('openError', row.id)">
            <span class="flex items-center gap-2">
              <span class="rounded bg-rose-50 px-1.5 py-0.5 font-semibold text-rose-600 dark:bg-rose-950 dark:text-rose-300">{{ row.status_code }}</span>
              <span class="truncate font-medium text-gray-900 group-hover:text-primary-600 dark:text-white">{{ row.requested_model || row.model || row.type }}</span>
              <time class="ml-auto shrink-0 tabular-nums text-gray-500 dark:text-dark-400" :datetime="row.created_at" :title="formatDateTime(row.created_at)">
                {{ formatDateTime(row.created_at).slice(-8) }}
              </time>
            </span>
            <span class="mt-1.5 block truncate text-gray-500 dark:text-dark-400">{{ row.message || row.type }}</span>
          </button>
        </div>
        <div v-else class="flex min-h-32 flex-1 flex-col items-center justify-center gap-2 text-sm text-gray-500 dark:text-dark-400">
          <template v-if="!overview.error_count_total">
            <Icon v-if="overview.request_count_total" name="checkCircle" class="h-7 w-7 text-emerald-500" />
            {{ t('admin.ops.personal.noFailures') }}
          </template>
          <template v-else-if="recentLoading">{{ t('common.loading') }}</template>
          <template v-else>{{ t(recentFailed ? 'admin.ops.personal.listFailed' : 'admin.ops.noData') }}</template>
        </div>
        <button type="button" class="flex items-center gap-2 border-t border-gray-100 pt-3 text-xs text-gray-500 hover:text-primary-600 dark:border-dark-700 dark:text-dark-400"
          @click="emit('openErrorDetails', 'upstream')">
          {{ t('admin.ops.upstreamErrors') }}
          <span class="ml-auto tabular-nums">429 · {{ number(overview.upstream_429_count) }}</span>
          <span class="tabular-nums">529 · {{ number(overview.upstream_529_count) }}</span>
          <span class="tabular-nums">{{ t('admin.ops.other') }} · {{ number(overview.upstream_error_count_excl_429_529) }}</span>
          <Icon name="chevronRight" size="sm" />
        </button>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import {
  opsAPI, type OpsDashboardOverview, type OpsErrorLog, type OpsErrorTrendResponse, type OpsThroughputTrendResponse
} from '@/api/admin/ops'
import { formatDateTime } from '../utils/opsFormatters'
import type { OpsRequestDetailsPreset } from './OpsRequestDetailsModal.vue'
import OpsRequestActivity from './OpsRequestActivity.vue'

const props = defineProps<{
  overview: OpsDashboardOverview | null
  traffic: OpsThroughputTrendResponse | null
  errors: OpsErrorTrendResponse | null
  loading: boolean
}>()
const emit = defineEmits<{
  openRequestDetails: [preset: OpsRequestDetailsPreset]
  openErrorDetails: [kind: 'request' | 'upstream']
  openError: [id: number]
  refresh: []
}>()
const { t, locale } = useI18n()
const number = (n: number) => n.toLocaleString(locale.value)
const duration = (ms?: number | null) =>
  ms == null ? '—' : ms < 1000 ? Math.round(ms) + ' ms' : (ms / 1000).toFixed(2) + ' s'

interface Metric {
  label: string
  value: string
  hint: string
  unit?: string
  preset?: OpsRequestDetailsPreset
}

const metrics = computed<Metric[]>(() => {
  const o = props.overview
  if (!o) return []
  const total = o.request_count_total
  const speed = o.output_tps?.avg
  return [
    {
      label: t('admin.ops.personal.successRate'),
      value: total ? (100 * o.success_count / total).toFixed(2) + '%' : '—',
      hint: t('admin.ops.personal.successOfTotal', { success: number(o.success_count), total: number(total) }),
      preset: { title: t('admin.ops.requestDetails.title'), kind: 'all' }
    },
    {
      label: t('admin.ops.avgTtft'), value: duration(o.ttft?.avg_ms),
      hint: 'P95 · ' + duration(o.ttft?.p95_ms),
      preset: { title: t('admin.ops.ttftLabel'), kind: 'success', sort: 'ttft_desc' }
    },
    {
      label: t('admin.ops.avgLatency'), value: duration(o.duration?.avg_ms),
      hint: 'P95 · ' + duration(o.duration?.p95_ms),
      preset: { title: t('admin.ops.latencyDuration'), kind: 'success', sort: 'duration_desc' }
    },
    {
      label: t('admin.ops.personal.outputSpeed'), value: speed == null ? '—' : speed.toFixed(1),
      unit: speed == null ? '' : 'tok/s',
      hint: t('admin.ops.outputTpsSamples', { count: o.output_tps ? number(o.output_tps.sample_count) : '—' })
    }
  ]
})

const recent = shallowRef<OpsErrorLog[]>([])
const recentLoading = ref(false)
const recentFailed = ref(false)
watch(() => props.overview, async (overview, _, onCleanup) => {
  recentFailed.value = false
  recentLoading.value = false
  if (!overview?.error_count_total) {
    recent.value = []
    return
  }
  let stale = false
  onCleanup(() => { stale = true })
  recentLoading.value = true
  try {
    const { items } = await opsAPI.listRequestErrors({
      page: 1, page_size: 3, view: 'all', sort_by: 'created_at', sort_order: 'desc',
      start_time: overview.start_time, end_time: overview.end_time,
      platform: overview.platform, group_id: overview.group_id ?? undefined
    })
    if (!stale) recent.value = items ?? []
  } catch {
    if (!stale) {
      recent.value = []
      recentFailed.value = true
    }
  } finally {
    if (!stale) recentLoading.value = false
  }
}, { immediate: true })
</script>
