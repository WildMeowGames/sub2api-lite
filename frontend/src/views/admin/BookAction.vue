<template>
  <BaseDialog :show="true" :title="pairedRefund ? '核对付款与退款' : names[action]" @close="close">
    <form class="book-form grid grid-cols-2 gap-4 text-sm" @submit.prevent="submit">
      <div v-if="order || quote || edit.stock" class="col-span-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
        <b>{{ shop }}</b> · {{ names[product] }} {{ order ? ' · 批次 #' + order.id : '' }}
        <p v-if="order || quote" class="mt-1 break-words text-xs text-gray-500">{{ title }}</p>
        <p v-if="order" class="mt-1">
          已交付 {{ order.delivered }}/{{ deliveryTarget(order) }}　{{
            order.net == null
              ? '报价合计 ' + money(estimate, currency)
              : '净支出 ' + money(order.net, currency)
          }}
        </p>
      </div>
      <template v-if="action === 'order'">
        <p v-if="edit.withOrder" class="col-span-2 rounded-lg bg-primary-50 px-3 py-2 text-xs dark:bg-primary-950/30">
          与 #{{ edit.withOrder.id }} {{ edit.withOrder.shop }} · {{ names[edit.withOrder.product] }} × {{ edit.withOrder.quantity }}
          一起查看。各笔独立付款和入库。
        </p>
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
          >{{ quote ? '支付偏好' : '支付方式' }}<select v-model="method" class="input">
            <option v-for="m in methods" :key="m" :value="m">{{ names[m] }}</option>
          </select></label
        >
      </template>
      <label v-if="['order', 'deliver', 'reserve'].includes(action)"
        >数量<input
          v-model.number="quantity"
          class="input"
          required
          type="number"
          :min="minimum"
          :max="maximum"
      /></label>
      <template v-if="action === 'order'">
        <div class="col-span-2 text-xs leading-5 text-gray-500">
          <strong v-if="quote" class="block text-base text-primary-600"
            >{{ wholePrice == null ? '按市场报价估算 ' : '商家应付合计 ' }}{{ money(wholePrice ?? estimate, currency) }}</strong
          >
          <p v-if="quote && total?.buyer_fee && total.fee">已含手续费 {{ total.fee }} 元，最终以付款回执为准。</p>
          <p v-else-if="quote && total?.buyer_fee === false">手续费由商家承担。</p>
          <p v-else-if="quote && total && wholePrice == null">整单金额 · {{ lookupLabel(total.progress) }}</p>
          <div v-if="quote" class="my-3 rounded-lg border border-gray-200 px-3 py-2 dark:border-dark-600">
            <div class="flex items-center gap-3">
              <b class="text-gray-800 dark:text-gray-100">商家核对</b>
              <span v-if="checking" class="text-primary-600 dark:text-primary-400">后台查询中，可关闭窗口</span>
              <time v-else-if="confirmed?.checked_at">{{ new Date(confirmed.checked_at).toLocaleTimeString() }}</time>
              <div class="ml-auto flex items-center gap-3">
                <a v-if="limits?.trace_id" :href="'/usage?view=activity&trace=' + limits.trace_id" target="_blank" rel="noopener" class="hover:underline">查看过程</a>
                <button v-if="!checking" type="button" class="text-primary-600 hover:underline disabled:text-gray-500 dark:text-primary-400"
                  :disabled="!!cooldown || saving" @click="retry">
                  {{ cooldown || (lookupFailed ? '重新查询' : '刷新') }}
                </button>
              </div>
            </div>
            <dl class="mt-2 grid grid-cols-3 gap-3" aria-live="polite">
              <div><dt>库存</dt><dd>{{ confirmed?.maximum != null ? confirmed.maximum + ' 份' : lookupLabel(limits?.stock) }}</dd></div>
              <div><dt>商家单价</dt><dd>{{ limits?.price?.state === 'ready' ? money(limits.unit_price, currency) : lookupLabel(limits?.price) }}</dd></div>
              <div><dt>支付方式</dt><dd>{{ limits?.payment?.state === 'ready' ? methods.map(m => names[m]).join('、') : lookupLabel(limits?.payment) }}</dd></div>
            </dl>
            <p v-if="!confirmed && limits?.checked_at" class="mt-2">
              上次核对 {{ new Date(limits.checked_at).toLocaleTimeString() }} · {{ money(limits.unit_price, currency) }} · 库存 {{ limits.maximum ?? '未公开' }}，仅供参考
            </p>
            <p v-if="connection" role="status" class="mt-2 text-amber-600">{{ connection }}</p>
            <p v-if="verificationRequired" role="status" class="mt-2 text-amber-700 dark:text-amber-400">
              商家要求本人验证，后台已停止重试。
              <a :href="offer?.url" class="font-medium underline" target="_blank" rel="noopener noreferrer">打开商品页核对</a>
            </p>
            <p v-else-if="lookupFailed && !connection" class="mt-2 text-amber-600">未确认的项目请在商家页核对。</p>
            <p v-if="wholePrice != null" class="mt-2">市场参考 {{ money(estimate, currency) }} · 按 {{ quantity }} 份和{{ names[method] }}向商家询价</p>
            <p v-if="adjustment" class="mt-2 text-amber-600">{{ adjustment }}</p>
            <label v-if="needsConfirmation && !quoteIssue" class="mt-2 flex items-center gap-2 text-gray-700 dark:text-gray-200">
              <input v-model="allowDraft" type="checkbox" />仅按市场报价保存采购计划，结算时再核对
            </label>
          </div>
          <p v-if="quoteIssue" class="text-amber-600">{{ quoteIssue }}</p>
          保存后在「我的采购」前往商家结算。仅登记本地订单，不会扣款或自动登录。
        </div>
      </template>
      <template v-if="action === 'pay'">
        <input v-if="currency === 'CNY'" aria-label="粘贴付款账单" readonly class="input col-span-2"
          placeholder="粘贴微信或支付宝单笔账单，核对交易号、实付和付款时间" @paste.prevent="pasteBill" />
        <p v-if="billHint" class="col-span-2 text-xs text-primary-600" role="status">{{ billHint }}</p>
        <label
          >商家订单号<input
            v-model.trim="merchantOrder"
            required
            class="input"
            :readonly="!!order?.merchant_order"
        /></label>
        <label>其中手续费（已含）<input v-model.trim="paidFee" class="input" inputmode="decimal"
          :readonly="receipt?.payment_fee != null" placeholder="未列明可留空" /></label>
        <p v-if="storedQuote?.total != null" class="col-span-2 text-xs text-gray-500">
          原计划报价 {{ money(storedQuote.total, currency) }}<span v-if="storedQuote.buyer_fee && storedQuote.fee != null">，含手续费 {{ storedQuote.fee }} 元</span>。请核对实际账单。
        </p>
        <p v-if="preflight" class="col-span-2 text-xs text-gray-500">
          结算前核对 {{ preflight.quantity }} 份 · {{ names[preflight.method] }} ·
          {{ preflight.total == null ? '金额待核对' : '商家报价 ' + money(preflight.total, currency) }}
        </p>
        <p v-if="receipt?.page_amount != null" class="col-span-2 text-xs text-gray-500">
          回执页面金额 {{ money(receipt.page_amount, currency) }}。请按账单确认实付，手续费已含在内。
        </p>
        <label>实际收款方<input v-model.trim="payee" required class="input" /></label>
        <label
          >成交数量<input v-model.number="quantity" type="number" min="1" max="10000" required class="input"
        /></label>
        <label
          >实际支付方式<select v-model="actualMethod" class="input">
            <option v-for="m in ['wechat', 'alipay', 'other']" :key="m" :value="m">{{ names[m] }}</option>
          </select></label
        >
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
          >{{ action === 'pay' ? '付款' : '退款' }}交易号<input
            v-model.trim="transaction"
            required
            class="input"
        /></label>
        <label>交易时间<input v-model="at" required class="input" type="datetime-local" step="1" /></label>
      </template>
      <label v-if="['pay', 'refund', 'allocate', 'correct'].includes(action)"
        >{{
          action === 'correct'
            ? '更正后实付'
            : action === 'pay'
              ? '实付'
              : action === 'refund'
                ? '本次退款'
                : '分摊至目标批次'
        }}（{{ currency }}）<input v-model="amount" required class="input" inputmode="decimal"
      /></label>
      <label v-if="['pay', 'refund', 'voucher'].includes(action)"
        >凭证引用<input v-model.trim="voucher" class="input" placeholder="票据编号或归档位置"
      /></label>
      <template v-if="pairedRefund">
        <div class="col-span-2 space-y-1 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">
          <strong>核对退款到账</strong>
          <p>上方填写原付款，下方填写一笔实际到账的退款。全额退款不会产生可用库存。部分退款后，剩余交付需单独核实。</p>
          <p v-if="refundBalance != null">这两笔的净支出 {{ money(refundBalance, currency) }}</p>
        </div>
        <label>退款交易号<input v-model.trim="refundTransaction" class="input" required maxlength="128" /></label>
        <label>退款金额（{{ currency }}）<input v-model.trim="refundAmount" class="input" required inputmode="decimal" /></label>
        <label>退款到账时间<input v-model="refundAt" type="datetime-local" :min="at" step="1" class="input" required /></label>
        <label>退款凭证引用<input v-model.trim="refundVoucher" class="input" /></label>
      </template>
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
      <p v-if="action === 'cancel'" class="col-span-2">此操作只取消本地记录，商家端仍需单独处理。</p>
      <template v-if="action === 'reset_checkout'">
        <p class="col-span-2">确认后可重新打开商家商品页。已有商家单号时，请返回保存原单回执。</p>
        <label class="col-span-2 flex items-center gap-2">
          <input v-model="checkedNoOrder" type="checkbox" required />已查商家订单和支付账单，确认未下单且未扣款
        </label>
      </template>
      <label v-if="changed" class="col-span-2 flex items-center gap-2 text-amber-600">
        <input
          required
          type="checkbox"
          v-model="acceptChanges"
        />成交数量、支付方式或金额与原计划或结算前记录不同，已核实差异
      </label>
      <label
        v-if="action === 'pay' && product !== 'fee' && receipt?.payment_state === 'paid' && receipt.delivered"
        class="col-span-2 flex items-center gap-2"
      >
        <input type="checkbox" v-model="confirmDelivery" />
        <span v-if="check?.state === 'waiting'">回执已确认收货，</span>已收到
        {{ receipt.delivered }} 份，同时入库。需逐份标注或设置有效期时，稍后单独确认交付。
      </label>
      <label v-if="action === 'pay' || action === 'refund'" class="col-span-2 flex items-center gap-2"
        ><input v-model="checkedBill" required type="checkbox" />已核对{{ names[actualMethod] }}{{ pairedRefund ? '原付款和退款到账两笔记录' : '账单、交易号和实际金额' }}</label
      >
      <p v-if="problem" role="alert" class="col-span-2 text-rose-600">{{ problem }}
        <a :href="'/usage?view=activity&trace=' + request" class="ml-2 underline" target="_blank" rel="noopener">查看操作日志</a>
      </p>
      <div class="col-span-2 mt-2 flex justify-end gap-2">
        <button type="button" :disabled="saving" class="btn btn-secondary" @click="close">返回</button>
        <button class="btn btn-primary order-last" :disabled="saving || draftBlocked || !!quoteIssue || unchangedReview || !sameClaimOwner">
          {{ saving ? '保存中…' : pairedRefund ? '登记付款与退款' : action === 'order' ? '保存采购单' : action === 'settle' ? claimAction(claimItems) : names[action] }}
        </button>
        <button v-if="action === 'order' && product !== 'fee' && !edit.withOrder" type="submit" value="add"
          class="btn btn-secondary" :disabled="saving || draftBlocked || !!quoteIssue">
          保存并选{{ product === 'account' ? '接码' : '账号' }}
        </button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useMerchantLookup, lookupLabel } from './useMerchantLookup'
import { useStorage } from '@vueuse/core'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { localTime, readReceipt, ReceiptError } from './receipt'
import { observeClient } from '@/api/clientObservations'
import { deliveryTarget, latestReview, purchaseSet } from './checkout'
import { bookAPI, cashNet, claimAction, minor, money, names, paymentFee, phoneDelivery, phoneReason, type Books, type Edit, type Product } from '@/api/purchaseBook'
const props = defineProps<{ edit: Edit; books?: Books }>()
const emit = defineEmits<{ close: []; saved: [id: number, next?: 'account' | 'phone'] }>()
const { action, quote, stock, job, cash, owner, ids } = props.edit
const claimItems = (action === 'claim' || action === 'settle') ? props.books?.cash.filter(c =>
  action === 'claim' ? ids?.includes(c.id) : c.claim_id === cash?.claim_id) ?? [] : []
const sameClaimOwner = new Set(claimItems.map(c => JSON.stringify([c.operator_name, c.currency]))).size <= 1
const claimAmount = (cashNet(claimItems) < 0 ? '应冲减 ' : '应报销 ') +
  money(Math.abs(cashNet(claimItems)), claimItems[0]?.currency ?? 'CNY')
const memberCount = props.edit.withOrder && props.books ? purchaseSet(props.books, props.edit.withOrder.id).orders.length : undefined
const order = props.edit.order ?? props.books?.orders.find((o) => o.id === stock?.order_id)
const cancelledDelivery = ref(order?.cancelled_delivery ?? 0)
const checkedDelivery = ref(false)
watch(cancelledDelivery, () => { checkedDelivery.value = false }, { flush: 'sync' })
const receipt = props.books?.receipts?.find((r) => r.order_id === order?.id)
const pairedRefund = action === 'pay' && receipt?.payment_state === 'refunded'
const refundTransaction = ref(''), refundAmount = ref(''), refundAt = ref(''), refundVoucher = ref('')
const phone = ref<number | ''>('')
const lastReview = props.books?.phone_reviews?.find(r => r.hold_id === props.edit.hold?.id)
const serviceRef = ref(lastReview?.service_ref || '')
const observedAt = ref('')
const reviewReason = ref(action === 'review_phone' ? 'manual_review' : lastReview?.reason ?? 'manual_review')
const deliveryResult = ref(lastReview?.delivery ?? 'unknown')
const unchangedReview = computed(() => action === 'review_phone' && deliveryResult.value === lastReview?.delivery &&
  serviceRef.value === (lastReview?.service_ref || '') && reviewReason.value === lastReview?.reason)
const acceptChanges = ref(false)
const checkedNoOrder = ref(false)
const checkout = order ? props.books?.checkouts?.[order.id] : undefined
const preflight = order ? latestReview(props.books, order.id) : undefined
const check = receipt ? props.books?.delivery_checks?.[receipt.id] : undefined
const confirmDelivery = ref(check?.state === 'waiting')
const actualMethod = ref((action === 'pay' && (receipt?.method || preflight?.method)) || order?.method || 'other')
const offer = quote?.offer
const preferredMethod = useStorage('lite.pay.method', 'wechat')
const method = ref(preferredMethod.value)
const quantity = ref(
  quote?.quantity ??
    (action === 'deliver' && order
      ? Math.max(0, Math.min(receipt?.delivered ?? order.quantity, deliveryTarget(order)) - order.delivered)
      : action === 'pay'
        ? (receipt?.quantity ?? preflight?.quantity ?? order?.quantity ?? 1)
        : 1)
)
const { limits, confirmed, checking, connection, cooldown, retry, total } = useMerchantLookup(offer?.url, method, quantity)
const storedQuote = order ? props.books?.quotes?.[order.id] : undefined
const paidFee = ref(receipt?.payment_fee != null ? String(receipt.payment_fee) : '')
const wholePrice = computed(() => total.value?.progress.state === 'ready' ? total.value.total : undefined)
const methods = computed(() =>
  limits.value?.payment?.state === 'ready' && limits.value.methods?.length
    ? limits.value.methods : ['wechat', 'alipay', 'other']
)
watch(methods, (items) => {
  if (!items.includes(method.value)) method.value = items[0]
})
const allowDraft = ref(false)
const lookupFailed = computed(() =>
  !!connection.value || limits.value?.stock?.state === 'failed' || limits.value?.payment?.state === 'failed' || total.value?.progress.state === 'failed'
)
const verificationRequired = computed(() =>
  [limits.value?.stock, limits.value?.payment, total.value?.progress].some(
    step => step?.reason === 'verification_required'
  )
)
const needsConfirmation = computed(() => !!offer && (checking.value || lookupFailed.value || wholePrice.value == null))
const draftBlocked = computed(() => needsConfirmation.value && !allowDraft.value)
watch([method, quantity, lookupFailed], () => { allowDraft.value = false })
const operator = useStorage('lite.pay.operator', '')
const project = useStorage('lite.pay.project', '')
const payer = useStorage('lite.pay.payer', 'personal')
const shop = ref(order?.shop || offer?.sourceStoreName || offer?.sourceName || '')
const source = ref(offer?.sourceId || ''),
  title = ref(order?.title || offer?.sourceTitle || '')
const product = ref<Product>(
  order?.product ?? (quote?.product === 'openai-phone-verification' ? 'phone' : 'account')
)
const minimum = computed(() => Math.max(1, offer?.minOrderQuantity ?? 1, confirmed.value?.minimum ?? 1))
const maximum = computed(() =>
  action === 'deliver' && order
    ? deliveryTarget(order) - order.delivered
    : action === 'reserve' && stock
      ? 1
      : Math.min(offer?.stockCount ?? 10000, confirmed.value?.maximum ?? 10000)
)
const quoteIssue = computed(() => {
  if (!offer) return ''
  if (maximum.value < minimum.value) return '商家可购数量不足，请重新选择。'
  return ''
})
const adjustment = ref('')
watch([minimum, maximum], ([min, max]) => {
  if (!offer || max < min) return
  const next = Math.max(min, Math.min(max, quantity.value))
  if (next === quantity.value) return
  adjustment.value = '商家可购范围已更新，数量从 ' + quantity.value + ' 调整为 ' + next + ' 份。'
  quantity.value = next
  allowDraft.value = false
})
const currency = ref(order?.currency || offer?.currency || 'CNY')
const unit = ref(offer?.price?.toFixed(2) ?? '')
const estimate = computed(() =>
  order
    ? storedQuote?.total ?? (order.unit_price == null ? null : order.unit_price * order.quantity)
    : offer?.price == null
      ? null
      : Math.round(offer.price * 100) * quantity.value
)
const merchantOrder = ref(order?.merchant_order || ''),
  payee = ref(shop.value),
  transaction = ref(action === 'pay' ? receipt?.transaction_no || '' : ''),
  amount = ref(action === 'pay' && receipt?.amount != null ? (receipt.amount / 100).toFixed(2) : ''),
  voucher = ref(cash?.voucher || '')
const target = ref<number>(),
  prefix = ref(''),
  labels = ref(''),
  lifetime = ref('none'),
  expiry = ref(''),
  hours = ref(24),
  label = ref('')
const accountId = ref<number | ''>('')
const at = ref(pairedRefund && !receipt?.paid_at ? '' : localTime(action === 'pay' ? receipt?.paid_at : undefined))
const refundBalance = computed(() => {
  if (!pairedRefund || !amount.value || !refundAmount.value) return null
  try { return minor(amount.value) - minor(refundAmount.value) } catch { return null }
})
const changed = computed(
  () =>
    action === 'pay' &&
    order &&
    (quantity.value !== order.quantity ||
      actualMethod.value !== order.method ||
      (preflight && (quantity.value !== preflight.quantity || actualMethod.value !== preflight.method ||
        (preflight.total != null && !!amount.value && Math.round(Number(amount.value) * 100) !== preflight.total))) ||
      (estimate.value != null && !!amount.value && Math.round(Number(amount.value) * 100) !== estimate.value))
)
const problem = ref(''),
  saving = ref(false)
const request = crypto.randomUUID()
const billHint = ref('')
const checkedBill = ref(false)
watch([refundTransaction, refundAmount, refundAt, refundVoucher], () => { checkedBill.value = false }, { flush: 'sync' })
watch([amount, merchantOrder, payee, transaction, at, actualMethod, quantity, paidFee, payer], () => {
  checkedBill.value = false
  acceptChanges.value = false
  billHint.value = ''
}, { flush: 'sync' })
function pasteBill(event: ClipboardEvent) {
  if (!order || saving.value) return
  checkedBill.value = acceptChanges.value = false
  billHint.value = problem.value = ''
  const text = event.clipboardData?.getData('text/plain') || ''
  const recognized = new Set<string>()
  let reason = 'parsed'
  try {
    const fields = readReceipt(text, recognized)
    if (fields.payment_state && fields.payment_state !== 'paid') {
      throw new ReceiptError('bill_unpaid', '账单没有显示付款成功，请先查原单。')
    }
    if (!fields.transaction_no || !fields.amount) {
      throw new ReceiptError('bill_incomplete', '未同时识别到交易号和实付金额，请核对后手动填写。')
    }
    if (fields.merchant_order && merchantOrder.value && fields.merchant_order !== merchantOrder.value) {
      throw new ReceiptError('receipt_wrong_order', '商家订单号与原单不符，未填入。')
    }
    if ((receipt?.transaction_no && fields.transaction_no !== receipt.transaction_no) ||
        (transaction.value && fields.transaction_no !== transaction.value)) {
      throw new ReceiptError('receipt_wrong_transaction', '付款交易号不一致，未填入。')
    }
    if ((receipt?.amount != null && minor(fields.amount) !== receipt.amount) ||
        (fields.method && receipt?.method && fields.method !== receipt.method)) {
      throw new ReceiptError('bill_conflict', '实付或支付方式与回执不符，请先核对原单。')
    }
    // A wallet record never supplies the store's order ID or delivered count.
    transaction.value = fields.transaction_no
    amount.value = fields.amount
    if (fields.method) actualMethod.value = fields.method
    if (fields.paid_at) at.value = fields.paid_at
    billHint.value = '已填入交易号和实付。' + (fields.paid_at ? '已识别付款时间。' : '请手动核对付款时间。') +
      (receipt?.transaction_no ? '交易号与回执一致。' : '请确认账单属于当前采购单。')
  } catch (e) {
    reason = e instanceof ReceiptError ? e.reason : 'receipt_invalid'
    problem.value = (e as Error).message
  } finally {
    observeClient({ trace: request, action: 'bill_parse', order: order.id, reason, version: 1,
      lines: text.slice(0, 32000).split(/\r\n?|\n/).length, fields: [...recognized] })
  }
}
function close() {
  if (!saving.value) emit('close')
}
async function submit(event: SubmitEvent) {
  if (saving.value || draftBlocked.value || quoteIssue.value || unchangedReview.value || !sameClaimOwner) return
  const add = (event.submitter as HTMLButtonElement | null)?.value === 'add'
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
        with_order: props.edit.withOrder?.id,
        expected_members: memberCount,
        offer_id: offer?.id,
        lookup_trace: limits.value?.trace_id,
        expected_total: wholePrice.value,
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
        receipt_id: receipt?.id,
        quantity: quantity.value,
        method: actualMethod.value,
        accept_changes: acceptChanges.value,
        confirm_delivery: confirmDelivery.value,
        expected_check: check?.revision ?? null,
        merchant_order: merchantOrder.value,
        payee: payee.value,
        operator_name: operator.value,
        payer: payer.value,
        project: project.value,
        currency: currency.value
      })
    if (action === 'reset_checkout') Object.assign(data, {
      previous_checkout: checkout?.id, checked_no_order: checkedNoOrder.value
    })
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
    if (['pay', 'refund'].includes(action))
      Object.assign(data, { transaction_no: transaction.value, at: new Date(at.value).toISOString() })
    if (['pay', 'refund', 'voucher'].includes(action)) data.voucher = voucher.value
    if (['pay', 'refund', 'allocate', 'correct'].includes(action)) data.amount = minor(amount.value)
    if (action === 'pay') data.payment_fee = paymentFee(paidFee.value, data.amount as number)
    if (pairedRefund) {
      if (!checkedBill.value || !refundTransaction.value || refundTransaction.value === transaction.value ||
        refundBalance.value == null || refundBalance.value < 0 || minor(refundAmount.value) <= 0 ||
        !refundAt.value || Date.parse(refundAt.value) < Date.parse(at.value))
        throw new Error('请核对两笔交易号、金额和到账时间，退款不能超过原付款。')
      data.confirm_delivery = false
      data.refund = { confirmed: true, transaction_no: refundTransaction.value, amount: minor(refundAmount.value),
        at: new Date(refundAt.value).toISOString(), voucher: refundVoucher.value }
    }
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
    if (action === 'order') preferredMethod.value = method.value
    if (add && action === 'order') emit('saved', id, product.value === 'account' ? 'phone' : 'account')
    else emit('saved', id)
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
