<template>
  <AppLayout>
    <section class="space-y-4 text-sm tabular-nums text-gray-700 dark:text-gray-200">
      <div class="flex flex-wrap items-end gap-3">
        <DateRangePicker v-bind="period" :max-days="93" @change="period = $event; load()" />
        <label
          >来源<select v-model.number="merchant" class="input">
            <option :value="0">全部商家</option>
            <option :value="-1">未关联</option>
            <option v-for="[id, name] in shops" :key="id" :value="id">{{ name }} #{{ id }}</option>
          </select></label
        >
        <label
          >批次<select v-model.number="batch" class="input">
            <option :value="0">全部批次</option>
            <option v-for="o in books?.orders.filter((o) => o.product === 'account')" :key="o.id" :value="o.id">
              {{ o.shop }} #{{ o.id }}
            </option>
          </select></label
        >
        <label
          >账号<select v-model.number="account" class="input max-w-60">
            <option :value="0">全部账号</option>
            <option v-for="a in books?.accounts" :key="a.id" :value="a.id">{{ a.name }} #{{ a.id }}</option>
          </select></label
        >
        <button class="btn btn-primary" :disabled="busy" @click="load">查询</button>
      </div>
      <p v-if="error" class="text-rose-600" role="alert">{{ error }}</p>
      <p v-else-if="busy">正在汇总检测记录…</p>
      <template v-else-if="data">
        <div class="grid grid-cols-5 gap-3">
          <div v-for="m in metrics" :key="m[0]" class="card px-4 py-3">
            <span class="text-xs text-gray-500">{{ m[0] }}</span
            ><strong class="mt-1 block text-xl">{{ m[1] }}</strong>
          </div>
        </div>
        <div class="card space-y-4 p-4">
          <div class="flex flex-wrap items-center gap-4">
            <label
              >按<select v-model="dimension" class="input !inline-block !w-auto">
                <option v-for="item in dimensions" :key="item" :value="item">{{ item }}</option>
              </select></label
            >
            <template v-if="dimension === '负载'">
              <label
                >并发峰值 ≥ <input v-model.number="peak" type="number" min="1" class="input !inline-block !w-20"
              /></label>
              <label
                >5h 每分钟消耗 ≥
                <input v-model.number="rate" type="number" min="0" step="0.1" class="input !inline-block !w-20" />
                个百分点</label
              >
            </template>
            <button v-if="focus" class="text-primary-600" @click="focus = ''">清除分组 ×</button>
          </div>
          <div v-if="groups.length" class="max-h-64 space-y-2 overflow-auto">
            <button
              v-for="g in groups"
              :key="g.key"
              class="grid w-full grid-cols-[14rem_1fr_8rem_7rem] items-center gap-4 rounded p-1 text-left hover:bg-gray-50 dark:hover:bg-dark-800"
              @click="focus = focus === g.key ? '' : g.key"
            >
              <span class="truncate" :class="{ 'text-primary-600': focus === g.key }">{{ g.key }}</span>
              <span class="h-2 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700"
                ><span class="block h-full rounded-full bg-amber-500" :style="{ width: g.percent + '%' }"></span
              ></span>
              <b>{{ g.bad }} / {{ g.total }} · {{ g.percent.toFixed(1) }}%</b
              ><span class="text-xs text-gray-500">{{ g.total < 20 ? '样本较少' : '' }} {{ g.count }} 个账号</span>
            </button>
          </div>
          <p v-else class="py-4 text-center text-gray-500">暂无符合条件的可比时段</p>
          <p class="text-xs leading-5 text-gray-500">
            分子是正常转为降智的次数，分母含保持正常的时段。仅对比相同版本、模型和间隔的相邻自动检测。负载取前次正常之前
            10 分钟，缺失或跨重置的样本不参与负载分组。音频检测只反映输入支持情况，关联不代表原因。
          </p>
          <div v-if="data.truncated" class="flex flex-wrap items-center gap-3 text-xs text-amber-600">
            <span>当前汇总已加载的 {{ rows.length.toLocaleString() }} 条明确检测。无法确认次数按查询全时段统计。</span>
            <button class="btn btn-secondary btn-sm" :disabled="loadingMore || dirty" @click="more">
              {{ loadingMore ? '读取中…' : dirty ? '条件已变，请重新查询' : '加载更早的检测并合并统计' }}
            </button>
            <span v-if="moreError" role="alert">{{ moreError }}</span>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-for="(label, key) in categories"
            :key="key"
            class="rounded-md px-3 py-1.5 text-xs"
            :class="filter === key ? 'bg-primary-600 text-white' : 'bg-gray-100 dark:bg-dark-700'"
            @click="selectCategory(String(key))"
          >
            {{ label }} {{ count(String(key)) }}
          </button>
        </div>
        <div class="card max-h-96 overflow-auto">
          <table class="w-full whitespace-nowrap text-left text-xs">
            <thead>
              <tr>
                <th>检测时间</th>
                <th>账号 / 来源</th>
                <th>判定</th>
                <th>模型 / 间隔</th>
                <th>峰值 / 发起</th>
                <th>5h / 7d 每分钟</th>
                <th>同分钟转变</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in visible.slice(0, limit)" :key="r.id">
                <td>{{ dateTime(r.observed_at) }}</td>
                <td>
                  <button class="text-primary-600 hover:underline" @click="review = r">{{ r.name }}</button> ·
                  {{ r.shop || '未关联' }}
                </td>
                <td :class="r.verdict === 'degraded' ? 'text-rose-600' : ''">
                  {{
                    transition(r)
                      ? '转为降智'
                      : r.verdict === 'healthy'
                        ? '正常'
                        : r.prior_verdict
                          ? '持续降智'
                          : '初次检出'
                  }}
                  · {{ categories[r.coverage] }}
                </td>
                <td>{{ r.model || '—' }} / {{ r.interval_minutes || '—' }} 分</td>
                <td>{{ r.peak ?? '—' }} / {{ r.starts ?? '—' }}</td>
                <td>{{ r.five_rate ?? '—' }} / {{ r.seven_rate ?? '—' }}</td>
                <td>{{ simultaneous.get(dateTime(r.observed_at))?.size || 0 }} 个账号</td>
              </tr>
            </tbody>
          </table>
          <p v-if="!visible.length" class="py-6 text-center text-gray-500">暂无记录</p>
          <button v-if="visible.length > limit" class="w-full py-3 text-primary-600" @click="limit += 100">
            显示更多
          </button>
        </div>
      </template>
      <AccountReview
        v-if="review"
        :account="{ id: review.account_id, name: review.name }"
        :event="review.id"
        @close="review = undefined"
      />
    </section>
  </AppLayout>
</template>
<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import { dateRange, rangeBounds } from '@/utils/dateRange'
import { ref, shallowRef, computed, onMounted, watch } from 'vue'
import { useStorage } from '@vueuse/core'
import { apiClient } from '@/api/client'
import { bookAPI, dateTime, type Books } from '@/api/purchaseBook'
import AccountReview from '@/components/account/AccountReview.vue'
type Row = {
  id: number
  account_id: number
  name: string
  shop: string
  merchant_id: number
  order_id: number
  prior_verdict: string
  observed_at: string
  verdict: string
  coverage: string
  peak: number | null
  starts: number | null
  five_rate: number | null
  seven_rate: number | null
  interval_minutes: string
  model: string
  age_hours: number | null
}
const period = ref(dateRange('7days'))
const initial = new URLSearchParams(window.location.search)
const account = ref(Number(initial.get('account')) || 0),
  merchant = ref(Number(initial.get('merchant')) || 0),
  batch = ref(Number(initial.get('batch')) || 0),
  error = ref(''),
  busy = ref(false),
  review = ref<Row>()
type Analysis = { rows: Row[]; uncertain: number; truncated: boolean }
const books = shallowRef<Books>(), data = shallowRef<Analysis>()
const loadingMore = ref(false), moreError = ref('')
const selection = computed(() => [period.value.preset, period.value.startDate, period.value.endDate, account.value, merchant.value, batch.value].join('|'))
const lastQuery = ref('')
const dirty = computed(() => lastQuery.value !== selection.value)
let queryVersion = 0
const shops = computed(() => new Map(books.value?.orders.map((o) => [o.merchant_id, o.shop])))
const categories: Record<string, string> = {
  all: '全部',
  paired: '相邻自动检测',
  first: '首次观察',
  manual: '含手动检测',
  gap: '检测空档',
  different: '条件变化',
  ongoing: '前次已降智'
}
const dimensions = ['负载', '账号', '模型', '时段', '来源', '批次', '启用时长', '间隔']
const dimension = ref('负载'),
  focus = ref(''),
  filter = ref('all'),
  limit = ref(100)
const peak = useStorage('lite.analysis.peak', 3),
  rate = useStorage('lite.analysis.rate', 1)
const transition = (r: Row) => r.prior_verdict === 'healthy' && r.verdict === 'degraded'
const rows = computed(() => data.value?.rows ?? [])
const paired = computed(() => rows.value.filter((r) => r.coverage === 'paired'))
const metrics = computed(
  () =>
    [
      ['转为降智（含手动）', rows.value.filter(transition).length],
      ['可比时段', paired.value.length],
      ['独立账号', new Set(rows.value.map((r) => r.account_id)).size],
      ['首次观察即降智', rows.value.filter((r) => !r.prior_verdict && r.verdict === 'degraded').length],
      ['无法确认', data.value?.uncertain ?? 0]
    ] as const
)
const simultaneous = computed(() => {
  const m = new Map<string, Set<number>>()
  for (const r of rows.value.filter(transition)) {
    const k = dateTime(r.observed_at)
    if (!m.has(k)) m.set(k, new Set())
    m.get(k)?.add(r.account_id)
  }
  return m
})
function selectCategory(key:string) {
  filter.value=key
  focus.value=''
  limit.value=100
}
function group(r: Row) {
  switch (dimension.value) {
    case '账号':
      return r.name + ' #' + r.account_id
    case '来源':
      return r.merchant_id ? r.shop + ' #' + r.merchant_id : '未关联'
    case '模型':
      return r.model || '未知'
    case '时段':
      return dateTime(r.observed_at).slice(11, 13) + ' 时'
    case '批次':
      return r.order_id ? '#' + r.order_id : '未关联'
    case '启用时长':
      return r.age_hours == null || r.age_hours < 0
        ? '未知'
        : r.age_hours < 24
          ? '不足 1 天'
          : r.age_hours < 168
            ? '1 至 7 天'
            : '7 天以上'
    case '间隔':
      return (r.interval_minutes || '未知') + ' 分钟'
  }
  if (r.peak == null || r.five_rate == null) return ''
  const high = r.peak >= peak.value,
    fast = r.five_rate >= rate.value
  return high && fast ? '高并发且消耗快' : high ? '仅高并发' : fast ? '仅消耗快' : '两者均未出现'
}
const groups = computed(() => {
  const m = new Map<string, Row[]>()
  for (const r of paired.value) {
    const key = group(r)
    if (!key) continue
    if (!m.has(key)) m.set(key, [])
    m.get(key)?.push(r)
  }
  return [...m].map(([key, items]) => {
    const bad = items.filter(transition).length
    return {
      key,
      bad,
      total: items.length,
      count: new Set(items.map((i) => i.account_id)).size,
      percent: (100 * bad) / items.length
    }
  })
})
const count = (k: string) => (k === 'all' ? rows.value.length : rows.value.filter((r) => r.coverage === k).length)
const visible = computed(() =>
  rows.value.filter((r) =>
    focus.value
      ? r.coverage === 'paired' && group(r) === focus.value
      : filter.value === 'all' || r.coverage === filter.value
  )
)
watch([dimension, peak, rate], () => (focus.value = ''))
let queriedRange = rangeBounds(period.value)
function queryParams() {
  return { ...queriedRange, account: account.value, merchant: merchant.value, batch: batch.value }
}
async function more() {
  const current = data.value
  if (!current?.truncated || dirty.value || loadingMore.value || busy.value) return
  const before = current.rows[current.rows.length - 1]?.id
  if (!before) return
  const version = queryVersion
  loadingMore.value = true
  moreError.value = ''
  try {
    const params = { ...queryParams(), before }
    const next = (await apiClient.get<Analysis>('/procurement/analysis', { params })).data
    if (version !== queryVersion || dirty.value) return
    data.value = { rows: current.rows.concat(next.rows), uncertain: current.uncertain, truncated: next.truncated }
  } catch (e) {
    if (version === queryVersion) moreError.value = (e as Error).message || '读取失败，请重试'
  } finally {
    if (version === queryVersion) loadingMore.value = false
  }
}
async function load() {
  const version = ++queryVersion
  loadingMore.value = false
  moreError.value = ''
  queriedRange = rangeBounds(period.value)
  lastQuery.value = selection.value
  limit.value = 100
  busy.value = true
  error.value = ''
  focus.value = ''
  try {
    const next = (await apiClient.get<Analysis>('/procurement/analysis', { params: queryParams() })).data
    if (version === queryVersion) data.value = next
  } catch (e) {
    if (version === queryVersion) error.value = (e as Error).message || '分析读取失败'
  } finally {
    if (version === queryVersion) busy.value = false
  }
}
onMounted(() => {
  void bookAPI
    .read()
    .then((b) => (books.value = b))
    .catch(() => (error.value = '筛选项读取失败'))
  void load()
})
</script>
<style scoped>
label {
  font-size: 12px;
}
th,
td {
  padding: 10px 15px;
  border-bottom: 1px solid rgb(148 163 184 / 0.18);
}
th {
  font-weight: 500;
  color: #8793a6;
}
</style>
