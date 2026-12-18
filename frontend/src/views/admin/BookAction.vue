<template>
  <BaseDialog :show="true" :title="names[action]" @close="close">
    <form class="book-form grid grid-cols-2 gap-4 text-sm" @submit.prevent="submit">
      <div v-if="order || edit.stock" class="col-span-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
        <b>{{ shop }}</b> · {{ names[product] }} {{ order ? ' · 批次 #' + order.id : '' }}
        <p v-if="order" class="mt-1 break-words text-xs text-gray-500">{{ title }}</p>
        <p v-if="order" class="mt-1">已入库 {{ order.delivered }}/{{ deliveryTarget(order) }} · 净支出 {{ money(order.net, currency) }}</p>
      </div>
      <label v-if="action === 'deliver' || action === 'reserve'">数量
        <input v-model.number="quantity" class="input" required type="number" min="1" :max="maximum" />
      </label>
      <template v-if="action === 'refund'">
        <label>退款交易号<input v-model.trim="transaction" required class="input" /></label>
        <label>交易时间<input v-model="at" required class="input" type="datetime-local" step="1" /></label>
      </template>
      <label v-if="['refund', 'allocate', 'correct'].includes(action)">
        {{ action === 'correct' ? '更正后实付' : action === 'refund' ? '本次退款' : '分摊至目标批次' }}（{{ currency }}）
        <input v-model="amount" required class="input" inputmode="decimal" />
      </label>
      <label v-if="['refund', 'voucher'].includes(action)">凭证引用
        <input v-model.trim="voucher" class="input" placeholder="票据编号或归档位置" />
      </label>
      <template v-if="action === 'review_delivery' && order">
        <p class="col-span-2 text-xs text-gray-500">
          原购 {{ order.quantity }} 份，已入库 {{ order.delivered }} 份，累计退款 {{ money(order.refunded, order.currency) }}。
          只退差价请填 0。商家后来同意补发时，可调低退回份数，再按实际收货入库。
        </p>
        <label>累计不再发货的份数<input v-model.number="cancelledDelivery" class="input" required
          type="number" min="0" :max="order.quantity - order.delivered" /></label>
        <div class="self-end pb-2">
          <p>仍待交付 {{ Math.max(0, order.quantity - order.delivered - cancelledDelivery) }} 份</p>
        </div>
        <label class="col-span-2 flex items-center gap-2">
          <input v-model="checkedDelivery" type="checkbox" required />
          已向商家核对未发货份数。此次调整不会新增退款或变更已入库的内容。
        </label>
      </template>
      <label v-if="action === 'allocate'"
        >目标账号批次<select v-model="target" class="input" required>
          <option
            v-for="o in books?.orders.filter(
              (o) => o.product === 'account' && o.paid_at && o.currency === currency
            )"
            :key="o.id"
            :value="o.id"
          >
            #{{ o.id }} {{ o.shop }}
          </option>
        </select></label
      >
      <template v-if="action === 'deliver'">
        <p v-if="receipt?.delivered != null" class="col-span-2 text-xs text-gray-500">
          回执累计交付 {{ receipt.delivered }} 份，已入库 {{ order?.delivered }} 份。请核对本次新增数量。
        </p>
        <label
          >有效期<select v-model="lifetime" class="input">
            <option value="none">未指定</option>
            <option value="date">固定到期时间</option>
            <option value="hours">启用后计时</option>
          </select></label
        >
        <label v-if="lifetime === 'date'"
          >到期时间<input v-model="expiry" type="datetime-local" required class="input"
        /></label>
        <label v-if="lifetime === 'hours'"
          >有效小时数<input v-model.number="hours" type="number" min="1" max="87600" required class="input"
        /></label>
        <label class="col-span-2"
          >库存标识（选填）<textarea
            v-model="labels"
            rows="4"
            class="input"
            :placeholder="
              product === 'phone'
                ? '每行一份权益编号。仅限可保留的权益，请勿输入短信验证码。'
                : '每行一个邮箱或内部编号，请勿输入密码或令牌。'
            "
          ></textarea>
        </label>
      </template>
      <label v-if="action === 'hold_phone'" class="col-span-2"
        >任务 #{{ job?.id }} · 接码权益
        <select v-model="phone" class="input">
          <option value="">优先预留最早到期的可用权益</option>
          <option
            v-for="s in books?.stock.filter((s) => s.product === 'phone' && s.state === 'ready')"
            :key="s.id"
            :value="s.id"
          >
            #{{ s.id }} · {{ s.shop }} · {{ s.label || '批次 #' + s.order_id }} ·
            {{ money(s.cost, s.currency) }}
          </option>
        </select>
      </label>
      <p v-if="action === 'hold_phone'" class="col-span-2 text-xs text-gray-500">
        只占用已有库存。确认实际扣费后再登记消耗，库存不足不会自动购买。
      </p>
      <div v-if="action === 'refund' && edit.hold && stock" class="col-span-2 space-y-1 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">
        <strong>任务 #{{ job?.id }} · 接码权益 #{{ stock.id }} · 剩余成本 {{ money(stock.cost, stock.currency) }}</strong>
        <p>服务流水号 {{ lastReview?.service_ref || '未记录' }} · {{ phoneDelivery[lastReview?.delivery ?? 'unknown'] }}</p>
        <p>仅登记这份权益实际到账的退款。保留扣费和交付历史，已消耗的权益不会重新入库。整单退款请从原采购单登记。</p>
      </div>
      <p v-else-if="edit.hold" class="col-span-2">
        任务 #{{ job?.id }} · 权益 #{{ edit.hold.unit_id }}。
        {{
          action === 'spent_phone'
            ? job?.status === 'skipped' ? '原任务已跳过。扣费保留在原任务下，可以稍后从库存补记归属。' : '确认已扣费后，消耗只计入本次任务。'
            : action === 'release_phone'
              ? '确认未扣费后释放预留。已过期或作废的权益不会重新入库。'
              : action === 'review_phone'
                ? '已扣费。本次只补记交付情况，保留原记录，库存和费用不变。'
                : '结果未知期间保留占用，跳过或完成任务后仍需核对。'
        }}
      </p>
      <template v-if="edit.hold && action !== 'refund'">
        <label>实际交付<select v-model="deliveryResult" class="input">
          <option v-for="(value, key) in phoneDelivery" :key="key" :value="key"
            :disabled="lastReview?.delivery === 'received' ? key !== 'received' : key === 'unknown' && !!lastReview && lastReview.delivery !== 'unknown'">{{ value }}</option>
        </select></label>
        <label>核对原因<select v-model="reviewReason" class="input">
          <option v-for="(value, key) in phoneReason" :key="key" :value="key">{{ value }}</option>
        </select></label>
        <label>单次服务流水号（选填）<input v-model.trim="serviceRef" class="input" maxlength="128"
          :readonly="action === 'review_phone' && !!lastReview?.service_ref" placeholder="服务方流水号，非验证码" /></label>
        <label>{{ action === 'spent_phone' ? '扣费发生时间' : '结果发生时间' }}<input v-model="observedAt" type="datetime-local" step="1" class="input" /></label>
        <p v-if="action === 'spent_phone' && edit.hold.state === 'uncertain'" class="col-span-2 text-xs text-gray-500">
          按服务流水填写实际扣费时间，可以早于上次核对。留空时按本次登记时间记录。
        </p>
        <p v-if="action === 'spent_phone' && ['missing', 'expired'].includes(deliveryResult)"
          class="col-span-2 text-xs text-amber-600">将登记已扣费，交付异常单独保留，便于向服务方核对。</p>
      </template>
      <label v-if="action === 'replace'" class="col-span-2"
        >补发账号邮箱或编号<input v-model.trim="label" class="input" required
      /></label>
      <label v-if="action === 'reserve'"
        >命名前缀<input v-model.trim="prefix" class="input" :placeholder="shop"
      /></label>
      <p v-if="action === 'reserve'" class="col-span-2 text-xs text-gray-500">
        预留库存并按商家、批次和序号生成建议名。随后可在授权任务中逐个确认身份。
      </p>
      <label v-if="action === 'bind' || action === 'consume' || action === 'rebind'" class="col-span-2"
        >关联账号<select v-model="accountId" class="input" required>
          <option value="">选择已授权账号</option>
          <option v-for="a in books?.accounts.filter((a) => !a.removed_at)" :key="a.id" :value="a.id">
            #{{ a.id }} {{ a.name }}　{{ a.email }}
          </option>
        </select></label
      >
      <p v-if="action === 'consume'" class="col-span-2">
        仅登记已实际使用的 1 份接码权益，成本会计入所选账号。
      </p>
      <p v-if="action === 'claim'" class="col-span-2">
        将选中的 {{ edit.ids?.length }} 笔个人流水列入同一张报销单。
        <template v-if="sameClaimOwner">{{ claimAmount }}，结清需另行确认。</template>
        <span v-else class="text-amber-600">请按同一经办人和币种分别列单。</span>
      </p>
      <p v-if="action === 'settle'" class="col-span-2">报销单 #{{ edit.cash?.claim_id }} 共 {{ claimItems.length }} 笔，{{ claimAmount }}。
        {{ cashNet(claimItems) > 0 ? '已实际到账？' : '已核对并完成冲减或核销？' }}</p>
      <p v-if="action === 'upstream_removed'" class="col-span-2">
        已收到上游明确删除 {{ edit.owner?.name }} 的通知？401 或临时异常不足以确认删除。
      </p>
      <label v-if="action === 'refund'" class="col-span-2 flex items-center gap-2">
        <input v-model="checkedBill" required type="checkbox" />已核对退款账单、交易号和实际金额
      </label>
      <p v-if="problem" role="alert" class="col-span-2 text-rose-600">{{ problem }}
        <a :href="'/usage?view=activity&trace=' + request" class="ml-2 underline" target="_blank" rel="noopener">查看操作日志</a>
      </p>
      <div class="col-span-2 mt-2 flex justify-end gap-2">
        <button type="button" :disabled="saving" class="btn btn-secondary" @click="close">返回</button>
        <button class="btn btn-primary order-last" :disabled="saving || unchangedReview || !sameClaimOwner">
          {{ saving ? '保存中…' : action === 'settle' ? claimAction(claimItems) : names[action] }}
        </button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { deliveryTarget } from './checkout'
import { bookAPI, localTime, cashNet, claimAction, minor, money, names, phoneDelivery, phoneReason, type Books, type Edit } from '@/api/purchaseBook'
const props = defineProps<{ edit: Edit; books?: Books }>()
const emit = defineEmits<{ close: []; saved: [id: number] }>()
const { action, stock, job, cash, owner, ids } = props.edit
const claimItems = (action === 'claim' || action === 'settle') ? props.books?.cash.filter(c =>
  action === 'claim' ? ids?.includes(c.id) : c.claim_id === cash?.claim_id) ?? [] : []
const sameClaimOwner = new Set(claimItems.map(c => JSON.stringify([c.operator_name, c.currency]))).size <= 1
const claimAmount = (cashNet(claimItems) < 0 ? '应冲减 ' : '应报销 ') +
  money(Math.abs(cashNet(claimItems)), claimItems[0]?.currency ?? 'CNY')
const order = props.edit.order ?? props.books?.orders.find((o) => o.id === stock?.order_id)
const cancelledDelivery = ref(order?.cancelled_delivery ?? 0)
const checkedDelivery = ref(false)
watch(cancelledDelivery, () => { checkedDelivery.value = false }, { flush: 'sync' })
const receipt = props.books?.receipts?.find((r) => r.order_id === order?.id)
const phone = ref<number | ''>('')
const lastReview = props.books?.phone_reviews?.find(r => r.hold_id === props.edit.hold?.id)
const serviceRef = ref(lastReview?.service_ref || '')
const observedAt = ref('')
const reviewReason = ref(action === 'review_phone' ? 'manual_review' : lastReview?.reason ?? 'manual_review')
const deliveryResult = ref(lastReview?.delivery ?? 'unknown')
const unchangedReview = computed(() => action === 'review_phone' && deliveryResult.value === lastReview?.delivery &&
  serviceRef.value === (lastReview?.service_ref || '') && reviewReason.value === lastReview?.reason)
const shop = order?.shop || ''
const title = order?.title || ''
const product = order?.product ?? stock?.product ?? 'account'
const currency = order?.currency || 'CNY'
const quantity = ref(action === 'deliver' && order ? deliveryTarget(order) - order.delivered : 1)
const maximum = action === 'deliver' && order ? deliveryTarget(order) - order.delivered : stock ? 1 : 10000
const transaction = ref('')
const amount = ref('')
const voucher = ref(cash?.voucher || '')
const target = ref<number>(),
  prefix = ref(''),
  labels = ref(''),
  lifetime = ref('none'),
  expiry = ref(''),
  hours = ref(24),
  label = ref('')
const accountId = ref<number | ''>('')
const at = ref(localTime())
const problem = ref(''),
  saving = ref(false)
const request = crypto.randomUUID()
const checkedBill = ref(false)
watch([amount, transaction, at], () => { checkedBill.value = false }, { flush: 'sync' })
function close() {
  if (!saving.value) emit('close')
}
async function submit() {
  if (saving.value || unchangedReview.value || !sameClaimOwner) return
  problem.value = ''
  saving.value = true
  try {
    const data: Record<string, unknown> = {
      order_id: order?.id,
      job_id: job?.id,
      unit_id: stock?.id,
      cash_id: cash?.id,
      claim_id: cash?.claim_id,
      account_id: owner?.id || accountId.value || undefined,
      ids
    }
    if (action === 'hold_phone') data.unit_id = phone.value || undefined
    if (props.edit.hold && action === 'refund') {
      if (!checkedBill.value || !stock || !lastReview || minor(amount.value) <= 0 || minor(amount.value) > stock.cost)
        throw new Error('请核对退款账单，退款不能超过这份权益的剩余成本。')
      Object.assign(data, { hold_id: props.edit.hold.id, previous_review: lastReview.id, expected_refunded: order?.refunded })
    } else if (props.edit.hold) Object.assign(data, {
      hold_id: props.edit.hold.id,
      previous_review: lastReview?.id ?? null,
      delivery_result: deliveryResult.value,
      review_reason: reviewReason.value,
      service_ref: serviceRef.value || undefined,
      observed_at: observedAt.value ? new Date(observedAt.value).toISOString() : undefined
    })
    if (action === 'refund')
      Object.assign(data, { transaction_no: transaction.value, at: new Date(at.value).toISOString() })
    if (['refund', 'voucher'].includes(action)) data.voucher = voucher.value
    if (['refund', 'allocate', 'correct'].includes(action)) data.amount = minor(amount.value)
    if (action === 'correct') data.previous = cash?.amount
    if (action === 'rebind') data.previous = stock?.account_id
    if (action === 'allocate') data.target = target.value
    if (action === 'replace') Object.assign(data, { target: stock?.id, label: label.value })
    if (action === 'reserve') Object.assign(data, { quantity: quantity.value, prefix: prefix.value })
    if (action === 'review_delivery' && order) Object.assign(data, {
      quantity: cancelledDelivery.value,
      confirmed: checkedDelivery.value,
      previous_revision: order.delivery_revision ?? 0,
      expected_delivered: order.delivered,
      expected_refunded: order.refunded,
      expected_receipt: receipt?.id ?? null
    })
    if (action === 'deliver')
      Object.assign(data, {
        quantity: quantity.value,
        expected_delivery_revision: order?.delivery_revision ?? 0,
        expected_delivered: order?.delivered,
        expected_receipt: receipt?.id ?? null,
        labels: labels.value
          .split(/\r?\n/)
          .map((s) => s.trim())
          .filter(Boolean),
        expires_at: lifetime.value === 'date' ? new Date(expiry.value).toISOString() : undefined,
        validity_hours: lifetime.value === 'hours' ? hours.value : undefined
      })
    const id = await bookAPI.save(action, data, request)
    emit('saved', id)
  } catch (e) {
    problem.value = (e as Error).message || '请刷新后核对记录'
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.book-form dd {
  @apply mt-0.5 font-medium text-gray-800 dark:text-gray-100;
}

.book-form label:not(.flex) {
  display: grid;
  gap: 6px;
  font-size: 13px;
}
</style>
