<template>
  <div class="space-y-1 text-xs tabular-nums text-gray-600 dark:text-gray-300" data-testid="access-snapshot">
    <div class="flex flex-wrap items-center justify-between gap-x-2 gap-y-0.5">
      <span class="font-medium" :class="verification ? 'text-amber-700 dark:text-amber-400' : 'text-rose-600 dark:text-rose-400'"
        :title="snapshot.reason">{{ verification ? '首次需二验' : '首次确认封禁' }} · {{ reasonText }}</span>
      <time class="whitespace-nowrap text-gray-500 dark:text-gray-400" :datetime="snapshot.confirmed_at" :title="snapshot.source === 'login' ? '登录时确认' : '401 后重新授权时确认'">{{ formatDateTime(snapshot.confirmed_at) }}</time>
    </div>
    <div v-for="w in readings" :key="w.name" class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
      <span>{{ w.name }} 已用</span>
      <strong>{{ w.used == null ? '暂无数据' : w.used + '%' }}</strong>
      <time v-if="w.at" class="ml-auto text-gray-500 dark:text-gray-400" :datetime="w.at"
        :title="'额度更新时间 ' + formatDateTime(w.at) + (w.reset ? ' · 原重置时间 ' + formatDateTime(w.reset) : '')">
        {{ formatDateTime(w.at) }}
      </time>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import type { AccessSnapshot } from '@/api/admin/accountAudio'
import { formatDateTime } from '@/utils/format'
const props = defineProps<{ snapshot: AccessSnapshot }>()
const verification = computed(() => ['email_verification_required', 'phone_verification_required'].includes(props.snapshot.reason || ''))
const reasonText = computed(() => {
  switch (props.snapshot.reason) {
    case 'email_verification_required': return '邮箱验证'
    case 'phone_verification_required': return '手机验证'
    case 'account_deactivated': return '上游停用'
    default: return '上游删除'
  }
})
const readings = computed(() => [
  { name: '5h', used: props.snapshot.five_used, at: props.snapshot.five_at, reset: props.snapshot.five_reset },
  { name: '7d', used: props.snapshot.seven_used, at: props.snapshot.seven_at, reset: props.snapshot.seven_reset }
])
</script>
