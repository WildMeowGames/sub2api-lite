<template>
  <section v-if="pending.length" aria-label="中断操作核对"
    class="mb-4 rounded-xl border border-amber-200 bg-amber-50/60 px-4 py-3 text-sm dark:border-amber-800 dark:bg-amber-950/20">
    <header class="mb-1 flex items-baseline gap-3">
      <b>中断操作核对</b>
      <span class="text-xs text-gray-500">这里只核对 Lite 保存结果。商家收款和交付请查原单。</span>
      <button class="ml-auto text-primary-600" :disabled="checking" @click="refresh">
        {{ checking ? '核对中…' : '重新核对' }}
      </button>
    </header>
    <div v-for="item in pending" :key="item.trace" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-1 text-xs">
      <time class="text-gray-500">{{ dateTime(item.at) }}</time>
      <b>{{ item.action === 'create_account' ? '库存本人授权' : names[item.action] }}</b>
      <span v-if="results[item.trace]?.committed" class="text-emerald-700 dark:text-emerald-400">
        {{ item.action === 'delete_purchase' ? '已移至已删除' : item.action === 'purge_purchase' ? '已彻底删除' : '本地已保存' }}<span v-if="results[item.trace]?.account_id"> · 账号 #{{ results[item.trace]?.account_id }}</span>
      </span>
      <span v-else class="text-amber-700 dark:text-amber-400">{{ message(item) }}</span>
      <a v-if="item.action === 'delete_purchase' && results[item.trace]?.committed"
        href="/admin/procurement?view=orders&deleted=1" class="text-primary-600 hover:underline">查看已删除</a>
      <a v-else-if="orderID(item) && !(item.action === 'purge_purchase' && results[item.trace]?.committed)" :href="'/admin/procurement?view=orders&order=' + orderID(item)"
        class="text-primary-600 hover:underline">采购单 #{{ orderID(item) }}</a>
      <a v-if="item.job" :href="'/usage?view=activity&job=' + item.job" class="text-primary-600 hover:underline">任务 #{{ item.job }}</a>
      <a :href="'/usage?view=activity&trace=' + item.trace" target="_blank" rel="noopener"
        class="text-primary-600 hover:underline">操作日志</a>
      <button class="ml-auto text-gray-500 hover:underline" title="只关闭这条提示，保留原记录和操作日志"
        @click="dismissWrite(item.trace)">已核对，关闭提示</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { onMounted, onScopeDispose, ref } from 'vue'
import { dateTime, names } from '@/api/purchaseBook'
import { dismissWrite, lookupWrite, pendingWrites, writeChanged, writePrefix, type WriteMarker, type WriteResult } from '@/api/writeRecovery'

const pending = ref<WriteMarker[]>([])
const results = ref<Record<string, WriteResult | null>>({})
const checking = ref(false)
const orderID = (m: WriteMarker) => results.value[m.trace]?.order_id ?? m.order
function message(m: WriteMarker) {
  if (results.value[m.trace] === null) return '暂时无法连接 Lite，恢复后会重新核对'
  if (!results.value[m.trace]) return '正在核对保存结果…'
  return '暂未查到本地提交记录，请先查看日志'
}

let revision = 0
let timer: number | undefined
const delays = [2000, 8000, 30000]
function refresh() { void check(0) }
async function check(attempt: number) {
  const current = ++revision
  window.clearTimeout(timer)
  pending.value = pendingWrites()
  checking.value = pending.value.length > 0
  let retry = false
  for (const item of pending.value) {
    if (results.value[item.trace]?.committed) continue
    const value = await lookupWrite(item).catch(() => null)
    if (current !== revision) return
    results.value[item.trace] = value
    if (!value?.committed) retry = true
  }
  checking.value = false
  if (retry && attempt < delays.length) timer = window.setTimeout(() => check(attempt + 1), delays[attempt])
}
function storage(event: StorageEvent) {
  if (event.key === null || (event.key.startsWith(writePrefix) && event.newValue === null)) refresh()
}
onMounted(() => {
  window.addEventListener(writeChanged, refresh)
  window.addEventListener('online', refresh)
  window.addEventListener('storage', storage)
  window.addEventListener('pageshow', refresh)
  refresh()
})
onScopeDispose(() => {
  revision++
  window.clearTimeout(timer)
  window.removeEventListener(writeChanged, refresh)
  window.removeEventListener('online', refresh)
  window.removeEventListener('storage', storage)
  window.removeEventListener('pageshow', refresh)
})
</script>
