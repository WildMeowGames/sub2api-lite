<template>
  <article class="account-card flex min-w-0 flex-col gap-2 rounded-xl border bg-white px-3.5 pb-2 pt-3 text-gray-900 shadow-sm transition-colors dark:bg-dark-800 dark:text-gray-100"
    :class="selected ? 'border-primary-500 ring-1 ring-primary-400' : 'border-gray-200 hover:border-primary-300 dark:border-dark-700 dark:hover:border-primary-600'">
    <div class="flex items-center gap-2">
      <input type="checkbox" :checked="selected" :aria-label="(zh ? '选择 ' : 'Select ') + account.name"
        class="h-4 w-4 shrink-0 cursor-pointer rounded border-gray-300 accent-primary-600" @change="emit('select')" />
      <button class="min-w-0 flex-1 truncate text-left text-sm font-semibold hover:text-primary-600" :title="account.name" @click="emit('details')">{{ account.name }}</button>
      <button v-if="!overview?.deletion || account.schedulable" role="switch" :aria-checked="account.schedulable" :disabled="pending"
        :title="toggleLabel" :aria-label="toggleLabel + ' ' + account.name"
        :class="account.schedulable ? 'bg-primary-500 hover:bg-primary-600' : 'bg-gray-300 dark:bg-dark-500'"
        class="relative h-[18px] w-8 shrink-0 rounded-full transition-colors disabled:opacity-50" @click="emit('schedule')">
        <span class="absolute left-0.5 top-0.5 h-3.5 w-3.5 rounded-full bg-white shadow-sm transition-transform" :class="{ 'translate-x-3.5': account.schedulable }" />
      </button>
    </div>
    <div class="flex min-w-0 items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
      <button class="inline-flex shrink-0 items-center gap-1.5 font-medium" :class="status.color" :title="account.error_message || status.text" @click="emit('details')">
        <span class="h-1.5 w-1.5 rounded-full bg-current"></span>{{ status.text }}
      </button>
      <span class="min-w-0 truncate capitalize" :title="plan">{{ plan }}</span>
      <span v-if="canSetTraining(account)" class="shrink-0 truncate text-[11px]"
        :title="t('admin.accounts.trainingSharing') + ' · ' + t(trainingStatusKey(account.extra?.privacy_mode))">
        {{ t(trainingStatusKey(account.extra?.privacy_mode)) }}
      </span>
      <span class="ml-auto shrink-0 tabular-nums" :title="t('admin.accounts.columns.capacity')">
        <template v-if="account.extra?.concurrency_mode === 'fixed'">{{ zh ? '固定' : 'Fixed' }} {{ account.current_concurrency ?? 0 }}/{{ account.concurrency }}</template>
        <template v-else>{{ zh ? '自动并发' : 'Auto' }} {{ account.current_concurrency ?? 0 }}</template>
      </span>
    </div>
    <AccessSnapshot v-if="snapshot" :snapshot="snapshot" />
    <button v-else class="flex min-h-9 flex-col justify-center gap-1 rounded text-left text-[11px] leading-4 tabular-nums" @click="emit('details')">
      <span v-for="meter in meters" :key="meter.label" class="flex w-full items-center gap-1.5" :title="meter.hint">
        <span class="w-5 shrink-0 font-medium text-gray-500 dark:text-gray-400">{{ meter.label }}</span>
        <span class="quota-track relative h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-slate-200 dark:bg-dark-700" aria-hidden="true">
          <span v-if="meter.used != null" class="quota-used block h-full rounded-full"
            :class="meter.used >= 100 ? 'bg-[#ee6464] dark:bg-[#e75c64]' : meter.used >= 80 ? 'bg-[#f2a51b] dark:bg-[#f5b239]' : 'bg-[#12b981] dark:bg-[#2dd49a]'"
            :style="{ width: percentWidth(meter.used) }"></span>
          <span v-if="meter.recovery != null" class="quota-recovery absolute inset-y-0 left-0 rounded-full bg-[#29bb92] dark:bg-[#30c99c]"
            :style="{ width: percentWidth(meter.recovery) }"></span>
        </span>
        <span class="w-9 shrink-0 text-right text-xs font-medium"
          :class="{ 'text-[#c43b43] dark:text-[#ff8585]': meter.used != null && meter.used >= 100 }">
          <span class="sr-only">{{ zh ? '已用' : 'Used ' }}</span>{{ meter.used == null ? '—' : Math.floor(meter.used) + '%' }}
        </span>
        <span v-if="!compact && account.type !== 'apikey'" class="w-14 shrink-0 whitespace-nowrap pl-0.5"
          :class="meter.recovery != null ? 'font-medium text-[#078467] dark:text-[#4ed9ac]' : 'text-gray-500 dark:text-gray-400'">
          <span v-if="meter.reset && meter.reset.end > now" class="sr-only">{{ zh ? '距重置' : 'Resets in ' }}</span>
          <time v-if="meter.reset" :datetime="meter.reset.at">{{ formatTimeLeft(meter.reset.end - now) }}</time>
          <span v-else>—</span>
        </span>
      </span>
      <span v-if="!meters.length" class="text-xs text-gray-500 dark:text-gray-400">{{ usageText }}</span>
    </button>
    <button v-if="!snapshot && overview?.quota_error" class="truncate text-left text-[11px] text-amber-700 dark:text-amber-400" @click="emit('review')">额度查询 · {{ quotaErrors[overview.quota_error] || '上游异常' }}</button>
    <div v-if="account.type !== 'apikey' && !account.parent_account_id" class="flex min-w-0 items-center gap-2 text-[11px] tabular-nums text-gray-500 dark:text-gray-400" data-testid="audio-check">
      <button v-if="!snapshot" type="button" class="shrink-0 rounded bg-primary-50 px-2 py-1 font-medium text-primary-700 hover:bg-primary-100 disabled:opacity-50 dark:bg-primary-900/30 dark:text-primary-300"
        :disabled="audioBusy || !overview?.testable" :title="zh ? '检测当前账号是否降智，按系统设置处理结果' : 'Check this account for degradation using system settings'" @click="emit('audio')">
        {{ audioBusy ? (zh ? '检测中' : 'Checking') : (zh ? '降智检测' : 'Check for degradation') }}
      </button>
      <button class="shrink-0 font-medium underline decoration-dotted underline-offset-4" :class="audioColor" :title="[audioHint, zh ? '打开账号回看' : 'View history'].filter(Boolean).join(' · ')" @click="emit('review')">{{ audioLabel }}</button>
      <time v-if="overview?.audio" :datetime="overview.audio.checked_at" :title="formatDateTime(overview.audio.checked_at)" class="ml-auto truncate">{{ shortDate(overview.audio.checked_at) }}</time>
    </div>
    <div v-if="!snapshot && !account.schedulable && overview?.disable_reason" class="flex items-center justify-between gap-1 text-[11px] tabular-nums text-gray-500 dark:text-gray-400" data-testid="disable-info">
      <span :class="{ 'text-rose-600 dark:text-rose-400': overview.disable_reason === 'degraded' }">
        {{ overview.disable_reason === 'degraded' ? (zh ? '降智禁用' : 'Paused for degradation') : (zh ? '主动禁用' : 'Manually disabled') }}
      </span>
      <time v-if="overview.disabled_at" :datetime="overview.disabled_at" :title="formatDateTime(overview.disabled_at)">{{ shortDate(overview.disabled_at) }}</time>
      <span v-else>—</span>
    </div>
    <template v-if="!compact && !snapshot">
      <div v-if="account.platform === 'openai' && account.type === 'oauth'" class="space-y-1.5">
        <div class="flex flex-wrap items-center justify-between gap-x-1 text-[11px] tabular-nums text-gray-500 dark:text-gray-400">
          <span>{{ t('admin.accounts.usageWindow.quotaObservedAt') }}</span>
          <time v-if="observedAt" :datetime="observedAt">{{ formatDateTime(observedAt) }}</time>
          <span v-else>—</span>
        </div>
        <div v-if="authFailed || usageError || usage?.error || usage?.error_code" role="alert" class="text-[11px] text-amber-700 dark:text-amber-300">
          <template v-if="authFailed">
            {{ zh ? '401 认证失败' : '401 Unauthorized' }}{{ hasReading ? (zh ? '，显示上次额度' : ' · Previous quota shown') : '' }}
          </template>
          <template v-else>{{ t(hasReading ? 'admin.accounts.usageWindow.quotaRefreshFailedCached' : 'admin.accounts.usageWindow.quotaRefreshFailedUnknown') }}</template>
        </div>
        <OpenAIQuotaResetCell :account="account" @quota-checked="emit('quota-checked')" @account-updated="emit('updated', $event)" @reset="emit('query')">
          <template #pre-actions>
            <button type="button" data-testid="query-usage" class="inline-flex items-center gap-0.5 text-primary-600 hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/30"
              :disabled="usageLoading" @click="emit('query')">
              <Icon name="refresh" class="!h-2.5 !w-2.5" :stroke-width="2" :class="{ 'animate-spin': usageLoading }" />
              {{ t('admin.accounts.usageWindow.activeQuery') }}
            </button>
          </template>
        </OpenAIQuotaResetCell>
      </div>
      <div class="mt-auto flex items-center gap-1 text-xs text-gray-500 dark:text-gray-400">
        <span>{{ t('admin.accounts.columns.priority') }}</span>
        <AccountPriorityCell :account="account" @updated="emit('updated', $event)" @error="emit('error', $event)" />
        <button class="card-action ml-auto gap-1 !text-primary-600 dark:!text-primary-400" data-testid="card-stats" @click="emit('stats')">
          <Icon name="chartBar" size="sm" />{{ zh ? '统计' : 'Stats' }}
        </button>
      </div>
    </template>
    <div :class="{ 'mt-auto': compact }" class="flex items-center gap-0.5 border-t border-gray-100 pt-1.5 dark:border-dark-700">
      <button class="mr-auto min-w-0 truncate text-xs text-gray-500 hover:text-primary-600 dark:text-gray-400" @click="emit('stats')">
        {{ zh ? '今日 ' : 'Today ' }}{{ stats ? stats.requests.toLocaleString() : '—' }}{{ zh ? ' 次' : ' req' }}
        <span v-if="stats?.cost"> · &#36;{{ stats.cost.toFixed(2) }}</span>
      </button>
      <button class="card-action" :title="zh ? '详情' : 'Details'" @click="snapshot ? emit('review') : emit('details')">{{ zh ? '详情' : 'Details' }}</button>
      <button v-if="!snapshot" class="card-action" :aria-label="t('common.edit')" :title="t('common.edit')" @click="emit('edit')"><Icon name="edit" size="sm" /></button>
      <button class="card-action hover:!text-red-500" :aria-label="t('common.delete')" :title="t('common.delete')" @click="emit('delete')"><Icon name="trash" size="sm" /></button>
      <button v-if="!overview?.deletion" class="card-action" :aria-label="t('common.more')" :title="t('common.more')" @click="emit('more', $event)"><Icon name="more" size="sm" /></button>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AccessSnapshot from './AccessSnapshot.vue'
import AccountPriorityCell from './AccountPriorityCell.vue'
import OpenAIQuotaResetCell from './OpenAIQuotaResetCell.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Account, AccountListItem, AccountUsageInfo, UsageProgress, WindowStats } from '@/types'
import { canSetTraining, trainingStatusKey } from '@/utils/trainingSharing'
import { formatDateTime } from '@/utils/format'
import type { AccountOverview } from '@/api/admin/accountAudio'

const props = defineProps<{
  account: AccountListItem
  overview?: AccountOverview
  audioBusy?: boolean
  compact?: boolean
  selected: boolean
  pending: boolean
  stats?: WindowStats
  usage?: AccountUsageInfo | null
  usageError?: string | null
  usageLoading: boolean
  now: number
}>()
const emit = defineEmits<{
  audio: []
  review: []
  'quota-checked': []
  query: []; updated: [account: Account]; error: [message: string]
  select: []; schedule: []; details: []; stats: []; edit: []; delete: []; more: [event: MouseEvent]
}>()
const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const shortDate = (value: string) => formatDateTime(value).replace(/^\d{4}[/-]/, '')
const quotaErrors:Record<string,string>={network:'网络或代理异常',no_data:'缺少额度读数',throttled:'请求受限',forbidden:'没有访问权限','401':'401 认证失败'}
const audioLabel = computed(() => {
  if (props.overview?.audio?.http_status === 401) return zh.value ? '401 认证失败' : '401 Unauthorized'
  switch (props.overview?.audio?.verdict) {
    case 'healthy': return zh.value ? '正常' : 'OK'
    case 'degraded': return zh.value ? '降智' : 'Degraded'
    case 'inconclusive': return zh.value ? '无法判断' : 'Unknown'
    default: return zh.value ? '未检测' : 'Unchecked'
  }
})
const audioColor = computed(() => {
  if (props.overview?.audio?.http_status === 401) return 'text-rose-600 dark:text-rose-400'
  switch (props.overview?.audio?.verdict) {
    case 'healthy': return 'text-emerald-700 dark:text-emerald-400'
    case 'degraded': return 'text-rose-600 dark:text-rose-400'
    case 'inconclusive': return 'text-amber-700 dark:text-amber-300'
    default: return ''
  }
})
const audioHint = computed(() => {
  const check = props.overview?.audio
  if (!check) return ''
  const source = check.automatic ? (zh.value ? '自动检测' : 'Automatic') : (zh.value ? '手动检测' : 'Manual')
  return [source, audioLabel.value, check.http_status ? 'HTTP ' + check.http_status : ''].filter(Boolean).join(' · ')
})
const toggleLabel = computed(() => props.account.schedulable ? (zh.value ? '暂停调度' : 'Pause scheduling') : (zh.value ? '恢复调度' : 'Resume scheduling'))
const plan = computed(() => {
  const a = props.account
  if (a.type === 'apikey') return 'API Key'
  if (a.parent_account_id) return 'Spark'
  return String(a.credentials?.plan_type || a.parent_plan_type || 'OAuth')
})
const authFailed = computed(() => props.usage?.error_code === 'unauthenticated' ||
  (props.account.status === 'error' && /\b401\b/.test(props.account.error_message || '')))
const snapshot = computed(() => props.overview?.verification ?? props.overview?.deletion)
const status = computed(() => {
  const a = props.account
  const future = (value?: string | null) => !!value && Date.parse(value) > props.now
  const bad = 'text-rose-600 dark:text-rose-400'
  const warn = 'text-amber-600 dark:text-amber-400'
  if (props.overview?.category === 'verification') return { text: zh.value ? '需二验' : 'Verification required', color: warn }
  if (props.overview?.category === 'deleted') return { text: zh.value ? '已封禁' : 'Banned', color: bad }
  if (authFailed.value) return { text: zh.value ? '异常 401' : 'Error 401', color: bad }
  if (a.status === 'error') return { text: t('admin.accounts.status.error'), color: bad }
  if (!a.schedulable && props.overview?.category === 'degraded') return { text: zh.value ? '降智暂停' : 'Paused for degradation', color: bad }
  if (a.expires_at && a.expires_at * 1000 <= props.now) return { text: t('admin.accounts.expired'), color: bad }
  if (a.status !== 'active') return { text: t('admin.accounts.status.inactive'), color: warn }
  if (!a.schedulable) return { text: zh.value ? '已暂停' : 'Paused', color: 'text-gray-500 dark:text-gray-400' }
  const overview = props.overview
  if (overview?.five_full || overview?.seven_full) {
    const window = overview.five_full && overview.seven_full ? '5h / 7d' : overview.five_full ? '5h' : '7d'
    return { text: window + (zh.value ? ' 用尽' : ' exhausted'), color: warn }
  }
  if (future(a.rate_limit_reset_at)) return { text: t('admin.accounts.status.rateLimited'), color: warn }
  if (future(a.overload_until)) return { text: t('admin.accounts.status.overloaded'), color: warn }
  if (future(a.temp_unschedulable_until)) return { text: t('admin.accounts.status.tempUnschedulable'), color: warn }
  if (overview?.category === 'restricted') return { text: zh.value ? '其他受限' : 'Other limits', color: warn }
  if (props.overview?.category === 'unconfirmed') return { text: zh.value ? '待确认' : 'Unknown', color: warn }
  return { text: t('admin.accounts.status.active'), color: 'text-emerald-600 dark:text-emerald-400' }
})
const hourMs = 60 * 60 * 1000
const percentWidth = (value: number) => Math.min(100, Math.max(0, value)) + '%'

function formatTimeLeft(ms: number) {
  if (ms <= 0) return zh.value ? '待更新' : 'Due'
  if (ms < 60_000) return '<1m'
  const hours = Math.floor(ms / hourMs)
  const minutes = Math.floor(ms / 60_000) % 60
  if (hours >= 24) return `${Math.floor(hours / 24)}d ${hours % 24}h`
  return hours > 0 ? `${hours}h ${minutes}m` : `${minutes}m`
}

const readings = computed(() => {
  const a = props.account
  const items: Array<{ label: string; used: number | null; hint: string; reset?: { at: string; end: number; duration: number } }> = []
  const addWindow = (label: '5h' | '7d', value?: UsageProgress | null) => {
    if (!value) return
    const used = value.utilization_unknown || !Number.isFinite(value.utilization) || value.utilization < 0 ? null : value.utilization
    const minutes = a.extra?.[label === '5h' ? 'codex_5h_window_minutes' : 'codex_7d_window_minutes']
    const duration = typeof minutes === 'number' && Number.isFinite(minutes) && minutes > 0
      ? minutes * 60_000 : (label === '5h' ? 5 : 7 * 24) * hourMs
    const at = value.resets_at
    const end = at ? Date.parse(at) : NaN
    const reset = at && Number.isFinite(end) ? { at, end, duration } : undefined
    const hint = reset ? (zh.value ? '重置时间 ' : 'Resets ') + formatDateTime(reset.at) : ''
    items.push({ label, used, hint, reset })
  }
  const addQuota = (label: string, used?: number | null, limit?: number | null) => {
    if (!limit || limit <= 0) return
    items.push({ label, used: 100 * (used ?? 0) / limit, hint: '$' + (used ?? 0).toFixed(2) + ' / $' + limit })
  }
  if (a.type === 'apikey') {
    addQuota(zh.value ? '日' : 'Day', a.quota_daily_used, a.quota_daily_limit)
    addQuota(zh.value ? '周' : '7d', a.quota_weekly_used, a.quota_weekly_limit)
    addQuota(zh.value ? '总' : 'All', a.quota_used, a.quota_limit)
  } else {
    addWindow('5h', props.usage?.five_hour)
    addWindow('7d', props.usage?.seven_day)
  }
  return items
})
const meters = computed(() => readings.value.map(meter => {
  const { used, reset } = meter
  const recovery = used != null && used >= 100 && reset && reset.end > props.now
    ? 100 - (reset.end - props.now) * 100 / reset.duration : null
  return { ...meter, recovery }
}))
const hasReading = computed(() => readings.value.some(meter => meter.used != null))
const observedAt = computed(() => hasReading.value ? props.usage?.updated_at : null)
const usageText = computed(() => {
  if (props.account.type === 'apikey') return zh.value ? '未设额度上限' : 'No quota limit'
  if (props.usageLoading) return zh.value ? '正在读取额度…' : 'Loading usage…'
  if (props.usageError || props.usage?.error) return zh.value ? '额度读取失败' : 'Usage unavailable'
  return zh.value ? '暂无额度数据' : 'No usage data'
})
</script>

<style scoped>
.card-action {
  @apply inline-flex h-7 min-w-7 shrink-0 items-center justify-center rounded-md px-1 text-xs text-gray-500 hover:bg-gray-100 hover:text-primary-600 dark:text-gray-400 dark:hover:bg-dark-700;
}
</style>
