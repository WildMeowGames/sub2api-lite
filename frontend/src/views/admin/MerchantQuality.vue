<template>
  <div v-if="rows.length" class="card overflow-auto">
    <div class="merchant-line border-b text-xs text-gray-500 dark:border-dark-700">
      <span>商家</span><span>订单</span><span>账号</span><span>购号实付</span>
      <span>可用</span><span>曾降智</span><span>需二验</span><span>已封禁</span><span>本地移除</span><span></span>
    </div>
    <details v-for="r in rows" :key="r.key" class="group border-b last:border-0 dark:border-dark-700">
      <summary class="merchant-line cursor-pointer hover:bg-gray-50 dark:hover:bg-dark-700">
        <button class="truncate text-left font-medium text-primary-600 hover:underline" @click.prevent="$emit('filter', r.id)">{{ r.shop }}</button>
        <span>{{ r.orders }}</span><span>{{ r.accountUnits }}</span>
        <strong>{{ money(r.paid, r.currency) }}</strong><span>{{ r.available }}</span><span>{{ r.degraded }}</span>
        <span>{{ r.verification }}</span><span>{{ r.banned }}</span><span>{{ r.removed }}</span>
        <span class="text-center text-gray-400 transition-transform group-open:rotate-90">›</span>
      </summary>
      <div class="space-y-3 px-5 pb-4">
        <div class="flex items-center gap-5 text-xs">
          <strong>账号总成本 {{ money(r.cost, r.currency) }}</strong>
          <span>未启用 {{ r.storedNow }}</span>
          <a class="ml-auto text-primary-600 hover:underline" :href="'/usage?view=analysis&merchant=' + r.id" target="_blank" rel="noopener">降智分析 ↗</a>
        </div>
        <div class="flex flex-wrap gap-x-5 gap-y-2 border-t pt-3 text-xs dark:border-dark-700">
          <span>购入满 7 天 {{ r.mature }} 份 · 当时已启用 {{ r.activated }} / 在库 {{ r.stored }}
            / 未交付 {{ r.undelivered }} / 已失效 {{ r.inactive }}</span>
          <span
            >启用满 7 天 {{ r.week.length }} 个 · 正常 {{ r.healthy }} / 异常 {{ r.abnormal }} / 未知
            {{ r.week.length - r.healthy - r.abnormal - r.pending }}<template v-if="r.pending"> / 待采样 {{ r.pending }}</template></span
          >
          <span
            >每个正常号成本 {{ r.pending ? '待采样' : r.healthy ? money(Math.round(r.weekCost / r.healthy), r.currency) : '暂无数据' }}</span
          >
        </div>
        <details v-if="r.week.length" class="text-xs">
          <summary class="cursor-pointer text-primary-600">
            查看七日样本 · 总成本 {{ money(r.weekCost, r.currency) }} ÷ {{ r.healthy }} 个明确正常账号
          </summary>
          <div class="mt-3 max-h-80 overflow-auto">
            <table class="w-full whitespace-nowrap text-left tabular-nums">
              <thead><tr><th>账号 / 批次</th><th>启用满七天</th><th>判定</th><th>依据 / 观察时间</th>
                <th>购号</th><th>总成本</th></tr></thead>
              <tbody>
                <tr v-for="s in r.week" :key="s.id">
                  <td><button v-if="s.owner" class="text-primary-600 hover:underline" @click="$emit('review', s.owner)">{{ s.owner.name }}</button>
                    <span v-else>#{{ s.id }}</span> ·
                    <RouterLink class="text-primary-600" :to="{ query: { view: 'orders', order: s.unit.order_id } }">
                      批次 #{{ s.unit.order_id }}
                    </RouterLink>
                  </td>
                  <td>{{ dateTime(s.evidence?.as_of) }}</td>
                  <td>{{ verdict[s.verdict] }}</td>
                  <td>{{ evidence[s.evidence?.result ?? ''] ?? (s.unit.void_at && s.evidence && Date.parse(s.unit.void_at) <= Date.parse(s.evidence.as_of) ? '来源已失效' : '无有效记录') }}
                    <small v-if="s.evidence?.observed_at" class="mt-1 block text-xs text-gray-500">{{ dateTime(s.evidence.observed_at) }}</small>
                  </td>
                  <td>{{ money(s.paid, r.currency) }}</td>
                  <td>{{ money(s.cost, r.currency) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </details>
      </div>
    </details>
  </div>
  <p v-else class="card p-12 text-center text-gray-500">暂无匹配的账号采购记录</p>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { accountAudio, type OverviewRows } from '@/api/admin/accountAudio'
import { dateTime, money, type Books, type Owner } from '@/api/purchaseBook'
import { merchantQuality } from './merchantQuality'

const props = defineProps<{ books: Books; search: string }>()
defineEmits<{ filter: [id: number]; review: [owner: Owner] }>()
const live = ref<OverviewRows>()
const verdict: Record<string, string> = { healthy: '正常', abnormal: '异常', unknown: '未知', pending: '待采样' }
const evidence: Record<string, string> = {
  healthy: '音频正常', degraded: '降智', inconclusive: '无法确认', '401': '认证失效 (401)',
  error: '认证异常', removed: '本地移除', upstream_removed: '已封禁'
}
watch(() => props.books, async (_, __, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  live.value = undefined
  try {
    const overview = await accountAudio.overview({})
    if (current) live.value = overview
  } catch { /* Unavailable counts are shown separately from zero. */ }
}, { immediate: true })
const rows = computed(() => merchantQuality(props.books, props.search, live.value))
</script>

<style scoped>
.merchant-line {
  display: grid;
  min-width: 840px;
  grid-template-columns: minmax(150px, 2fr) repeat(2, 0.7fr) 1.3fr repeat(5, 0.85fr) 24px;
  gap: 0.75rem;
  align-items: center;
  padding: 0.85rem 1.25rem;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.merchant-line > :first-child { text-align: left; }
summary::-webkit-details-marker { display: none; }
th, td {
  padding: 10px 12px;
  border-bottom: 1px solid rgb(148 163 184 / 0.18);
}
th {
  color: #64748b;
  font-weight: 500;
}
th:nth-last-child(-n+2), td:nth-last-child(-n+2) {
  text-align: right;
}
</style>
