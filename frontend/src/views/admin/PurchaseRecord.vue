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
      <label v-if="kind !== 'fee'">
        <span class="flex items-center justify-between">
          <span>交付内容</span>
          <span class="text-xs text-gray-500">{{ items.length ? '已识别 ' + items.length + ' 份' : '每份一行，自动计数' }}</span>
        </span>
        <textarea v-model="text" rows="5" spellcheck="false" class="input resize-y font-mono text-sm"
          placeholder="粘贴商家交付的整批内容，空行会自动忽略。只记数量时可留空。" />
      </label>
      <div class="grid grid-cols-2 gap-3">
        <label v-if="kind !== 'fee'">数量
          <input v-if="items.length" class="input" type="number" :value="quantity" readonly />
          <input v-else v-model.number="count" class="input" type="number" min="1" max="10000" step="1" required />
        </label>
        <label :class="{'col-span-2': kind === 'fee'}">实付总额（{{ currency }}）
          <input v-model.trim="amount" required class="input" inputmode="decimal" placeholder="按账单填写，含手续费" />
        </label>
      </div>
      <div v-if="kind !== 'fee' && total && quantity > 0" class="flex justify-between text-xs text-gray-500" aria-live="polite">
        <span>共 {{ quantity }} 份 · 实付 {{ money(total, currency) }}</span>
        <span>平均每份 {{ money(Math.round(total / quantity), currency) }}</span>
      </div>
      <details class="border-t border-gray-100 pt-3 dark:border-dark-700">
        <summary class="cursor-pointer text-xs text-gray-500">订单、付款和报销信息（选填）</summary>
        <div class="mt-3 grid grid-cols-2 gap-3">
          <label>商家单号<input v-model.trim="trade" class="input" maxlength="128" /></label>
          <label>付款交易号<input v-model.trim="transaction" class="input" maxlength="128" /></label>
          <label>支付方式<select v-model="method" class="input">
            <option value="other">未指定 / 其他</option><option value="wechat">微信</option><option value="alipay">支付宝</option>
          </select></label>
          <label>已含手续费<input v-model.trim="fee" class="input" inputmode="decimal" placeholder="仅记录，不另计" /></label>
          <label>购买时间<input v-model="at" class="input" type="datetime-local" step="1" /></label>
          <label>币种<select v-model="currency" class="input">
            <option v-for="code in ['CNY','USD','HKD','EUR']" :key="code">{{ code }}</option>
          </select></label>
          <label>付款方<select v-model="payer" class="input">
            <option value="personal">个人垫付</option><option value="company">公司支付</option>
          </select></label>
          <label>经办人<input v-model.trim="operator" class="input" placeholder="本人" /></label>
          <label class="col-span-2">项目<input v-model.trim="project" class="input" /></label>
        </div>
      </details>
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
import { useStorage } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { bookAPI, localTime, minor, money, names, paymentFee, type Product } from '@/api/purchaseBook'
import type { ProcurementOffer, ProcurementProduct } from '@/api/workspace'

const props = defineProps<{
  offer?: ProcurementOffer
  product?: ProcurementProduct
  linked?: { with_order: number; expected_members: number }
}>()
const emit = defineEmits<{ close: []; saved: [id: number] }>()
const { offer } = props
const kind = ref<Product>(props.product === 'openai-phone-verification' ? 'phone' : 'account')
const shop = ref(offer?.sourceStoreName?.trim() || offer?.sourceName?.trim() || offer?.sourceId || '')
const title = ref(offer?.sourceTitle ?? '')
const text = ref('')
const count = ref(1)
const amount = ref('')
const currency = ref(offer?.currency || 'CNY')
const fee = ref('')
const trade = ref('')
const transaction = ref('')
const method = ref('other')
const at = ref(localTime())
const operator = useStorage('lite.pay.operator', '')
const project = useStorage('lite.pay.project', '')
const payer = useStorage('lite.pay.payer', 'personal')
const items = computed(() => kind.value === 'fee' ? [] : text.value.split(/\r\n?|\n/).map(s => s.trim()).filter(Boolean))
const quantity = computed(() => kind.value === 'fee' ? 1 : items.value.length || count.value)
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
    if (!Number.isSafeInteger(quantity.value) || quantity.value < 1 || quantity.value > 10000)
      throw new Error('每批请登记 1 至 10000 份')
    const seen = new Map<string, number>()
    for (const [i, line] of items.value.entries()) {
      if (seen.has(line)) throw new Error('第 ' + (i + 1) + ' 份与第 ' + seen.get(line) + ' 份内容重复，请核对')
      seen.set(line, i + 1)
    }
    const id = await bookAPI.save('record_purchase', {
      ...props.linked, shop: shop.value, source_id: offer?.sourceId, url: offer?.url,
      product: kind.value, title: offer || kind.value === 'fee' ? title.value : undefined,
      unit_price: offer?.price != null && offer.currency === currency.value ? Math.round(offer.price * 100) : undefined,
      quantity: quantity.value, items: items.value, currency: currency.value, amount: paid,
      payment_fee: paymentFee(fee.value, paid), merchant_order: trade.value, transaction_no: transaction.value,
      method: method.value, at: at.value ? new Date(at.value).toISOString() : undefined,
      operator_name: operator.value, payer: payer.value, project: project.value
    }, request)
    emit('saved', id)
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
