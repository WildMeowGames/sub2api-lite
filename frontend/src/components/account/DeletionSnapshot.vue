<template>
  <div class="space-y-1 text-xs tabular-nums text-gray-600 dark:text-gray-300" data-testid="deletion-snapshot">
    <div class="flex items-center justify-between gap-2">
      <span class="font-medium text-rose-600 dark:text-rose-400">删除确认时间</span>
      <time :datetime="snapshot.confirmed_at" :title="snapshot.source === 'login' ? '登录时确认' : '401 后重新授权时确认'">{{ formatDateTime(snapshot.confirmed_at) }}</time>
    </div>
    <div v-for="w in readings" :key="w.name" class="flex items-center gap-2">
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
import type { DeletionSnapshot } from '@/api/admin/accountAudio'
import { formatDateTime } from '@/utils/format'
const props = defineProps<{ snapshot: DeletionSnapshot }>()
const readings = computed(() => [
  { name: '5h', used: props.snapshot.five_used, at: props.snapshot.five_at, reset: props.snapshot.five_reset },
  { name: '7d', used: props.snapshot.seven_used, at: props.snapshot.seven_at, reset: props.snapshot.seven_reset }
])
</script>
