<template>
  <AppLayout>
    <section class="activity space-y-4 text-sm text-gray-700 dark:text-gray-200">
      <form class="flex flex-wrap items-center gap-2" @submit.prevent="search">
        <select v-model="filters.scope" class="input !w-auto" aria-label="操作范围" @change="search">
          <option value="">全部操作</option>
          <option v-for="(name, key) in scopes" :key="key" :value="key">{{ name }}</option>
        </select>
        <select v-model="filters.outcome" class="input !w-auto" aria-label="操作结果" @change="search">
          <option value="">全部结果</option>
          <option v-for="(name, key) in outcomes" :key="key" :value="key">{{ name }}</option>
        </select>
        <DateRangePicker v-bind="period" allow-all precise :quick="shortPresets" @change="period = $event; search()" />
        <button class="btn btn-primary ml-auto" :disabled="loading">查询</button>
        <button class="btn btn-secondary" type="button" @click="reset()">重置</button>
        <button class="btn btn-secondary" type="button" :disabled="!rows.length" @click="exportRows">导出已加载记录</button>
        <div class="flex w-full items-center gap-2">
          <input v-model.trim="filters.trace" type="search" maxlength="64" class="input !w-96 font-mono"
            placeholder="追踪编号" aria-label="追踪编号" />
          <input v-model="filters.order" type="number" min="1" step="1" class="input !w-32" placeholder="采购批次" aria-label="采购批次" />
          <input v-model="filters.account" type="number" min="1" step="1" class="input !w-32" placeholder="账号编号" aria-label="账号编号" />
          <input v-model="filters.job" type="number" min="1" step="1" class="input !w-32" placeholder="授权任务" aria-label="授权任务" />
          <span class="ml-auto text-xs text-gray-500" role="status">{{ notice || (loading ? '读取中…' : '已加载 ' + rows.length + ' 条') }}</span>
        </div>
      </form>
      <div v-if="error" role="alert" class="text-rose-600">{{ error }}</div>
      <div class="card overflow-x-auto">
        <table class="w-full text-left">
          <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-800 dark:text-gray-400">
            <tr><th>时间</th><th>范围</th><th>操作</th><th>结果</th><th>详情与原因</th><th>耗时</th><th>追踪编号</th></tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <template v-for="row in rows" :key="row.id">
              <tr class="hover:bg-gray-50 dark:hover:bg-dark-800">
                <td class="whitespace-nowrap tabular-nums text-xs text-gray-500">{{ localTimestamp(row.occurred_at) }}</td>
                <td class="whitespace-nowrap">{{ scopes[row.scope] || row.scope }}</td>
                <td>
                  <button type="button" class="font-medium hover:underline" :aria-expanded="selected === row.id"
                    @click="selected = selected === row.id ? undefined : row.id">{{ labels[row.step] || row.step }} {{ selected === row.id ? '−' : '+' }}</button>
                  <div class="flex gap-2 text-xs text-gray-500">
                    <button v-if="row.order_id" @click="focus('order', row.order_id)">批次 #{{ row.order_id }}</button>
                    <button v-if="row.account_id" @click="focus('account', row.account_id)">账号 #{{ row.account_id }}</button>
                    <button v-if="row.job_id" @click="focus('job', row.job_id)">任务 #{{ row.job_id }}</button>
                  </div>
                </td>
                <td><span class="rounded-md px-2 py-1 text-xs font-medium" :class="tone(row.outcome)">{{ outcomes[row.outcome] || row.outcome }}</span></td>
                <td class="max-w-md break-words text-xs leading-5">{{ summary(row) }}</td>
                <td class="whitespace-nowrap text-xs tabular-nums">{{ row.info.duration_ms != null ? row.info.duration_ms + ' ms' : '—' }}</td>
                <td><button class="font-mono text-xs text-primary-600 hover:underline dark:text-primary-400"
                  :title="row.trace_id + ' · 查看完整过程'" @click="focus('trace', row.trace_id)">{{ row.trace_id.slice(0, 10) }}</button></td>
              </tr>
              <tr v-if="selected === row.id" class="bg-gray-50 text-xs dark:bg-dark-800">
                <td colspan="7">
                  <div class="flex items-center gap-4">
                    <code>{{ row.trace_id }}</code>
                    <button type="button" class="text-primary-600 hover:underline" @click="focus('trace', row.trace_id)">查看完整过程</button>
                    <button v-if="row.info.lookup_trace" class="text-primary-600 hover:underline" @click="focus('trace', String(row.info.lookup_trace))">查看商家询价</button>
                    <button type="button" class="ml-auto hover:underline" @click="copy(row)">复制诊断记录</button>
                  </div>
                  <div v-if="row.local && Object.keys(row.local).length" class="mt-3 rounded-lg bg-white px-3 py-2 dark:bg-dark-900">
                    <p class="text-gray-500">当前关联资料 · 仅本机查看，复制和导出时省略</p>
                    <div class="mt-1 flex flex-wrap gap-x-5 gap-y-1">
                      <span v-for="(value, key) in row.local" :key="key" class="select-all break-all">{{ fieldLabels[key] || key }}&emsp;{{ value }}</span>
                    </div>
                  </div>
                  <dl class="mt-3 flex flex-wrap gap-x-6 gap-y-2">
                    <div v-for="(value, key) in row.info" :key="key">
                      <dt class="text-gray-500">{{ fieldLabels[key] || key }}</dt>
                      <dd class="mt-1 font-medium">{{ displayValue(key, value, row.step) }}</dd>
                    </div>
                  </dl>
                </td>
              </tr>
            </template>
            <tr v-if="!rows.length && !loading && !error"><td colspan="7" class="text-center text-gray-500">没有符合条件的操作记录</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="more" class="flex justify-center"><button class="btn btn-secondary" :disabled="loading" @click="load(true)">加载更早记录</button></div>
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import { dateRange, rangeBounds, shortPresets } from '@/utils/dateRange'
import { onMounted, onScopeDispose, reactive, ref, shallowRef } from 'vue'
import { apiClient } from '@/api/client'
import { download } from '@/api/purchaseBook'
import { diagnosticRow, labels, outcomes, scopes, fieldLabels, displayValue, summary, type OperationEntry } from './operationLog'

const defaults = { trace: '', scope: '', outcome: '', account: '', order: '', job: '' }
const period = ref(dateRange('all'))
const filters = reactive({ ...defaults })
const initial = new URLSearchParams(window.location.search)
for (const key of ['trace', 'account', 'order', 'job'] as const) filters[key] = initial.get(key) || ''
const rows = shallowRef<OperationEntry[]>([])
const selected = ref<number>()
const loading = ref(false)
const more = ref(false)
const error = ref('')
const notice = ref('')
const localTimestamp = (s: string) => new Date(s).toLocaleString('sv-SE')
let query: Record<string, string> = {}
let request: AbortController | undefined
function tone(outcome: string) {
  if (outcome === 'failed') return 'bg-rose-50 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
  if (['attention', 'retry'].includes(outcome)) return 'bg-amber-50 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}
function search() {
  query = Object.fromEntries(Object.entries(filters).filter(([, v]) => v !== ''))
  if (period.value.preset !== 'all') Object.assign(query, rangeBounds(period.value))
  selected.value = undefined
  void load(false)
}
function reset() {
  period.value = dateRange('all')
  Object.assign(filters, defaults)
  search()
}
function focus(key: 'trace' | 'order' | 'job' | 'account', value: string | number) {
  period.value = dateRange('all')
  Object.assign(filters, defaults, { [key]: String(value) })
  search()
}
async function load(append: boolean) {
  request?.abort()
  const current = new AbortController()
  request = current
  loading.value = true
  error.value = notice.value = ''
  const last = append ? rows.value[rows.value.length - 1] : undefined
  if (!append) {
    rows.value = []
    more.value = false
  }
  try {
    const { data } = await apiClient.get<OperationEntry[]>('/activity', {
      params: { ...query, before: last?.occurred_at, before_id: last?.id }, signal: current.signal
    })
    if (current.signal.aborted) return
    more.value = data.length > 50
    rows.value = [...rows.value, ...data.slice(0, 50)]
  } catch (e) {
    if (!current.signal.aborted) error.value = (e as Error).message || '读取失败，请重新查询'
  } finally {
    if (!current.signal.aborted) loading.value = false
  }
}
async function copy(row: OperationEntry) {
  try {
    await navigator.clipboard.writeText(JSON.stringify(diagnosticRow(row), null, 2))
    notice.value = '已复制当前记录'
  } catch {
    notice.value = '复制失败，可导出已加载记录'
  }
}
function exportRows() {
  download(new Blob([JSON.stringify(rows.value.map(diagnosticRow), null, 2)], { type: 'application/json' }), 'Lite-操作日志-' + Date.now() + '.json')
}
onMounted(search)
onScopeDispose(() => request?.abort())
</script>

<style scoped>
.activity td, .activity th { @apply px-3 py-3; }
.activity th, .activity td:nth-child(4) { white-space: nowrap; }
</style>
