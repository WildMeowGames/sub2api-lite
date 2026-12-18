<template>
  <article class="account-card flex min-w-0 flex-col gap-2 rounded-xl border bg-white px-3.5 pb-2 pt-3 text-gray-900 shadow-sm transition-colors dark:bg-dark-800 dark:text-gray-100"
    :class="selected ? 'border-primary-500 ring-1 ring-primary-400' : 'border-gray-200 hover:border-primary-300 dark:border-dark-700 dark:hover:border-primary-600'">
    <div class="flex items-center gap-2">
      <input type="checkbox" :checked="selected" :aria-label="(zh ? '选择 ' : 'Select ') + account.name"
        class="h-4 w-4 shrink-0 cursor-pointer rounded border-gray-300 accent-primary-600" @change="emit('select')" />
      <button class="min-w-0 flex-1 truncate text-left text-sm font-semibold hover:text-primary-600" :title="account.name" @click="emit('details')">{{ account.name }}</button>
      <button role="switch" :aria-checked="account.schedulable" :disabled="pending"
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
    <button class="flex min-h-9 flex-col justify-center gap-1 rounded text-left text-[11px] leading-4 tabular-nums" @click="emit('details')">
      <span v-for="meter in meters" :key="meter.label" class="flex w-full items-center gap-1.5" :title="meter.hint">
        <span class="w-5 shrink-0 font-medium text-gray-500 dark:text-gray-400">{{ meter.label }}</span>
        <span class="quota-track relative min-w-0 flex-1 overflow-hidden rounded-full bg-slate-100 dark:bg-dark-700"
          :class="meter.reset ? 'h-2.5' : 'h-1.5'" aria-hidden="true">
          <span v-if="meter.reset" class="quota-fill quota-remaining absolute inset-y-0 left-0"
            :class="{ 'min-w-0.5': meter.reset.end > now }"
            :style="{ width: percentWidth(100 * (meter.reset.end - now) / meter.reset.duration) }"></span>
          <span v-if="meter.used != null" class="absolute" :class="meter.reset ? 'inset-[3px]' : 'inset-0'">
            <span class="quota-fill quota-used" :style="{ width: percentWidth(meter.used) }"></span>
          </span>
        </span>
        <span class="w-8 shrink-0 text-right font-medium" :class="usageTextColor(meter.used)">
          <span class="sr-only">{{ zh ? '已用' : 'Used ' }}</span>{{ meter.used == null ? '—' : Math.round(meter.used) + '%' }}
        </span>
        <span v-if="!compact && account.type !== 'apikey'" class="flex w-[76px] shrink-0 items-center gap-1 whitespace-nowrap text-slate-600 dark:text-slate-300">
          <Icon name="clock" size="xs" aria-hidden="true" class="text-slate-500 dark:text-slate-400" />
          <span v-if="meter.reset && meter.reset.end > now" class="sr-only">{{ zh ? '距重置' : 'Resets in ' }}</span>
          <time v-if="meter.reset" :datetime="meter.reset.at">{{ formatTimeLeft(meter.reset.end - now) }}</time>
          <span v-else>—</span>
        </span>
      </span>
      <span v-if="!meters.length" class="text-xs text-gray-500 dark:text-gray-400">{{ usageText }}</span>
    </button>
    <template v-if="!compact">
      <div v-if="account.platform === 'openai' && account.type === 'oauth'" class="space-y-1.5">
        <div class="flex flex-wrap items-center justify-between gap-x-1 text-[11px] tabular-nums text-gray-500 dark:text-gray-400">
          <span>{{ t('admin.accounts.usageWindow.quotaObservedAt') }}</span>
          <time v-if="observedAt" :datetime="observedAt">{{ formatDateTime(observedAt) }}</time>
          <span v-else>—</span>
        </div>
        <div v-if="usageError || usage?.error || usage?.error_code" role="alert" class="text-[11px] text-amber-700 dark:text-amber-300">
          {{ t(hasReading ? 'admin.accounts.usageWindow.quotaRefreshFailedCached' : 'admin.accounts.usageWindow.quotaRefreshFailedUnknown') }}
        </div>
        <OpenAIQuotaResetCell :account="account" @account-updated="emit('updated', $event)" @reset="emit('query')">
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
      <button class="card-action" :title="zh ? '详情' : 'Details'" @click="emit('details')">{{ zh ? '详情' : 'Details' }}</button>
      <button class="card-action" :aria-label="t('common.edit')" :title="t('common.edit')" @click="emit('edit')"><Icon name="edit" size="sm" /></button>
      <button class="card-action hover:!text-red-500" :aria-label="t('common.delete')" :title="t('common.delete')" @click="emit('delete')"><Icon name="trash" size="sm" /></button>
      <button class="card-action" :aria-label="t('common.more')" :title="t('common.more')" @click="emit('more', $event)"><Icon name="more" size="sm" /></button>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AccountPriorityCell from './AccountPriorityCell.vue'
import OpenAIQuotaResetCell from './OpenAIQuotaResetCell.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Account, AccountListItem, AccountUsageInfo, UsageProgress, WindowStats } from '@/types'
import { canSetTraining, trainingStatusKey } from '@/utils/trainingSharing'
import { formatDateTime } from '@/utils/format'

const props = defineProps<{
  account: AccountListItem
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
  query: []; updated: [account: Account]; error: [message: string]
  select: []; schedule: []; details: []; stats: []; edit: []; delete: []; more: [event: MouseEvent]
}>()
const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const toggleLabel = computed(() => props.account.schedulable ? (zh.value ? '暂停调度' : 'Pause scheduling') : (zh.value ? '恢复调度' : 'Resume scheduling'))
const plan = computed(() => {
  const a = props.account
  if (a.type === 'apikey') return 'API Key'
  if (a.parent_account_id) return 'Spark'
  return String(a.credentials?.plan_type || a.parent_plan_type || 'OAuth')
})
const status = computed(() => {
  const a = props.account
  const future = (value?: string | null) => !!value && Date.parse(value) > props.now
  const bad = 'text-rose-600 dark:text-rose-400'
  const warn = 'text-amber-600 dark:text-amber-400'
  if (a.status === 'error') return { text: t('admin.accounts.status.error'), color: bad }
  if (a.expires_at && a.expires_at * 1000 <= props.now) return { text: t('admin.accounts.expired'), color: bad }
  if (a.status !== 'active') return { text: t('admin.accounts.status.inactive'), color: warn }
  if (future(a.rate_limit_reset_at)) return { text: t('admin.accounts.status.rateLimited'), color: warn }
  if (future(a.overload_until)) return { text: t('admin.accounts.status.overloaded'), color: warn }
  if (future(a.temp_unschedulable_until)) return { text: t('admin.accounts.status.tempUnschedulable'), color: warn }
  if (!a.schedulable) return { text: zh.value ? '已暂停' : 'Paused', color: 'text-gray-500 dark:text-gray-400' }
  return { text: t('admin.accounts.status.active'), color: 'text-emerald-600 dark:text-emerald-400' }
})
const hourMs = 60 * 60 * 1000
const percentWidth = (value: number) => Math.min(100, Math.max(0, value)) + '%'

function usageTextColor(used: number | null) {
  if (used == null) return 'text-gray-400'
  if (used >= 90) return 'text-rose-700 dark:text-rose-300'
  if (used >= 75) return 'text-amber-700 dark:text-amber-300'
  return 'text-slate-700 dark:text-slate-200'
}

function formatTimeLeft(ms: number) {
  if (ms <= 0) return zh.value ? '待更新' : 'Due'
  if (ms < 60_000) return zh.value ? '<1分钟' : '<1m'
  const hours = Math.floor(ms / hourMs)
  const minutes = Math.floor(ms / 60_000) % 60
  if (hours >= 24) {
    const days = Math.floor(hours / 24)
    return zh.value ? `${days}天${hours % 24}小时` : `${days}d ${hours % 24}h`
  }
  if (hours > 0) return zh.value ? `${hours}小时${minutes}分` : `${hours}h ${minutes}m`
  return zh.value ? `${minutes}分钟` : `${minutes}m`
}

const meters = computed(() => {
  const a = props.account
  const items: Array<{ label: string; used: number | null; hint: string; reset?: { at: string; end: number; duration: number } }> = []
  const addWindow = (label: string, duration: number, value?: UsageProgress | null) => {
    if (!value) return
    const used = value.utilization_unknown ? null : value.utilization
    const at = value.resets_at
    const end = at ? Date.parse(at) : NaN
    const reset = at && Number.isFinite(end) ? { at, end, duration } : undefined
    const hint = reset
      ? (zh.value ? '细条表示已用额度，底色表示剩余时间\n重置时间 ' : 'The inner bar shows quota used. The background shows time left.\nResets ') + formatDateTime(reset.at)
      : ''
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
    addWindow('5h', 5 * hourMs, props.usage?.five_hour)
    addWindow('7d', 7 * 24 * hourMs, props.usage?.seven_day)
  }
  return items
})
const hasReading = computed(() => meters.value.some(meter => meter.used != null))
const observedAt = computed(() => hasReading.value ? props.usage?.updated_at : null)
const usageText = computed(() => {
  if (props.account.type === 'apikey') return zh.value ? '未设额度上限' : 'No quota limit'
  if (props.usageLoading) return zh.value ? '正在读取额度…' : 'Loading usage…'
  if (props.usageError || props.usage?.error) return zh.value ? '额度读取失败' : 'Usage unavailable'
  return zh.value ? '暂无额度数据' : 'No usage data'
})
</script>

<style scoped>
.quota-fill {
  @apply block h-full rounded-full;
}
.quota-used {
  @apply bg-[#167f7b] dark:bg-[#6ac7b8];
}
.quota-remaining {
  @apply bg-[#94d7cd] dark:bg-[#336e6d];
}
.card-action {
  @apply inline-flex h-7 min-w-7 shrink-0 items-center justify-center rounded-md px-1 text-xs text-gray-500 hover:bg-gray-100 hover:text-primary-600 dark:text-gray-400 dark:hover:bg-dark-700;
}
</style>
