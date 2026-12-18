<template>
  <BaseDialog :show="true" title="结算前核对" :show-close-button="!saving" :close-on-escape="!saving" @close="close">
    <form class="space-y-4 text-sm" @submit.prevent="proceed">
      <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
        <strong>{{ order.shop }} · #{{ order.id }}</strong>
        <p class="mt-1 break-words text-xs text-gray-500">{{ order.title }}</p>
        <p class="mt-2">原计划 {{ order.quantity }} 份 · {{ names[order.method] }} ·
          {{ quote?.total != null ? '商家报价' : '市场估算' }} {{ money(planned, order.currency) }}</p>
        <p class="text-xs text-gray-500">{{ dateTime(quote?.recorded_at ?? order.created_at) }} 保存</p>
      </div>
      <div class="grid grid-cols-2 gap-4">
        <label>本次数量<input v-model.number="quantity" class="input mt-1" required type="number"
          :min="selection.minimum" :max="selection.maximum" :disabled="saving" /></label>
        <label>支付方式<select v-model="method" class="input mt-1" :disabled="saving">
          <option v-for="m in options" :key="m" :value="m" :disabled="!!selection.methods.length && !selection.methods.includes(m)">
            {{ names[m] }}
          </option>
        </select></label>
      </div>
      <div class="space-y-2 border-y py-3 dark:border-dark-700" aria-live="polite">
        <div class="flex items-center justify-between">
          <b v-if="checking">正在核对商家信息…</b>
          <b v-else-if="selection.total != null" class="text-lg text-primary-600">整单应付 {{ money(selection.total, order.currency) }}</b>
          <b v-else>整单金额待核对</b>
          <button type="button" class="text-xs text-primary-600 disabled:text-gray-500"
            :disabled="saving || checking || !!cooldown" @click="retry">{{ cooldown || '重新询价' }}</button>
        </div>
        <p v-if="selection.total != null && total?.buyer_fee && total.fee" class="text-xs">已含手续费 {{ total.fee }} 元</p>
        <p v-if="confirmed && selection.fresh" class="text-xs text-gray-500">
          最低 {{ selection.minimum }} 份 · 库存 {{ confirmed.maximum == null ? '未公开' : confirmed.maximum + ' 份' }}
          · {{ dateTime(confirmed.checked_at) }} 核对
        </p>
        <p v-if="selection.blocked" class="text-amber-700 dark:text-amber-400">{{ selection.blocked }}</p>
        <p v-else-if="!checking && selection.total == null" class="text-amber-700 dark:text-amber-400">
          {{ reason }} 请在商家页核对实际金额、库存和收款方。
        </p>
        <a v-if="limits?.trace_id" class="inline-block text-xs text-primary-600 hover:underline" target="_blank"
          rel="noopener" :href="'/usage?view=activity&trace=' + limits.trace_id">查看询价过程 ↗</a>
      </div>
      <label v-if="needsAck" class="flex items-start gap-2">
        <input v-model="accepted" type="checkbox" required class="mt-1" :disabled="saving" />
        <span>{{ selection.changed ? '已确认与原计划的差异。' : '' }}{{ selection.total == null ? '我会到商家页核对后再付款。' : '' }}</span>
      </label>
      <p class="text-xs text-gray-500">继续后保存本次核对记录并打开商品页。付款和收货需要另外确认。</p>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">返回</button>
        <button class="btn btn-primary" :disabled="saving || checking || !!selection.blocked || (needsAck && !accepted)">
          {{ saving ? '保存进度中…' : '复制数量并前往商家' }}
        </button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useNow } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { dateTime, money, names, type Order, type StoredQuote } from '@/api/purchaseBook'
import { checkSelection, type CheckoutSelection } from './checkout'
import { useMerchantLookup } from './useMerchantLookup'

const props = defineProps<{ order: Order; quote?: StoredQuote; saving: boolean }>()
const emit = defineEmits<{ close: []; proceed: [choice: CheckoutSelection] }>()
const method = ref(props.order.method)
const quantity = ref(props.order.quantity)
const accepted = ref(false)
const planned = props.quote?.total ?? (props.order.unit_price == null ? null : props.order.unit_price * props.order.quantity)
const { limits, confirmed, total, checking, connection, cooldown, retry } =
  useMerchantLookup(props.order.url, method, quantity)
const now = useNow({ interval: 1000 })
const selection = computed(() => checkSelection(props.order, planned, method.value, quantity.value,
  connection.value ? undefined : limits.value, now.value.getTime()))
const options = computed(() => [...new Set([props.order.method, method.value,
  ...(selection.value.methods.length ? selection.value.methods : ['wechat', 'alipay'])])])
const reason = computed(() => {
  if (connection.value) return connection.value
  if ([limits.value?.stock, limits.value?.payment, total.value?.progress].some(p => p?.reason === 'verification_required'))
    return '商家要求本人验证，后台已停止重试。'
  if (confirmed.value && !selection.value.fresh) return '上次核对已超过 5 分钟。'
  return '商家暂未提供这一组合的整单金额。'
})
const needsAck = computed(() => !checking.value && !selection.value.blocked &&
  (selection.value.changed || selection.value.total == null))
watch([method, quantity, checking, () => limits.value?.trace_id, () => selection.value.total],
  () => { accepted.value = false }, { flush: 'sync' })
function close() { if (!props.saving) emit('close') }
function proceed() {
  if (props.saving || checking.value || selection.value.blocked || (needsAck.value && !accepted.value)) return
  emit('proceed', {
    method: method.value, quantity: quantity.value, accept_changes: accepted.value,
    review_trace: selection.value.total == null ? undefined : limits.value?.trace_id,
    expected_total: selection.value.total
  })
}
</script>
