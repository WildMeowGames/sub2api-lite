<template>
  <BaseDialog show title="登记采购" @close="close">
    <form id="purchase-record" autocomplete="off" class="space-y-4 text-sm" @submit.prevent="save">
      <div v-if="offer" class="space-y-1.5 rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
        <div class="flex items-center gap-2">
          <b>{{ shop }}</b>
          <span class="text-xs text-gray-500">{{ names[kind] }}</span>
          <span v-if="linked" class="ml-auto text-xs text-primary-600">同次采购 #{{ linked.with_order }}</span>
        </div>
        <p class="break-words text-xs leading-5 text-gray-500">{{ offer.sourceTitle }}</p>
      </div>
      <div v-else class="grid grid-cols-2 gap-3">
        <label>商家名称<input v-model.trim="shop" class="input" required placeholder="输入店主或商家名" /></label>
        <label>类别<select v-model="kind" class="input">
          <option value="account">账号</option><option value="phone">接码权益</option><option value="fee">共用费用</option>
        </select></label>
        <label v-if="kind === 'fee'" class="col-span-2">用途<input v-model.trim="title" class="input" required /></label>
      </div>
      <div v-if="kind !== 'fee'" class="space-y-2">
        <div class="flex items-center justify-between gap-3">
          <label for="purchase-delivery">交付内容</label>
          <b class="text-xs tabular-nums text-primary-600 dark:text-primary-400" aria-live="polite">已识别 {{ quantity }} 份</b>
        </div>
        <textarea id="purchase-delivery" v-model="text" required rows="6" spellcheck="false"
          class="input resize-y font-mono text-sm"
          :placeholder="kind === 'phone' ? '粘贴接码内容，每行一个' : '粘贴发货原文，每行一份，自动跳过说明和空行'" />
        <p class="text-xs text-gray-500">{{ formatHint }}</p>
        <p v-if="invalidLines.length" class="text-xs text-amber-700 dark:text-amber-400">
          第 {{ invalidLines.slice(0, 6).join('、') }}{{ invalidLines.length > 6 ? ' 等' : '' }} 行格式不符，不会入库
        </p>
      </div>
      <label>实付总额（{{ currency }}）
        <input v-model.trim="amount" required class="input" inputmode="decimal" placeholder="按账单填写，含手续费" />
      </label>
      <div v-if="kind !== 'fee' && total && quantity > 0" class="flex justify-between text-xs text-gray-500" aria-live="polite">
        <span>共 {{ quantity }} 份 · 实付 {{ money(total, currency) }}</span>
        <span>平均每份 {{ money(Math.round(total / quantity), currency) }}</span>
      </div>
      <p v-if="problem" role="alert" class="text-sm text-rose-600">{{ problem }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">取消</button>
      <button type="submit" form="purchase-record" class="btn btn-primary" :disabled="saving">
        {{ saving ? '保存中…' : kind === 'fee' ? '确认记账' : '记账并入库' }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { parseDelivery } from './purchaseDelivery'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { bookAPI, minor, money, names, type Product } from '@/api/purchaseBook'
import type { ProcurementOffer, ProcurementProduct } from '@/api/workspace'

const props = defineProps<{
  offer?: ProcurementOffer
  product?: ProcurementProduct
  linked?: { with_order: number; expected_members: number }
}>()
const emit = defineEmits<{ close: []; saved: [id: number, product: Product] }>()
const { offer } = props
const kind = ref<Product>(props.product === 'openai-phone-verification' ? 'phone' : 'account')
const shop = ref(offer?.sourceStoreName?.trim() || offer?.sourceName?.trim() || offer?.sourceId || '')
const title = ref(offer?.sourceTitle ?? '')
const text = ref('')
const amount = ref('')
const currency = offer?.currency || 'CNY'
const formatHint = computed(() => kind.value === 'phone'
  ? '一行一个码，空行跳过。有「卡密内容」标题时，从下一行开始。'
  : '仅识别 a----b----c 格式，三段均不能为空')
const parsed = computed(() => parseDelivery(text.value, kind.value))
const items = computed(() => parsed.value.items)
const invalidLines = computed(() => parsed.value.invalidLines)
const quantity = computed(() => kind.value === 'fee' ? 1 : items.value.length)
const total = computed(() => {
  try { return minor(amount.value) } catch { return 0 }
})
const problem = ref('')
const saving = ref(false)
const request = crypto.randomUUID()

function close() {
  if (!saving.value) emit('close')
}

async function save() {
  if (saving.value) return
  saving.value = true
  problem.value = ''
  try {
    const paid = minor(amount.value)
    if (paid <= 0) throw new Error('实付总额必须大于零')
    if (!quantity.value) throw new Error('未识别到有效交付内容。' + formatHint.value)
    if (quantity.value > 10000)
      throw new Error('每批请登记 1 至 10000 份')
    const seen = new Map<string, number>()
    for (const [i, line] of items.value.entries()) {
      if (seen.has(line)) throw new Error('第 ' + (i + 1) + ' 份与第 ' + seen.get(line) + ' 份内容重复，请核对')
      seen.set(line, i + 1)
    }
    const id = await bookAPI.save('record_purchase', {
      ...props.linked, shop: shop.value, source_id: offer?.sourceId, url: offer?.url,
      product: kind.value, title: offer || kind.value === 'fee' ? title.value : undefined,
      unit_price: offer?.price != null && offer.currency === currency ? Math.round(offer.price * 100) : undefined,
      quantity: quantity.value, items: items.value, currency, amount: paid
    }, request)
    emit('saved', id, kind.value)
  } catch (e) {
    problem.value = (e as Error).message || '保存结果待核对，请先查看我的采购'
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
label {
  @apply grid min-w-0 gap-1.5 text-[13px] font-medium text-gray-700 dark:text-gray-200;
}
</style>
