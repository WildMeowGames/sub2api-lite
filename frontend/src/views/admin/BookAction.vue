<template>
  <BaseDialog :show="true" :title="names[action]" @close="close">
    <form class="book-form grid grid-cols-2 gap-4 text-sm" @submit.prevent="submit">
      <div v-if="order || quote || edit.stock" class="col-span-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
        <b>{{ shop }}</b> · {{ names[product] }} {{ order ? ' · 批次 #' + order.id : '' }}
        <p v-if="order || quote" class="mt-1 break-words text-xs text-gray-500">{{ title }}</p>
        <p v-if="order" class="mt-1">
          已交付 {{ order.delivered }}/{{ order.quantity }}　{{
            order.net == null ? '报价合计 ' + money(estimate, currency) : '净支出 ' + money(order.net, currency)
          }}
        </p>
      </div>
      <template v-if="action === 'order'">
        <template v-if="!quote">
          <label>商家名称<input v-model.trim="shop" required class="input" /></label>
          <label
            >商家标识<input v-model.trim="source" required class="input" placeholder="同一店铺沿用同一标识"
          /></label>
          <label
            >类别<select v-model="product" class="input">
              <option value="account">账号</option>
              <option value="phone">接码权益</option>
              <option value="fee">共用费用</option>
            </select></label
          >
          <label>商品或用途<input v-model.trim="title" required class="input" /></label>
          <label>单价<input v-model="unit" class="input" inputmode="decimal" placeholder="可暂不填" /></label>
          <label
            >币种<select v-model="currency" class="input">
              <option v-for="v in ['CNY', 'USD', 'HKD', 'EUR']" :key="v">{{ v }}</option>
            </select></label
          >
        </template>
        <label
          >支付方式<select v-model="method" class="input">
            <option value="wechat">微信</option>
            <option value="alipay">支付宝</option>
            <option value="other">其他</option>
          </select></label
        >
      </template>
      <label v-if="['order', 'deliver', 'reserve'].includes(action)"
        >数量<input v-model.number="quantity" class="input" required type="number" min="1" :max="maximum"
      /></label>
      <template v-if="action === 'order'">
        <div class="col-span-2 text-xs leading-5 text-gray-500">
          <strong v-if="quote" class="block text-base text-primary-600"
            >预计合计 {{ money(estimate, currency) }}</strong
          >
          保存后在「我的采购」前往商家结算。以商家实际支付方式和最终金额为准。仅登记本地订单，不会扣款或自动登录。
        </div>
      </template>
      <template v-if="action === 'pay'">
        <label>商家订单号<input v-model.trim="merchantOrder" required class="input" /></label>
        <label>实际收款方<input v-model.trim="payee" required class="input" /></label>
        <label
          >付款方<select v-model="payer" class="input">
            <option value="personal">个人垫付</option>
            <option value="company">公司支付</option>
          </select></label
        >
        <label>经办人<input v-model.trim="operator" required class="input" /></label>
        <label class="col-span-2">项目<input v-model.trim="project" class="input" /></label>
      </template>
      <template v-if="action === 'pay' || action === 'refund'">
        <label
          >{{ action === 'pay' ? '付款' : '退款' }}交易号<input v-model.trim="transaction" required class="input"
        /></label>
        <label>交易时间<input v-model="at" required class="input" type="datetime-local" step="1" /></label>
      </template>
      <label v-if="['pay', 'refund', 'allocate', 'correct'].includes(action)"
        >{{ action === 'correct' ? '更正后实付' : action === 'pay' ? '实付' : action === 'refund' ? '本次退款' : '分摊至目标批次' }}（{{
          currency
        }}）<input v-model="amount" required class="input" inputmode="decimal"
      /></label>
      <label v-if="['pay', 'refund', 'voucher'].includes(action)"
        >凭证引用<input v-model.trim="voucher" class="input" placeholder="票据编号或归档位置"
      /></label>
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
      <label v-if="action === 'replace'" class="col-span-2"
        >补发账号邮箱或编号<input v-model.trim="label" class="input" required
      /></label>
      <label v-if="action === 'reserve'"
        >命名前缀<input v-model.trim="prefix" class="input" :placeholder="shop"
      /></label>
      <p v-if="action === 'reserve'" class="col-span-2 text-xs text-gray-500">
        预留库存并按商家、批次和序号生成建议名。随后可在授权任务中逐个确认身份。
      </p>
      <label v-if="action === 'bind' || action === 'consume' || action==='rebind'" class="col-span-2"
        >关联账号<select v-model="accountId" class="input" required>
          <option value="">选择已授权账号</option>
          <option v-for="a in books?.accounts.filter((a) => !a.removed_at)" :key="a.id" :value="a.id">
            #{{ a.id }} {{ a.name }}　{{ a.email }}
          </option>
        </select></label
      >
      <p v-if="action === 'consume'" class="col-span-2">仅登记已实际使用的 1 份接码权益，成本会计入所选账号。</p>
      <p v-if="action === 'claim'" class="col-span-2">
        将选中的 {{ edit.ids?.length }} 笔个人流水列入同一张报销单。到账需另行确认。
      </p>
      <p v-if="action === 'settle'" class="col-span-2">确认报销单 #{{ edit.cash?.claim_id }} 已实际到账？</p>
      <p v-if="action === 'upstream_removed'" class="col-span-2">
        已收到上游明确删除 {{ edit.owner?.name }} 的通知？401 或临时异常不足以确认删除。
      </p>
      <p v-if="action === 'cancel'" class="col-span-2">此操作只取消本地记录，商家端仍需单独处理。</p>
      <label v-if="action === 'pay' || action === 'refund'" class="col-span-2 flex items-center gap-2"
        ><input required type="checkbox" />已核对{{ names[order?.method || ''] }}账单、交易号和实际金额</label
      >
      <p v-if="problem" role="alert" class="col-span-2 text-rose-600">{{ problem }}</p>
      <div class="col-span-2 mt-2 flex justify-end gap-2">
        <button type="button" :disabled="saving" class="btn btn-secondary" @click="close">返回</button>
        <button class="btn btn-primary" :disabled="saving">
          {{ saving ? '保存中…' : action === 'order' ? '保存采购单' : names[action] }}
        </button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useStorage } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { bookAPI, minor, money, names, type Books, type Edit, type Product } from '@/api/purchaseBook'
const props = defineProps<{ edit: Edit; books?: Books }>()
const emit = defineEmits<{ close: []; saved: [id: number] }>()
const { action, quote, stock, job, cash, owner, ids } = props.edit
const order = props.edit.order ?? props.books?.orders.find((o) => o.id === stock?.order_id)
const offer = quote?.offer
const method = useStorage('lite.pay.method', 'wechat')
const operator = useStorage('lite.pay.operator', '')
const project = useStorage('lite.pay.project', '')
const payer = useStorage('lite.pay.payer', 'personal')
const shop = ref(order?.shop || offer?.sourceStoreName || offer?.sourceName || '')
const source = ref(offer?.sourceId || ''),
  title = ref(order?.title || offer?.sourceTitle || '')
const product = ref<Product>(
  order?.product ?? (quote?.product === 'openai-phone-verification' ? 'phone' : 'account')
)
const quantity = ref(quote?.quantity ?? (action === 'deliver' && order ? order.quantity - order.delivered : 1))
const maximum = computed(() =>
  action === 'deliver' && order
    ? order.quantity - order.delivered
    : action === 'reserve' && stock
      ? 1
      : (offer?.stockCount ?? 10000)
)
const currency = ref(order?.currency || offer?.currency || 'CNY')
const unit = ref(offer?.price?.toFixed(2) ?? '')
const estimate = computed(() =>
  order
    ? order.unit_price == null
      ? null
      : order.unit_price * order.quantity
    : offer?.price == null
      ? null
      : Math.round(offer.price * 100) * quantity.value
)
const merchantOrder = ref(''),
  payee = ref(shop.value),
  transaction = ref(''),
  amount = ref(''),
  voucher = ref(cash?.voucher || '')
const target = ref<number>(),
  prefix = ref(''),
  labels = ref(''),
  lifetime = ref('none'),
  expiry = ref(''),
  hours = ref(24),
  label = ref('')
const accountId = ref<number | ''>('')
const at = ref(new Date(Date.now() - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 19))
const problem = ref(''),
  saving = ref(false)
const request = crypto.randomUUID()
function close() {
  if (!saving.value) emit('close')
}
async function submit() {
  if (saving.value) return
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
    if (action === 'order')
      Object.assign(data, {
        source_id: source.value,
        offer_id: offer?.id,
        offset: quote?.offset,
        shop: shop.value,
        product: product.value,
        title: title.value,
        url: offer?.url,
        currency: currency.value,
        unit_price: unit.value ? minor(unit.value) : undefined,
        quantity: quantity.value,
        method: method.value
      })
    if (action === 'pay')
      Object.assign(data, {
        merchant_order: merchantOrder.value,
        payee: payee.value,
        operator_name: operator.value,
        payer: payer.value,
        project: project.value,
        currency: currency.value
      })
    if (['pay', 'refund'].includes(action))
      Object.assign(data, { transaction_no: transaction.value, at: new Date(at.value).toISOString() })
    if (['pay', 'refund', 'voucher'].includes(action)) data.voucher = voucher.value
    if (['pay', 'refund', 'allocate', 'correct'].includes(action)) data.amount = minor(amount.value)
    if(action==='correct')data.previous=cash?.amount
    if(action==='rebind')data.previous=stock?.account_id
    if (action === 'allocate') data.target = target.value
    if (action === 'replace') Object.assign(data, { target: stock?.id, label: label.value })
    if (action === 'reserve') Object.assign(data, { quantity: quantity.value, prefix: prefix.value })
    if (action === 'deliver')
      Object.assign(data, {
        quantity: quantity.value,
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
.book-form label:not(.flex) {
  display: grid;
  gap: 6px;
  font-size: 13px;
}
</style>
