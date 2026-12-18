<template>
  <div class="mt-2 flex items-center gap-1.5 text-xs" @mouseenter="checkLimits()" @focusin="checkLimits()">
    <div class="flex h-8 shrink-0 items-center overflow-hidden rounded-lg border border-gray-200 dark:border-dark-600">
      <button type="button" class="adjust" :aria-label="t('procurement.minus')" :disabled="busy || range.disabled || amount <= range.minimum"
        @click="step(-1)">−</button>
      <input v-model.number="amount" type="number" step="1" :aria-label="t('procurement.quantity')" :min="range.minimum"
        :max="range.maximum" :disabled="busy || range.disabled" class="w-9 bg-transparent text-center text-sm tabular-nums focus:outline-primary-500"
        @keydown.enter="normalize" />
      <button type="button" class="adjust" :aria-label="t('procurement.plus')" :disabled="busy || range.disabled || (range.maximum != null && amount >= range.maximum)"
        @click="step(1)">+</button>
    </div>
    <select v-model="method" :disabled="busy" aria-label="支付方式"
      class="h-8 w-[4.75rem] shrink-0 rounded-lg border border-gray-200 bg-transparent pl-1.5 text-xs dark:border-dark-600 dark:bg-dark-800">
      <option value="alipay">支付宝</option>
      <option value="wechat">微信</option>
    </select>
    <button type="button" class="h-8 min-w-0 flex-1 whitespace-nowrap rounded-lg bg-primary-600 px-1 font-medium text-white hover:bg-primary-700 disabled:cursor-not-allowed disabled:opacity-45"
      :disabled="busy || disabled" :title="buyHint" @click="buy">
      {{ busy ? '处理中…' : changedPrice ? '确认购买' : t('procurement.buy') }}
    </button>
  </div>
  <div v-if="message || changedPrice" role="status" class="mt-2 text-xs leading-5 text-amber-700 dark:text-amber-400">
    <template v-if="changedPrice">商家整单应付 {{ money(changedPrice, 'CNY') }}，高于原报价。请确认后购买。</template>
    <template v-else>{{ message }}</template>
    <button v-if="needsProfile" class="ml-1 underline" @click="emit('openProfile')">补充资料</button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { bookAPI, money, names, type PaymentMethod } from '@/api/purchaseBook'
import { workspaceAPI, type ProcurementOffer, type ProcurementProduct, type PurchaseLimits } from '@/api/workspace'
import { useAppStore } from '@/stores/app'
import { quantityRange, clampQuantity } from './procurement'
import { paymentWindow } from './cashier'
import { shopURL } from './checkout'

const emit = defineEmits<{ created: [id: number]; openProfile: []; lost: [] }>()
const props = defineProps<{
  offer: ProcurementOffer
  product: ProcurementProduct
  offset: number
  linked?: { with_order: number; expected_members: number }
  waiting?: boolean
}>()
const method = defineModel<PaymentMethod>('method', { required: true })
const app = useAppStore()
const busy = ref(false)
const message = ref('')
const needsProfile = ref(false)
const changedPrice = ref<number>()
const { t } = useI18n()
const limits = ref<PurchaseLimits>()
const range = computed(() => quantityRange(props.offer, limits.value))
const amount = ref(clampQuantity(1, range.value))

const disabled = computed(() => props.waiting || range.value.disabled || !shopURL(props.offer.url) ||
  props.offer.currency !== 'CNY' || (props.offer.price ?? 0) <= 0)
const buyHint = computed(() => '向商家下单并打开' + names[method.value] + '付款页，扫码时核对金额')

let checked = 0
let pending: Promise<void> | undefined
function checkLimits() {
  const link = props.offer.url
  if (busy.value || pending) return pending
  if (!link || Date.now() - checked < 30000) return
  if (!/^https:\/\/(?:www\.16688\.(?:com\.cn|store)\/goods\/G[0-9]+|wzyp\.cn\/item\/[a-zA-Z0-9]+)$/.test(link)) return
  pending = workspaceAPI.purchaseLimits(link).then(result => {
    if (!busy.value && props.offer.url === link) {
      limits.value = result.stock?.state === 'ready' || result.stock?.state === 'hidden' ? result : undefined
    }
  }).catch(() => {
    limits.value = undefined
  }).finally(() => {
    pending = undefined
    checked = Date.now()
  })
  return pending
}

function normalize() {
  amount.value = clampQuantity(Number(amount.value), range.value)
}

function step(delta: number) {
  amount.value = clampQuantity(Number(amount.value) + delta, range.value)
}

watch(() => [props.offer.stockCount, props.offer.minOrderQuantity, props.offer.effectiveStatus], () => {
  checked = 0
  limits.value = undefined
})
watch(range, normalize)

function clearNotice() {
  message.value = ''
  needsProfile.value = false
  changedPrice.value = undefined
}
watch([amount, method, () => props.offer.price, () => props.offer.url], clearNotice, { flush: 'sync' })

async function buy() {
  if (busy.value || disabled.value) return
  normalize()
  const quantity = amount.value
  const selected = method.value
  const limit = changedPrice.value ?? Math.round((props.offer.price ?? 0) * 100) * quantity
  clearNotice()
  let popup: ReturnType<typeof paymentWindow>
  try {
    popup = paymentWindow()
  } catch (error) {
    message.value = (error as Error).message
    return
  }
  busy.value = true
  try {
    const result = await bookAPI.purchase({
      offer: props.offer, product: props.product, quantity, offset: props.offset
    }, selected, crypto.randomUUID(), limit, props.linked)
    if (result.state !== 'ready' && result.state !== 'browser') popup.close()
    switch (result.state) {
      case 'ready':
        try { popup.visit(result.url) }
        catch (e) { popup.close(); app.showWarning((e as Error).message) }
        emit('created', result.id)
        return
      case 'existing':
        app.showInfo('该商品已有待处理订单，已打开原单')
        emit('created', result.id)
        return
      case 'unknown':
        app.showWarning('商家下单结果待核对，请勿重复下单')
        emit('created', result.id)
        return
      case 'rejected':
        message.value = '商家未接受订单，请查看商品要求。'
        return
      case 'price':
        if (amount.value === quantity && method.value === selected) changedPrice.value = result.total
        return
      case 'quantity':
        limits.value = { minimum: result.minimum, maximum: result.maximum }
        normalize()
        message.value = range.value.disabled ? '库存不足，未下单。' : '可购数量已更新，请核对后重新购买。'
        return
      case 'input':
        message.value = result.message
        needsProfile.value = result.profile
        return
      case 'method':
        message.value = result.methods?.length ? '请改用' + result.methods.map(m => names[m]).join('或') : '商家暂无可用的支付方式。'
        return
      case 'browser':
        try { popup.visit(props.offer.url) }
        catch (e) { popup.close(); app.showWarning((e as Error).message) }
        app.showInfo('商家要求浏览器确认，已打开原商品。请在商家页核对数量和付款方式。')
        emit('created', result.id)
        return
    }
  } catch (e) {
    popup.close()
    const error = e as { message?: string; status?: number }
    if (error.status === 400) message.value = error.message || '请核对商品信息'
    else {
      app.showWarning('未能确认提交结果，请先查看我的采购，避免重复下单')
      emit('lost')
    }
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.adjust {
  @apply h-full w-6 text-base text-gray-600 hover:bg-gray-100 disabled:opacity-30 dark:text-gray-300 dark:hover:bg-dark-700;
}
input[type='number'] { appearance: textfield; }
input::-webkit-inner-spin-button, input::-webkit-outer-spin-button { appearance: none; }
</style>
