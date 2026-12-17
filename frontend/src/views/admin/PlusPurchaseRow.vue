<template>
  <div class="mt-2 flex items-center gap-2 text-xs" @mouseenter="checkLimits()" @focusin="checkLimits()">
    <div class="flex h-8 shrink-0 items-center overflow-hidden rounded-lg border border-gray-200 dark:border-dark-600">
      <button type="button" class="adjust" :aria-label="t('procurement.minus')" :disabled="range.disabled || amount <= range.minimum"
        @click="step(-1)">−</button>
      <input v-model.number="amount" type="number" step="1" :aria-label="t('procurement.quantity')" :min="range.minimum"
        :max="range.maximum" :disabled="range.disabled" class="w-12 bg-transparent text-center text-sm tabular-nums focus:outline-primary-500"
        @change="normalize" @keydown.enter="normalize" />
      <button type="button" class="adjust" :aria-label="t('procurement.plus')" :disabled="range.disabled || (range.maximum != null && amount >= range.maximum)"
        @click="step(1)">+</button>
    </div>
    <span class="min-w-0 flex-1 truncate text-center tabular-nums text-gray-500 dark:text-gray-400" :title="rangeHint">
      {{ range.disabled ? '—' : rangeHint }}
    </span>
    <button type="button" class="h-8 shrink-0 rounded-lg bg-primary-600 px-3 font-medium text-white hover:bg-primary-700 disabled:cursor-not-allowed disabled:opacity-45"
      :disabled="range.disabled || buying" :title="t('procurement.purchaseHint')"
      @click="buy">{{ t('procurement.buy') }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { workspaceAPI, type ProcurementOffer, type PurchaseLimits } from '@/api/workspace'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { quantityRange, clampQuantity } from './procurement'

const props = defineProps<{ offer: ProcurementOffer }>()
const { t } = useI18n()
const app = useAppStore()
const { copyToClipboard } = useClipboard()
const limits = ref<PurchaseLimits>()
const range = computed(() => quantityRange(props.offer, limits.value))
const amount = ref(clampQuantity(1, range.value))
const buying = ref(false)
const rangeHint = computed(() => {
  const { minimum, maximum } = range.value
  const label = maximum == null ? minimum + '+' : minimum + '–' + maximum
  return limits.value?.maximum == null ? '≈' + label : label
})

let checked = 0
let pending: Promise<void> | undefined
function checkLimits() {
  const link = props.offer.url
  if (pending) return pending
  if (!link || Date.now() - checked < 30000) return
  if (!/^https:\/\/(?:www\.16688\.(?:com\.cn|store)\/goods\/G[0-9]+|wzyp\.cn\/item\/[a-zA-Z0-9]+)$/.test(link)) return
  pending = workspaceAPI.purchaseLimits(link).then(result => {
    if (props.offer.url === link) limits.value = result
  }).catch(() => {
    limits.value = { unavailable: true }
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

async function buy() {
  if (buying.value || range.value.disabled) return
  buying.value = true
  const requested = Number(amount.value)
  try {
    await checkLimits()
    normalize()
    if (range.value.disabled || requested !== amount.value) {
      app.showWarning(t('procurement.quantityChanged'))
      return
    }
    // Neither shop accepts a quantity in its public item link. Hand off only
    // the number, leaving contact details, order confirmation and payment to the buyer.
    const copied = copyToClipboard(String(amount.value), t('procurement.quantityCopied', { count: amount.value }))
    window.open(props.offer.url, '_blank', 'noopener,noreferrer')
    await copied
  } finally {
    buying.value = false
  }
}
</script>

<style scoped>
.adjust {
  @apply h-full w-7 text-base text-gray-600 hover:bg-gray-100 disabled:opacity-30 dark:text-gray-300 dark:hover:bg-dark-700;
}
input[type='number'] { appearance: textfield; }
input::-webkit-inner-spin-button, input::-webkit-outer-spin-button { appearance: none; }
</style>
