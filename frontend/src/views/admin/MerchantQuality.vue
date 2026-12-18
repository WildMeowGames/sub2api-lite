<template>
  <p class="text-xs text-gray-500">按商家与币种分开统计。曾降智、已移除和上游删除可能重叠。点商家查看对应库存。</p>
  <article v-for="r in rows" :key="r.key" class="card space-y-4 p-5">
    <header class="flex items-center justify-between">
      <button class="font-semibold text-primary-600 hover:underline" @click="$emit('filter', r.id)">
        {{ r.shop }} · #{{ r.id }}
      </button>
      <span>账号批次净成本 {{ money(r.cost, r.currency) }}</span>
    </header>
    <div class="grid grid-cols-7 gap-3">
      <div v-for="item in r.counts" :key="item[0]" class="space-y-1">
        <span class="block text-xs text-gray-500">{{ item[0] }}</span
        ><strong class="text-lg">{{ item[1] }}</strong>
      </div>
    </div>
    <div class="flex flex-wrap gap-x-5 gap-y-2 border-t pt-3 text-xs dark:border-dark-700">
      <span>购入满 7 天 {{ r.mature }} 份 · 当时已启用 {{ r.activated }} / 在库 {{ r.stored }}</span>
      <span
        >启用满 7 天 {{ r.week.length }} 个 · 正常 {{ r.healthy }} / 异常 {{ r.abnormal }} / 未知
        {{ r.week.length - r.healthy - r.abnormal }}</span
      >
      <span
        >每个正常号成本 {{ r.healthy ? money(Math.round(r.weekCost / r.healthy), r.currency) : '暂无数据' }}</span
      >
    </div>
  </article>
  <p v-if="!rows.length" class="card p-12 text-center text-gray-500">暂无已付款账号批次</p>
  <p class="text-xs text-gray-500">
    成本包含本币种已分摊费用及实际登记的接码消耗。按启用第 7 天最后 24
    小时的明确记录判断，无有效记录归为未知。后台每 10 分钟补记。
  </p>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { accountAudio, type OverviewRows } from '@/api/admin/accountAudio'
import { money, type Books } from '@/api/purchaseBook'
import { nameMatcher } from '@/utils/nameSearch'
const props = defineProps<{ books: Books; search: string }>()
defineEmits<{ filter: [id: number] }>()
const live = ref<OverviewRows>()
onMounted(async () => {
  try {
    live.value = await accountAudio.overview({})
  } catch {
    live.value = undefined
  }
})
const rows = computed(() => {
  const b = props.books
  const orders = b.orders.filter((o) => o.paid_at && o.product === 'account')
  const keys = new Map(orders.map((o) => [o.merchant_id + '-' + o.currency, o]))
  return [...keys]
    .filter(([, o]) => nameMatcher(props.search)(o.shop))
    .map(([key, base]) => {
      const id = base.merchant_id,
        currency = base.currency
      const batches = orders.filter((o) => o.merchant_id === id && o.currency === currency)
      const units = b.stock.filter(
        (s) => s.merchant_id === id && s.product === 'account' && s.currency === currency
      )
      const ids = new Set(units.map((s) => s.account_id).filter(Boolean))
      const owners = b.accounts.filter((a) => ids.has(a.id))
      const fees = (oid: number) =>
        b.allocations.filter((f) => f.target_order === oid).reduce((n, f) => n + f.amount, 0)
      const phones = b.stock.filter(
        (s) => s.product === 'phone' && s.used_at && s.currency === currency && ids.has(s.account_id)
      )
      const cost =
        batches.reduce((n, o) => n + (o.net ?? 0) + fees(o.id), 0) + phones.reduce((n, s) => n + s.cost, 0)
      const day7 = (at: string) => Date.parse(at) + 7 * 86400000
      const mature = units.filter((s) => !s.replacement_for && day7(s.paid_at) <= Date.now())
      const week = units.filter((s) => s.used_at && day7(s.used_at) <= Date.now())
      const weekCost = week.reduce((n, s) => {
        const qty = batches.find((o) => o.id === s.order_id)?.quantity || 1
        const fee = fees(s.order_id)
        return (
          n +
          s.cost +
          (s.replacement_for ? 0 : Math.floor(fee / qty) + (s.ordinal <= fee % qty ? 1 : 0)) +
          phones.filter((p) => p.account_id === s.account_id).reduce((v, p) => v + p.cost, 0)
        )
      }, 0)
      return {
        key,
        id,
        currency,
        shop: base.shop,
        cost,
        weekCost,
        week,
        healthy: week.filter((s) => b.week[s.id] === 'healthy').length,
        abnormal: week.filter((s) => b.week[s.id] === 'abnormal').length,
        mature: mature.length,
        activated: mature.filter((s) => Date.parse(s.used_at) <= day7(s.paid_at)).length,
        stored: mature.filter(
          (s) =>
            Date.parse(s.delivered_at) <= day7(s.paid_at) &&
            !(Date.parse(s.used_at) <= day7(s.paid_at)) &&
            !(Date.parse(s.expires_at) <= day7(s.paid_at)) &&
            !(Date.parse(s.void_at) <= day7(s.paid_at))
        ).length,
        counts: [
          ['已购', batches.reduce((n, o) => n + o.quantity, 0)],
          ['未启用库存', units.filter((s) => ['ready', 'reserved'].includes(s.state)).length],
          [
            '当前可用',
            live.value ? owners.filter((a) => live.value?.[a.id]?.category === 'available').length : '—'
          ],
          ['曾降智', owners.filter((a) => a.ever_degraded).length],
          ['本地移除', owners.filter((a) => a.removed_at).length],
          ['上游删除', owners.filter((a) => a.upstream_at).length],
          ['免费补发', units.filter((s) => s.replacement_for).length]
        ] as const
      }
    })
})
</script>
