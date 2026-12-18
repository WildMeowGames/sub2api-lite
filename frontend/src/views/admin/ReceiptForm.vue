<template>
  <BaseDialog :show="true" title="保存商家回执" @close="close">
    <form class="receipt grid grid-cols-2 gap-3 text-sm" @submit.prevent="save">
      <div class="col-span-2 space-y-1">
        <b>#{{ order.id }} · {{ order.shop }}</b
        >　{{ names[order.product] }} × {{ order.quantity }}
        <p class="text-xs text-gray-500">可以先只存商家单号。回执供核对，确认付款和交付后才记账、入库。</p>
      </div>
      <input
        v-if="order.currency === 'CNY'"
        class="input col-span-2"
        aria-label="粘贴订单摘要"
        placeholder="粘贴一笔订单详情或付款成功页的摘要，自动填入可识别项"
        readonly
        @paste.prevent="paste"
      />
      <p v-if="parsed" class="col-span-2 text-xs text-primary-600">{{ parsed }}</p>
      <label
        >商家订单号<input
          v-model.trim="form.merchant_order"
          class="input"
          required
          maxlength="128"
          :readonly="!!order.merchant_order"
      /></label>
      <label
        >回执中的付款状态<select v-model="form.payment_state" class="input">
          <option v-for="(text, key) in paymentLabels" :key="key" :value="key">{{ text }}</option>
        </select></label
      >
      <label>页面金额（{{ order.currency }}）<input v-model.trim="form.page_amount" class="input" inputmode="decimal" placeholder="合计应付或订单金额，供核对" /></label>
      <label
        >实付（{{ order.currency }}）<input
          v-model.trim="form.amount"
          class="input"
          inputmode="decimal"
          placeholder="未确认可留空"
      /></label>
      <p v-if="form.page_amount" class="col-span-2 text-xs text-gray-500">
        页面金额供核对。{{ form.amount ? '请按付款账单确认实付。' : '尚未识别到实付，请核对付款账单。' }}
      </p>
      <label
        >实际支付方式<select v-model="form.method" class="input">
          <option value="">未确认</option>
          <option v-for="m in ['wechat', 'alipay', 'other']" :key="m" :value="m">{{ names[m] }}</option>
        </select></label
      >
      <label>其中手续费（已含）<input v-model.trim="form.payment_fee" class="input" inputmode="decimal" placeholder="商家未列明可留空" /></label>
      <label>付款交易号<input v-model.trim="form.transaction_no" class="input" maxlength="128" /></label>
      <label>付款时间<input v-model="form.paid_at" class="input" type="datetime-local" step="1" /></label>
      <label>成交数量<input v-model="form.quantity" class="input" type="number" min="1" max="10000" /></label>
      <label v-if="order.product !== 'fee'"
        >累计已交付<input
          v-model="form.delivered"
          class="input"
          type="number"
          min="0"
          :max="form.quantity || order.quantity"
      /></label>
      <div v-if="order.product !== 'fee' && form.delivered !== ''"
        class="col-span-2 space-y-2 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">
        <p>回执累计 {{ form.delivered }} 份 · 已入库 {{ order.delivered }} 份 · 可补入 {{ withinTarget ? delta : 0 }} 份</p>
        <p v-if="!withinTarget" class="text-amber-600">回执超过核对后的应交付数量。若商家已补发，请先在原单调整未发货退款份数。</p>
        <label v-if="canConfirm" class="flex items-center gap-2">
          <input v-model="confirmed" type="checkbox" />
          我已核对交付内容，累计收到 {{ form.delivered }} 份，{{ order.paid_at ? '保存后' : '核对付款后' }}补入 {{ delta }} 份
        </label>
        <p v-if="check?.state === 'waiting' && !confirmed" class="text-amber-600">
          保存后将撤回原收货确认。请按最新回执重新核对。
        </p>
        <p v-else-if="canConfirm" class="text-gray-500">需要填写库存标识或有效期时，请先不勾选，稍后用「确认交付」登记。</p>
        <p v-else-if="delta && form.payment_state === 'refunded' && order.net" class="text-gray-500">部分退款后，请从原单单独确认实际交付。</p>
        <p v-else-if="delta && form.payment_state !== 'paid'" class="text-gray-500">回执显示已支付后才能确认收货。</p>
      </div>
      <p v-if="error" class="col-span-2 text-rose-600" role="alert">{{ error }}
        <a v-if="submitted" :href="'/usage?view=activity&trace=' + request" target="_blank" rel="noopener" class="ml-2 underline">查看操作日志</a>
      </p>
      <details v-if="history.length" class="col-span-2 text-xs text-gray-500">
        <summary class="cursor-pointer">已存回执 · {{ history.length }} 条</summary>
        <p v-for="r in history" :key="r.id" class="mt-2">
          {{ dateTime(r.recorded_at) }} · {{ paymentLabels[r.payment_state] }} ·
          <span v-if="r.page_amount != null">页面 {{ money(r.page_amount, r.currency) }} · </span>实付 {{ money(r.amount, r.currency) }}<span v-if="r.payment_fee != null">（含手续费 {{ r.payment_fee }}）</span> · 交付 {{ r.delivered ?? '—' }}/{{ r.quantity ?? '—' }} ·
          {{ r.transaction_no || '暂无交易号' }}
          <span v-if="checks?.[r.id]"> · {{ deliveryLabel(checks[r.id]) }}（{{ dateTime(checks[r.id].confirmed_at) }}）</span>
        </p>
      </details>
      <div class="col-span-2 mt-2 flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">返回</button>
        <button type="submit" :class="canReview ? 'btn btn-secondary' : 'btn btn-primary'" :disabled="saving">保存回执</button>
        <button v-if="canReview" type="submit" value="review" class="btn btn-primary" :disabled="saving">
          {{ form.payment_state === 'refunded' ? '保存并核对付款与退款' : '保存并核对付款' }}
        </button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { bookAPI, dateTime, minor, money, names, paymentFee, type DeliveryCheck, type Order, type Receipt } from '@/api/purchaseBook'
import { observeClient } from '@/api/clientObservations'
import { deliveryTarget } from './checkout'
import { ReceiptError, deliveryLabel, localTime, paymentLabels, readReceipt, type ReceiptFields } from './receipt'
const props = defineProps<{ order: Order; history: Receipt[]; checks?: Record<number, DeliveryCheck> }>()
const emit = defineEmits<{ close: []; saved: [id: number]; review: [id: number] }>()
const latest = props.history[0]
const order = props.order
const form = reactive<ReceiptFields>({
  merchant_order: order.merchant_order || '',
  transaction_no: latest?.transaction_no || '',
  payment_state: latest?.payment_state || (order.paid_at ? 'paid' : 'unknown'),
  method: latest?.method || (order.paid_at ? order.method : ''),
  amount:
    latest?.amount != null
      ? (latest.amount / 100).toFixed(2)
      : order.paid != null
        ? (order.paid / 100).toFixed(2)
        : '',
  page_amount: latest?.page_amount != null ? (latest.page_amount / 100).toFixed(2) : '',
  payment_fee: latest?.payment_fee != null ? String(latest.payment_fee) : '',
  quantity: String(latest?.quantity ?? (order.paid_at ? order.quantity : '')),
  delivered: String(latest?.delivered ?? ''),
  paid_at: latest?.paid_at || order.paid_at ? localTime(latest?.paid_at || order.paid_at) : ''
})
const check = latest ? props.checks?.[latest.id] : undefined
const canReview = computed(() => !order.paid_at && order.status === 'pending' && ['paid', 'refunded'].includes(form.payment_state))
const confirmed = ref(check?.state === 'waiting')
const submitted = ref(false)
const delta = computed(() => Math.max(0, Number(form.delivered) - order.delivered))
const withinTarget = computed(() => !order.cancelled_delivery || Number(form.delivered) <= deliveryTarget(order))
const canConfirm = computed(() => order.product !== 'fee' && order.status !== 'refunded' && withinTarget.value &&
  form.payment_state === 'paid' && delta.value > 0 && Number(form.delivered) <= Number(form.quantity || order.quantity))
// A previous confirmation never carries over to edited or pasted details.
watch(form, () => { confirmed.value = false }, { flush: 'sync' })
const error = ref(''),
  parsed = ref(''),
  saving = ref(false)
const request = crypto.randomUUID()
function close() {
  if (!saving.value) emit('close')
}
function paste(event: ClipboardEvent) {
  error.value = parsed.value = ''
  const recognized = new Set<string>()
  const text = event.clipboardData?.getData('text/plain') || ''
  let reason = 'parsed'
  submitted.value = true
  confirmed.value = false
  try {
    const fields = readReceipt(text, recognized)
    if (form.merchant_order && fields.merchant_order && form.merchant_order !== fields.merchant_order)
      throw new ReceiptError('receipt_wrong_order', '商家单号不一致，请核对当前批次')
    if (form.transaction_no && fields.transaction_no && form.transaction_no !== fields.transaction_no)
      throw new ReceiptError('receipt_wrong_transaction', '付款交易号不一致，请核对原单')
    Object.assign(form, fields)
    parsed.value = '已识别 ' + Object.keys(fields).length + ' 项，请核对。粘贴的原文不会上传。'
  } catch (e) {
    reason = e instanceof ReceiptError ? e.reason : 'receipt_invalid'
    error.value = (e as Error).message
  } finally {
    observeClient({
      trace: request, action: 'receipt_parse', order: order.id, reason, version: 1,
      lines: text.slice(0, 32000).split(/\r\n?|\n/).length, fields: [...recognized]
    })
  }
}
async function save(event: SubmitEvent) {
  if (saving.value) return
  const next = canReview.value && (event.submitter as HTMLButtonElement | null)?.value === 'review'
  saving.value = true
  error.value = ''
  try {
    submitted.value = true
    const id = await bookAPI.save(
      'receipt',
      {
        order_id: order.id,
        platform: order.platform,
        currency: order.currency,
        previous: latest?.id,
        expected_check: check?.revision ?? null,
        expected_delivery_revision: order.delivery_revision ?? 0,
        confirm_delivery: canConfirm.value && confirmed.value,
        merchant_order: form.merchant_order,
        payment_state: form.payment_state,
        method: form.method || undefined,
        transaction_no: form.transaction_no || undefined,
        page_amount: form.page_amount ? minor(form.page_amount) : undefined,
        amount: form.amount ? minor(form.amount) : undefined,
        payment_fee: paymentFee(form.payment_fee, form.amount ? minor(form.amount) : undefined),
        quantity: form.quantity === '' ? undefined : Number(form.quantity),
        delivered: form.delivered === '' ? undefined : Number(form.delivered),
        paid_at: form.paid_at ? new Date(form.paid_at).toISOString() : undefined
      },
      request
    )
    if (next) emit('review', id)
    else emit('saved', id)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.receipt label:not(.flex) {
  display: grid;
  gap: 6px;
  font-size: 13px;
}
</style>
