<template>
  <BaseDialog :show="true" width="extra-wide" :title="'账号回看 · ' + account.name" @close="$emit('close')">
    <section class="review space-y-4 text-sm tabular-nums text-gray-700 dark:text-gray-200">
      <div class="flex flex-wrap items-center gap-3">
        <span class="text-xs text-gray-500">#{{ account.id }}</span>
        <select v-model.number="selection" aria-label="回看时段" class="input ml-auto !w-auto" :disabled="busy">
          <option :value="-1">近期记录</option>
          <option v-if="data?.id && !data.incidents.some(i => i.id === data?.id)" :value="data.id">
            {{ stamp(data.detected) }} · {{ label(data.verdict) }}
          </option>
          <option v-for="i in data?.incidents" :key="i.id" :value="i.id">
            {{ stamp(i.observed_at) }} · {{ i.prior_at ? '转为降智' : '初次检出' }}
          </option>
        </select>
        <button class="btn btn-secondary btn-sm" :disabled="busy" @click="read(selection)">刷新记录</button>
      </div>
      <p v-if="error" role="alert" class="text-rose-600">回看读取失败，请重试。</p>
      <p v-else-if="busy" class="text-gray-500">读取记录中…</p>
      <template v-else-if="data">
        <DeletionSnapshot v-if="data.deletion" :snapshot="data.deletion" />
        <div class="space-y-1 text-xs">
          <div v-if="!data.sources?.length" class="text-gray-500">未关联采购来源 · 成本未记录</div>
          <div v-for="s in data.sources" :key="s.id" class="flex flex-wrap items-center gap-3">
            <RouterLink
              class="text-primary-600 hover:underline"
              :to="{ path: '/admin/procurement', query: { view: 'orders', order: s.order_id } }"
              >{{ s.shop }} · {{ names[s.product] }} #{{ s.order_id }}</RouterLink
            >
            <span>{{ s.merchant_order }}</span
            ><span>购入 {{ dateTime(s.paid_at) }}</span
            ><span>启用 {{ dateTime(s.used_at) }}</span
            ><strong>合计 {{ money(s.total_cost ?? s.cost, s.currency) }}</strong>
            <span v-if="s.phone_cost">购号 {{ money(s.cost, s.currency) }} ＋ 接码 {{ money(s.phone_cost, s.currency) }}</span>
            <RouterLink v-for="id in s.phone_orders" :key="id" class="text-primary-600 hover:underline"
              :to="{ path: '/admin/procurement', query: { view: 'orders', order: id } }">接码单 #{{ id }}</RouterLink>
          </div>
        </div>
        <div
          v-if="data.id"
          class="rounded-lg border-l-4 px-4 py-3"
          :class="data.verdict === 'healthy' ? 'border-emerald-500 bg-emerald-50 dark:bg-emerald-950/40' :
            'border-amber-500 bg-amber-50 dark:bg-amber-950/40'"
        >
          <strong v-if="data.verdict === 'healthy' || data.prior_verdict === 'degraded'">
            <template v-if="data.prior">{{ stamp(data.prior) }} {{ label(data.prior_verdict) }} → </template>
            {{ stamp(data.detected) }} {{ label(data.verdict) }}
          </strong>
          <strong v-else-if="data.prior"
            >可能变化区间　{{ stamp(data.prior) }} 正常 → {{ stamp(data.detected) }} 降智</strong
          >
          <strong v-else>{{ stamp(data.detected) }} 首次观察到降智，缺少先前的正常检测</strong>
          <p class="mt-1 text-xs">
            通过音频测试判断是否接受音频输入。<template v-if="data.verdict === 'degraded'">检出后暂停属于后续处理。</template>
          </p>
        </div>
        <div>
          <p class="mb-2 text-xs text-gray-500">
            {{ data.prior_verdict === 'healthy' ? '前次正常检测' : data.id ? '所选检测' : '当前时间' }}前 10 分钟 ·
            并发按完整分钟统计，{{ data.metrics.minutes }} 分钟有占用记录
          </p>
          <div class="grid grid-cols-4 gap-3">
            <div v-for="item in metrics" :key="item[0]" class="rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-800">
              <div class="text-xs text-gray-500">{{ item[0] }}</div>
              <strong class="text-lg">{{ item[1] ?? '—' }}</strong>
            </div>
          </div>
          <p class="mt-2 text-xs text-gray-500">
            额度按实际采样间隔计算每分钟变化的百分点。样本不足、下降或跨重置显示 —。
          </p>
        </div>
        <nav class="flex gap-5 border-b dark:border-dark-700">
          <button
            v-for="(name, i) in tabs"
            :key="name"
            class="border-b-2 pb-2"
            :class="tab === i ? 'border-primary-500 text-primary-600 dark:text-primary-400' : 'border-transparent'"
            @click="tab = i"
          >
            {{ name }}
          </button>
        </nav>
        <div class="max-h-80 overflow-auto">
          <table v-if="tab === 0">
            <thead>
              <tr>
                <th>时间</th>
                <th>变化</th>
                <th>结果</th>
                <th>来源</th>
                <th>详情</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="e in data.events" :key="e.id" :class="phase(e.observed_at)">
                <td>{{ stamp(e.observed_at) }}</td>
                <td>{{ label(e.kind) }}</td>
                <td>
                  <span v-if="e.before_value && e.kind !== 'check'" class="text-gray-500"
                    >{{ label(e.before_value) }} → </span
                  ><b :class="e.after_value === 'degraded' ? 'text-rose-600' : ''">{{
                    e.kind === 'schedule' && e.after_value === 'degraded' ? '降智暂停' : label(e.after_value)
                  }}</b>
                </td>
                <td>{{ label(e.source) }}</td>
                <td class="whitespace-normal">{{ info(e) }}</td>
              </tr>
            </tbody>
          </table>
          <table v-else-if="tab === 1">
            <thead>
              <tr>
                <th>分钟</th>
                <th>峰值 / 平均</th>
                <th>发起</th>
                <th>完成 / 错误</th>
                <th>平均耗时</th>
                <th>输入 / 输出</th>
                <th>缓存读 / 写</th>
                <th>模型</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="m in data.minutes" :key="m.minute" :class="phase(m.minute)">
                <td>{{ stamp(m.minute).slice(0, -3) }}</td>
                <td :title="levels(m)">{{ m.peak ?? '—' }} / {{ m.mean ?? '—' }}</td>
                <td>{{ m.starts ?? '—' }}</td>
                <td>{{ m.completed ?? '—' }} / {{ m.errors ?? '—' }}</td>
                <td>{{ m.latency == null ? '—' : m.latency + ' ms' }}</td>
                <td>{{ m.input ?? '—' }} / {{ m.output ?? '—' }}</td>
                <td>{{ m.cached ?? '—' }} / {{ m.written ?? '—' }}</td>
                <td>{{ m.models || '—' }}</td>
              </tr>
            </tbody>
          </table>
          <table v-else>
            <thead>
              <tr>
                <th>更新时间</th>
                <th>5h 已用</th>
                <th>重置时间</th>
                <th>7d 已用</th>
                <th>重置时间</th>
                <th>来源</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="q in data.samples" :key="q.observed_at" :class="phase(q.observed_at)">
                <td>{{ stamp(q.observed_at) }}</td>
                <template v-for="key in windows" :key="key"
                  ><td class="w-32">
                    <div class="flex items-center gap-2">
                      <meter v-if="q[key] != null" :value="q[key] ?? 0" min="0" max="100" class="w-14"></meter
                      >{{ q[key] == null ? '—' : q[key] + '%' }}
                    </div>
                  </td>
                  <td>{{ stamp(key === 'five_used' ? q.five_reset : q.seven_reset) }}</td></template
                >
                <td>{{ label(q.source) }}</td>
              </tr>
            </tbody>
          </table>
          <p v-if="![data.events, data.minutes, data.samples][tab].length" class="py-8 text-center text-gray-500">
            该时段暂无记录
          </p>
        </div>
        <p class="text-xs text-gray-500">
          {{
            tab === 0
              ? '最近 300 条变化，时间从新到旧。'
              : tab === 1
                ? '开始和完成分别计时。悬停并发值可查看各并发持续时间。'
                : '每分钟取最后一次读数。'
          }}{{ data.prior ? ' 高亮显示两次检测之间的记录。较长空档仅展示两端的负载和额度。' : '' }}
        </p>
      </template>
    </section>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import DeletionSnapshot from './DeletionSnapshot.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { apiClient } from '@/api/client'
import { money, names, dateTime, type Stock } from '@/api/purchaseBook'

type Entry = {
  id: number
  observed_at: string
  kind: string
  before_value: string
  after_value: string
  source: string
  detail: Record<string, string | number>
}
type Minute = {
  minute: string
  starts: number
  peak: number
  mean: number
  levels_ms: Record<string, number>
  models: string
  completed: number
  errors: number
  latency: number
  input: number
  output: number
  cached: number
  written: number
}
type Sample = {
  observed_at: string
  source: string
  five_used: number | null
  seven_used: number | null
  five_reset: string
  seven_reset: string
}
interface Review {
  deletion?: import('@/api/admin/accountAudio').DeletionSnapshot
  sources: (Stock & { merchant_order: string })[]
  id: number | null
  prior: string | null
  prior_verdict: string
  verdict: string
  detected: string
  events: Entry[]
  minutes: Minute[]
  samples: Sample[]
  incidents: { id: number; prior_at: string | null; observed_at: string }[]
  metrics: {
    peak: number | null
    starts: number | null
    minutes: number
    five_rate: number | null
    seven_rate: number | null
  }
}
const props = defineProps<{ account: { id: number; name: string }; event?: number }>()
defineEmits<{ close: [] }>()
const data = ref<Review>()
const selection = ref(props.event ?? 0)
const busy = ref(false),
  error = ref(false),
  tab = ref(0)
const tabs = ['状态时间线', '实际并发与请求', '额度变化']
const windows = ['five_used', 'seven_used'] as const
const metrics = computed(() => {
  const m = data.value?.metrics
  return [
    ['并发峰值', m?.peak],
    ['请求开始', m?.starts],
    ['5h 消耗 / 分钟', m?.five_rate],
    ['7d 消耗 / 分钟', m?.seven_rate]
  ] as const
})
const labels: Record<string, string> = {
  account: '账号',
  added: '添加',
  removed: '本地移除',
  identity: '身份',
  changed: '已更新',
  schedule: '调度',
  enabled: '恢复调度',
  manual: '主动暂停',
  local: '手动操作',
  system: '系统',
  expiry: '到期',
  check: '降智检测',
  automatic_check: '自动检测',
  manual_check: '手动检测',
  auth: '认证',
  active: '正常',
  error: '异常',
  renewed: '已续期',
  healthy: '正常',
  degraded: '降智',
  inconclusive: '无法确认',
  limited: '受限',
  clear: '解除',
  exhausted: '用尽',
  available: '可用',
  reset: '重置',
  rate_limit: '限流',
  overload: '过载',
  restricted: '临时禁调',
  quota: '额度查询',
  business: '业务响应',
  quota_query: '额度查询',
  network: '网络或代理异常',
  upstream: '上游异常',
  forbidden: '无访问权限',
  throttled: '请求受限',
  no_data: '缺少额度数据',
  ok: '恢复正常',
  '401': '401 认证失败',
  purchase: '采购',
  bind: '关联来源',
  consume: '接码消耗',
  reauth: '重新授权',
  upstream_removed: '上游确认删除',
  audio_unsupported: '拒绝音频输入'
}
const label = (v: string) => labels[v] || names[v] || v
const stamp = (v?: string | null) => (v ? new Date(v).toLocaleString('sv-SE').slice(5) : '—')
function info(e: Entry) {
  const d = e.detail
  return [
    d.until && '截至 ' + stamp(String(d.until)),
    d.model,
    d.http_status && 'HTTP ' + d.http_status,
    d.reason && label(String(d.reason)),
    d.version && 'v' + d.version,
    d.interval_minutes && d.interval_minutes + ' 分钟'
  ]
    .filter(Boolean)
    .join(' · ')
}
const levels = (m: Minute) =>
  Object.entries(m.levels_ms || {})
    .map(([k, v]) => k + ' 并发 ' + v / 1000 + ' 秒')
    .join(' · ')
function phase(at: string) {
  const r = data.value
  return r?.prior && Date.parse(at) > Date.parse(r.prior) && Date.parse(at) <= Date.parse(r.detected)
    ? r.verdict === 'healthy' ? 'bg-emerald-50 dark:bg-emerald-950/40' : 'bg-amber-50 dark:bg-amber-950/40'
    : ''
}
let pending: AbortController | undefined
async function read(id: number) {
  pending?.abort()
  const task = new AbortController()
  pending = task
  busy.value = true
  error.value = false
  try {
    const res = await apiClient.get<Review>('/account-review/' + props.account.id, {
      params: { event: id },
      signal: task.signal
    })
    if (!task.signal.aborted) {
      data.value = res.data
      selection.value = res.data.id ?? -1
    }
  } catch {
    if (!task.signal.aborted) error.value = true
  } finally {
    if (!task.signal.aborted) busy.value = false
  }
}
watch(selection, (id) => {
  if (id !== (data.value?.id ?? -1)) void read(id)
})
void read(selection.value)
onUnmounted(() => pending?.abort())
</script>

<style scoped>
.review table {
  width: 100%;
  text-align: left;
  white-space: nowrap;
  font-size: 12px;
}
.review td,
.review th {
  padding: 9px 8px;
  border-bottom: 1px solid rgb(148 163 184 / 0.18);
}
.review th {
  position: sticky;
  top: 0;
  background: var(--lite-review-bg, #f8fafc);
  font-weight: 500;
  color: #64748b;
}
:global(.dark) .review th {
  background: #1f2937;
  color: #cbd5e1;
}
</style>
