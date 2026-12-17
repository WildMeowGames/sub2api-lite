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
      <span v-for="meter in meters" :key="meter.label" class="flex w-full items-center gap-2" :title="meter.hint">
        <span class="w-7 shrink-0 text-gray-500 dark:text-gray-400">{{ meter.label }}</span>
        <span class="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <span v-if="meter.used != null" class="block h-full rounded-full" :class="meter.used >= 90 ? 'bg-rose-500' : meter.used >= 75 ? 'bg-amber-500' : 'bg-primary-500'"
            :style="{ width: Math.min(100, Math.max(0, meter.used)) + '%' }"></span>
        </span>
        <span class="w-9 text-right font-medium" :class="meter.used == null ? 'text-gray-400' : ''">{{ meter.used == null ? '—' : Math.round(meter.used) + '%' }}</span>
      </span>
      <span v-if="!meters.length" class="text-xs text-gray-500 dark:text-gray-400">{{ usageText }}</span>
    </button>
    <div class="mt-auto flex items-center gap-0.5 border-t border-gray-100 pt-1.5 dark:border-dark-700">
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
import Icon from '@/components/icons/Icon.vue'
import type { AccountListItem, AccountUsageInfo, UsageProgress, WindowStats } from '@/types'
import { canSetTraining, trainingStatusKey } from '@/utils/trainingSharing'
import { formatDateTime } from '@/utils/format'

const props = defineProps<{
  account: AccountListItem
  selected: boolean
  pending: boolean
  stats?: WindowStats
  usage?: AccountUsageInfo | null
  usageError?: string | null
  usageLoading: boolean
  now: number
}>()
const emit = defineEmits<{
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
const meters = computed(() => {
  const a = props.account
  const items: Array<{ label: string; used: number | null; hint: string }> = []
  const addWindow = (label: string, value?: UsageProgress | null) => {
    if (!value) return
    const used = value.utilization_unknown ? null : value.utilization
    const hint = value.resets_at ? (zh.value ? '重置时间 ' : 'Resets ') + formatDateTime(value.resets_at) : ''
    items.push({ label, used, hint })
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
