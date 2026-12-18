<template>
  <section class="books space-y-4 text-sm text-gray-700 dark:text-gray-200">
    <div class="flex flex-wrap items-center gap-3">
      <input v-model.trim="search" class="input !w-64" placeholder="商家、订单号或账号" type="search" />
      <select v-if="filters.length" v-model="status" class="input !w-auto">
        <option value="">全部状态</option>
        <option v-for="f in filters" :key="f" :value="f">
          {{ f === 'pending' && section === 'stock' ? '待交付' : names[f] }}
        </option>
      </select>
      <template v-if="section === 'cash'">
        <input v-model="month" type="month" aria-label="交易月份" class="input !w-auto" />
        <input v-model.trim="project" class="input !w-32" placeholder="项目" />
        <select v-model="payer" class="input !w-auto">
          <option value="">全部付款方</option>
          <option value="company">公司支付</option>
          <option value="personal">个人垫付</option>
        </select>
        <select v-model="expense" class="input !w-auto" aria-label="报销状态">
          <option value="">全部报销状态</option>
          <option v-for="s in ['待补凭证','待报销','待冲减','已列单','已报销','已冲减','公司支付']" :key="s">{{ s }}</option>
        </select>
      </template>
      <select v-if="section === 'stock'" v-model="kind" class="input !w-auto">
        <option value="">全部库存</option>
        <option value="account">账号</option>
        <option value="phone">接码权益</option>
      </select>
      <button v-if="filterOrder || merchant || setId" class="btn btn-secondary" @click="go(section)">
        清除{{ setId ? '同次采购 #' + setId : filterOrder ? '批次 #' + filterOrder : '商家' }}筛选 ×
      </button>
      <button class="btn btn-secondary ml-auto" :disabled="busy" @click="load()">刷新</button>
      <button v-if="section === 'orders'" class="btn btn-primary" @click="edit = { action: 'order' }">
        登记采购
      </button>
    </div>
    <p v-if="error" role="alert" class="text-rose-600">{{ error }}</p>
    <p v-if="!books && !error">读取中…</p>
    <template v-if="books">
      <div v-if="setId && setOrders.length" class="card flex flex-wrap items-center gap-x-5 gap-y-2 px-4 py-3 text-xs">
        <b>同次采购 #{{ setId }} · {{ setOrders.length }} 笔</b>
        <span v-for="row in progress" :key="row.product">
          {{ names[row.product] }} {{ row.planned }} 份 · 已付 {{ row.paid }} · 已入库 {{ row.delivered }}
          <template v-if="row.returned"> · 未发货已退 {{ row.returned }}</template>
        </span>
        <nav class="ml-auto flex gap-3">
          <button v-if="section !== 'orders'" @click="showSet('orders', setId)">看订单</button>
          <button v-if="section !== 'stock'" @click="showSet('stock', setId)">看库存</button>
          <button v-if="section !== 'cash'" @click="showSet('cash', setId)">查同次流水</button>
        </nav>
      </div>
      <template v-if="section === 'orders'">
        <div class="grid grid-cols-5 gap-3">
          <button
            v-for="s in ['pending', 'review', 'paid', 'partial', 'delivered']"
            :key="s"
            class="card p-4 text-left"
            @click="status = status === s ? '' : s"
          >
            <span class="text-xs text-gray-500">{{ s === 'delivered' ? '交付完成' : names[s] }}</span
            ><b class="ml-3 text-xl">{{ matchingOrders.filter((o) => inPhase(o, s)).length }}</b>
          </button>
        </div>
        <div class="flex flex-wrap gap-x-6 gap-y-2 text-xs text-gray-500">
          <span v-for="r in toPay" :key="r.method + r.currency">
            {{ names[r.method] }} · {{ r.currency }} 待付 {{ r.count }} 笔
            <b v-if="r.quoted"> · {{ r.quoted }} 笔原计划报价合计 {{ money(r.total, r.currency) }}</b>
            <span v-if="r.count > r.quoted"> · {{ r.count - r.quoted }} 笔未询到整单价</span>
          </span>
          <span>逐笔在商家页面扫码。待核对的订单请先查原单，避免重复付款。</span>
        </div>
        <article v-for="o in orders" :key="o.id" class="card space-y-3 p-4">
          <header class="flex items-center gap-3">
            <a :href="'/usage?view=activity&order=' + o.id" target="_blank" rel="noopener" class="text-xs text-gray-500 hover:text-primary-600 hover:underline">#{{ o.id }} · 操作日志</a
            ><b>{{ o.shop }}</b
            ><span class="badge">{{ names[o.product] }} × {{ o.quantity }}</span
            ><span>{{ names[o.method] }}</span
            ><button v-if="!setId && books.purchase_sets?.[o.id]" class="text-xs"
              @click="showSet('orders', books.purchase_sets[o.id])">同次采购 #{{ books.purchase_sets[o.id] }}</button
            ><button v-if="o.product !== 'fee' && !['cancelled','refunded'].includes(o.status)" class="text-xs"
              @click="addOther(o.id, o.product === 'account' ? 'phone' : 'account')">
              ＋ 同次选{{ o.product === 'account' ? '接码' : '账号' }}</button
            ><span class="ml-auto text-xs text-gray-500">{{ dateTime(o.paid_at || o.created_at) }}</span
            ><b class="text-primary-600">{{ state(o) ? cashierLabels[state(o)!] : names[phase(o)] }}</b>
          </header>
          <p class="break-words text-gray-500">
            {{ o.title }} <span v-if="o.merchant_order"> · 商家单号 {{ o.merchant_order }}</span>
          </p>
          <div v-if="state(o)" class="flex flex-wrap items-center gap-4 rounded-lg bg-gray-50 px-3 py-2.5 text-sm dark:bg-dark-800" aria-live="polite">
            <b v-if="books.quotes?.[o.id]?.total != null">整单应付 {{ money(books.quotes[o.id].total, o.currency) }}</b>
            <span v-if="books.quotes?.[o.id]?.buyer_fee && books.quotes[o.id].fee != null" class="text-xs text-gray-500">
              已含手续费 {{ books.quotes[o.id].fee }} 元
            </span>
            <span v-if="state(o) === 'pending'" class="text-xs text-gray-500">付款后自动同步结果</span>
            <span v-if="state(o) === 'browser'" class="text-xs text-gray-500">请保留付款结果页。若回执未同步，可在本单补录。</span>
            <div class="ml-auto flex items-center gap-3">
              <a v-if="state(o) === 'browser' && !o.merchant_order && shopURL(o.url)" :href="o.url" class="text-primary-600"
                target="_blank" rel="noopener noreferrer">查看商品</a>
              <button v-if="o.merchant_order && ['pending','manual','received','syncing'].includes(state(o)!)"
                :disabled="opening.has(o.id)" @click="paymentAction(o.id, false)">同步结果</button>
              <button v-if="books.cashiers?.[o.id] && ['pending','manual'].includes(state(o)!)"
                class="btn btn-primary btn-sm" :disabled="opening.has(o.id)" @click="paymentAction(o.id, true)">重新打开付款页</button>
              <a v-if="merchantResult(o, state(o))" :href="merchantResult(o, state(o))" class="btn btn-secondary btn-sm"
                target="_blank" rel="noopener noreferrer">查看商家结果</a>
            </div>
          </div>
          <p v-if="!state(o) && books.checkouts?.[o.id]?.state === 'unconfirmed'" class="text-xs text-amber-700 dark:text-amber-400">
            {{ dateTime(books.checkouts[o.id].started_at) }} 发起结算，尚未确认是否生成商家订单。请核对商家订单和支付账单，拿到单号后保存回执。
          </p>
          <p v-if="needsRefund(o)" class="text-xs text-amber-700 dark:text-amber-400">
            回执显示已退款。{{ o.paid_at ? '原付款已入账，请核对退款到账记录。' : '请先核对原付款和实际退款，两笔流水会一起保存。' }}
          </p>
          <p v-if="reviews[o.id]" class="text-xs text-gray-500">
            结算前核对 · {{ reviews[o.id].quantity }} 份 · {{ names[reviews[o.id].method] }} ·
            {{ reviews[o.id].total == null ? '在商家页核对金额' : '整单报价 ' + money(reviews[o.id].total, o.currency) }}
            <span v-if="reviews[o.id].buyer_fee && reviews[o.id].fee != null">（含手续费 {{ reviews[o.id].fee }} 元）</span>
            <span v-if="reviews[o.id].changed" class="ml-2 text-amber-700 dark:text-amber-400">已确认与原计划的差异</span>
            <a v-if="reviews[o.id].lookup_trace" class="ml-3 text-primary-600" :href="'/usage?view=activity&trace=' + reviews[o.id].lookup_trace"
              target="_blank" rel="noopener">{{ dateTime(reviews[o.id].checked_at) }} · 查看询价</a>
          </p>
          <div
            v-if="receipts(o.id).length"
            class="flex flex-wrap items-center gap-3 rounded-lg bg-gray-50 px-3 py-2 text-xs dark:bg-dark-800"
          >
            <template v-for="r in receipts(o.id).slice(0, 1)" :key="r.id">
              <b>商家回执 · {{ paymentLabels[r.payment_state] }}</b>
              <span v-if="r.method">{{ names[r.method] }}</span>
              <span v-if="r.page_amount != null">页面金额 {{ money(r.page_amount, r.currency) }}</span>
              <span v-if="r.amount != null">实付 {{ money(r.amount, r.currency) }}</span>
              <span v-if="r.payment_fee != null">含手续费 {{ r.payment_fee }} {{ r.currency }}</span>
              <span v-if="r.transaction_no">交易号 {{ r.transaction_no }}</span>
              <span v-if="r.delivered != null">交付 {{ r.delivered }}/{{ r.quantity ?? o.quantity }}</span>
              <b v-if="books.delivery_checks?.[r.id]" class="text-primary-600">{{ deliveryLabel(books.delivery_checks[r.id]) }}</b>
              <span class="ml-auto text-gray-500">{{ dateTime(r.recorded_at) }} 保存</span>
            </template>
          </div>
          <p v-if="books.checkout_changes[o.id]" class="text-xs text-gray-500">
            原计划 {{ books.checkout_changes[o.id].quoted_quantity }} 份 ·
            {{ names[books.checkout_changes[o.id].preferred_method] }}
          </p>
          <div class="flex flex-wrap items-center gap-4">
            <span>{{ o.platform === 'manual' ? '报价' : '市场报价' }} {{ money(o.unit_price, o.currency) }} / 份</span>
            <span v-if="books.quotes?.[o.id]?.store_price != null">商家单价 {{ money(books.quotes[o.id].store_price, o.currency) }}</span>
            <span v-if="!state(o) && books.quotes?.[o.id]?.total != null">原整单报价 {{ money(books.quotes[o.id].total, o.currency) }}
              <span v-if="books.quotes[o.id].buyer_fee && books.quotes[o.id].fee != null" class="text-xs text-gray-500">（含手续费 {{ books.quotes[o.id].fee }} 元）</span>
            </span>
            <span>实付 {{ money(o.paid, o.currency) }}</span
            ><span v-if="o.refunded">已退 {{ money(o.refunded, o.currency) }}</span>
            <button v-if="o.product !== 'fee' && o.paid_at" @click="go('stock', o.id)">
              入库 {{ o.delivered }}/{{ deliveryTarget(o) }} · 使用 {{ o.used }}
              <template v-if="o.cancelled_delivery"> · 未发货已退 {{ o.cancelled_delivery }} 份</template>
            </button>
            <div class="ml-auto flex items-center gap-3">
              <a
                v-if="!merchantResult(o, state(o)) && !automatic(o) && (o.merchant_order || books.checkouts?.[o.id]?.state === 'unconfirmed') && ['16688', 'wzyp'].includes(o.platform)"
                :href="o.platform === '16688' ? 'https://www.16688.com.cn/order' : 'https://wzyp.cn/order'"
                target="_blank"
                rel="noopener noreferrer"
                @click="o.merchant_order && copyOrder(o.merchant_order)"
                >{{ o.merchant_order ? '复制单号查原单' : '前往商家查单' }}</a
              >
              <a v-if="!state(o) && merchantResult(o)" :href="merchantResult(o)" target="_blank" rel="noopener noreferrer">查看商家结果</a>
              <button v-if="o.status !== 'cancelled' && !automatic(o)" @click="edit = { action: 'receipt', order: o }">
                {{ receipts(o.id).length ? '查看回执' : '保存回执' }}
              </button>
              <template v-if="o.status === 'pending' && !automatic(o)">
                <button
                  v-if="!['paid','refunded'].includes(receipts(o.id)[0]?.payment_state) && books.checkouts?.[o.id]?.state !== 'unconfirmed'"
                  @click="edit = { action: 'cancel', order: o }"
                >
                  取消
                </button>
                <button v-if="books.checkouts?.[o.id]?.state === 'unconfirmed'"
                  @click="edit = { action: 'reset_checkout', order: o }">确认未下单</button>
                <button
                  v-else-if="!o.merchant_order && shopURL(o.url)"
                  class="btn btn-secondary btn-sm"
                  :disabled="opening.has(o.id) || busy"
                  @click="reviewOrder = o"
                  >{{ opening.has(o.id) ? '保存进度中…' : '核对并前往商家' }}</button
                >
                <button
                  v-if="receipts(o.id)[0]?.payment_state !== 'closed'"
                  class="btn btn-primary btn-sm"
                  @click="edit = { action: 'pay', order: o }"
                >
                  {{ needsRefund(o) ? '核对付款与退款' : '核对付款' }}
                </button>
              </template>
              <template v-else-if="o.paid_at">
                <button @click="go('cash', o.id)">查流水</button>
                <button v-if="o.net" @click="edit = { action: 'refund', order: o }">{{ needsRefund(o) ? '核对退款' : '登记退款' }}</button>
                <button v-if="o.product !== 'fee' && o.net && o.delivered < o.quantity && orderCredits.has(o.id)"
                  @click="edit = { action: 'review_delivery', order: o }">核对未发货退款</button>
                <button v-if="o.product === 'fee' && o.net" @click="edit = { action: 'allocate', order: o }">
                  分摊费用
                </button>
                <button
                  v-if="o.product === 'account' && ready(o.id)"
                  @click="edit = { action: 'reserve', order: o }"
                >
                  发起授权（{{ ready(o.id) }}）
                </button>
                <button
                  v-if="['paid', 'partial'].includes(o.status)"
                  class="btn btn-primary btn-sm"
                  @click="edit = { action: 'deliver', order: o }"
                >
                  确认交付
                </button>
              </template>
            </div>
          </div>
          <p v-if="o.cancelled_delivery && o.net && orderResidual(o)" class="text-xs text-gray-500">
            这笔订单还有 {{ money(orderResidual(o), o.currency) }} 净支出未分摊到库存，保留在原订单。
          </p>
          <div v-if="o.product === 'fee' && o.paid_at" class="flex flex-wrap items-center gap-3 text-xs">
            <span>待分摊 {{ money(unallocated(o), o.currency) }}</span>
            <button
              v-for="f in books.allocations.filter((f) => f.payment_id === o.payment_id)"
              :key="f.target_order"
              @click="go('orders', f.target_order)"
            >
              批次 #{{ f.target_order }} · {{ money(f.amount, o.currency) }}
            </button>
          </div>
          <div v-if="costShares.has(o.id)" class="flex flex-wrap items-center gap-3 text-xs">
            <span>分摊至本批</span>
            <button v-for="f in costShares.get(o.id)" :key="f.payment_id"
              @click="go('cash', cashById.get(f.payment_id)?.order_id)">
              原付款 #{{ f.payment_id }} · {{ money(f.amount, o.currency) }}
            </button>
          </div>
        </article>
      </template>
      <template v-else-if="section === 'cash'">
        <div class="flex flex-wrap items-center gap-3">
          <button class="btn btn-secondary" :disabled="!cash.length" @click="exportCSV(cash)">
            导出流水
          </button>
          <button class="btn btn-secondary" :disabled="!cash.some((c) => c.files.length)" @click="pack(cash)">
            下载凭证包
          </button>
          <button
            class="btn btn-primary"
            :disabled="!chosen.length"
            @click="edit = { action: 'claim', ids: chosen }"
          >
            生成报销单（{{ chosen.length }}）
          </button>
        </div>
        <div v-for="s in totals" :key="s.currency" class="card flex flex-wrap items-center gap-6 px-4 py-3">
          <b>{{ s.currency }} 净支出 {{ money(s.net, s.currency) }}</b
          ><span>付款 {{ money(s.paid, s.currency) }}</span
          ><span>退款 {{ money(s.refunded, s.currency) }}</span>
          <span>公司 {{ money(s.company, s.currency) }}</span
          ><span>垫付净额 {{ money(s.personal, s.currency) }}</span>
        </div>
        <div class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th>列单</th>
                <th>交易时间 / 编号</th>
                <th>商家 / 单号</th>
                <th>收款方</th>
                <th>金额</th>
                <th>付款方 / 经办</th>
                <th>项目</th>
                <th>凭证</th>
                <th>报销</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in cash" :key="c.id">
                <td>
                  <input
                    v-if="eligible(c)"
                    v-model="selected"
                    type="checkbox"
                    :value="c.id"
                    :aria-label="'选择流水 ' + c.id"
                  />
                </td>
                <td>
                  {{ dateTime(c.occurred_at) }} · #{{ c.id }}<small>{{ c.transaction_no }}</small>
                </td>
                <td>
                  <button @click="go('orders', c.order_id)">{{ c.shop }} #{{ c.order_id }}</button
                  ><small>{{ c.merchant_order }}</small>
                </td>
                <td>{{ c.payee }}</td>
                <td :class="c.refund_of ? 'text-emerald-600' : ''">
                  <button
                    v-if="!c.refund_of && !c.claim_id && !refunds.has(c.id)"
                    class="block text-xs"
                    @click="
                      edit = {
                        action: 'correct',
                        cash: c,
                        order: books.orders.find((o) => o.id === c.order_id)
                      }
                    "
                  >
                    更正
                  </button>
                  {{ c.refund_of ? '退回 ' : '' }}{{ money(c.amount, c.currency)
                  }}<small v-if="c.payment_fee != null">含手续费 {{ c.payment_fee }} {{ c.currency }}</small>
                  <a v-if="c.refund_hold_id && holdById.get(c.refund_hold_id)" class="mt-1 block text-xs text-primary-600"
                    :href="'/usage?view=activity&job=' + holdById.get(c.refund_hold_id)?.job_id" target="_blank" rel="noopener">
                    接码权益 #{{ holdById.get(c.refund_hold_id)?.unit_id }} · 任务 #{{ holdById.get(c.refund_hold_id)?.job_id }}
                  </a>
                  <button v-if="c.refund_of" class="mt-1 block text-xs" @click="showCashOrder(c.order_id)">
                    原付款 #{{ c.refund_of }} · {{ dateTime(cashById.get(c.refund_of)?.occurred_at).slice(0,10) }}
                    <template v-if="cashById.get(c.refund_of)?.claim_id"> · 原报销单 #{{ cashById.get(c.refund_of)?.claim_id }}</template>
                  </button>
                  <button v-else-if="refunds.has(c.id)" class="mt-1 block text-xs" @click="showCashOrder(c.order_id)">
                    查看 {{ refunds.get(c.id)?.length }} 笔退款
                  </button>
                </td>
                <td>
                  {{ names[c.payer] }}<small>{{ c.operator_name }}</small>
                </td>
                <td>{{ c.project || '—' }}</td>
                <td>
                  <button @click="edit = { action: 'voucher', cash: c }">{{ c.voucher || '填引用' }}</button>
                  <label class="block cursor-pointer text-primary-600"
                    >上传附件（{{ c.files.length }}）<input
                      type="file"
                      accept="image/jpeg,image/png,application/pdf"
                      class="hidden"
                      @change="upload(c, $event)"
                  /></label>
                </td>
                <td v-if="c.payer === 'company'">公司支付</td>
                <td v-else-if="c.claim_id">
                  <button @click="exportCSV(claimRows(c), c.claim_id)">导出 #{{ c.claim_id }}</button>
                  <small v-if="c.settled_at">{{ expenseState(c) }} {{ dateTime(c.settled_at) }}</small
                  ><button v-else class="block" @click="edit = { action: 'settle', cash: c }">
                    {{ claimAction(claimRows(c)) }}
                  </button>
                </td>
                <td v-else>{{ expenseState(c) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <template v-else-if="section === 'stock'">
        <div class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th>库存 / 批次</th>
                <th>商家</th>
                <th>类别 / 标识</th>
                <th>状态</th>
                <th>交付 / 到期</th>
                <th>成本</th>
                <th>关联账号</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="s in stock" :key="s.id">
                <td>
                  <button @click="go('orders', s.order_id)">#{{ s.order_id }} - {{ s.ordinal }}</button
                  ><small v-if="s.replacement_for">补发自库存 #{{ s.replacement_for }}</small
                  ><small>库存 #{{ s.id }}</small>
                </td>
                <td>{{ s.shop }}</td>
                <td>
                  {{ names[s.product] }}<small>{{ s.label || '—' }}</small>
                </td>
                <td>
                  {{ s.state === 'pending' ? '待交付' : names[s.state] }}
                  <small v-if="s.product === 'phone' && fullyRefunded.has(s.order_id)">整单已退款</small>
                  <small v-if="chargeJobs.has(s.id) && !s.account_id">
                    {{ chargeJobs.get(s.id)?.status === 'skipped' ? '未关联账号' : '等待原任务完成' }}
                  </small>
                </td>
                <td>
                  {{ dateTime(s.delivered_at)
                  }}<small>{{
                    s.expires_at
                      ? dateTime(s.expires_at)
                      : s.validity_hours
                        ? '启用后 ' + s.validity_hours + ' 小时'
                        : '无到期记录'
                  }}</small>
                </td>
                <td>{{ money(s.cost, s.currency) }}</td>
                <td>
                  <button v-if="s.account_id" @click="review = owner(s.account_id)">
                    {{ owner(s.account_id)?.name }}<small>{{ owner(s.account_id)?.email }}</small></button
                  ><small v-if="s.used_at">{{ dateTime(s.used_at) }}</small>
                </td>
                <td class="space-x-3">
                  <button v-if="s.state === 'used' && !s.void_at && (s.account_id || chargeJobs.get(s.id)?.status === 'skipped')"
                    @click="edit = { action: 'rebind', stock: s }">
                    {{ s.account_id ? '更正归属' : '补记归属' }}
                  </button>
                  <template v-if="s.state === 'ready'">
                    <template v-if="s.product === 'account'"
                      ><button @click="edit = { action: 'reserve', stock: s }">发起授权</button
                      ><button @click="edit = { action: 'bind', stock: s }">关联已有</button></template
                    >
                    <button v-else @click="edit = { action: 'consume', stock: s }">登记消耗</button>
                  </template>
                  <button
                    v-if="s.product === 'account' && ['ready', 'used'].includes(s.state)"
                    @click="edit = { action: 'replace', stock: s }"
                  >
                    补发
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <template v-else-if="section === 'jobs'">
        <p class="text-xs text-gray-500">
          401 会先尝试后台续期和额度复查。需要本人操作时，从任务打开授权。已添加的账号可直接按身份关联。
        </p>
        <div class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th>任务</th>
                <th>账号 / 建议名称</th>
                <th>状态</th>
                <th>接码权益</th>
                <th>更新时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="j in jobs" :key="j.id">
                <td><a :href="'/usage?view=activity&job=' + j.id" target="_blank" rel="noopener"
                  class="text-primary-600 hover:underline">#{{ j.id }} · 操作日志</a><small>{{ j.unit_id ? '库存授权' : '失效恢复' }}</small></td>
                <td>
                  {{ owner(j.account_id)?.name || j.proposed_name
                  }}<small>{{ owner(j.account_id)?.email || unit(j.unit_id)?.label }}</small>
                </td>
                <td>
                  {{ names[j.status] }}<small>{{ names[j.reason] || j.reason }}</small>
                </td>
                <td>
                  <div v-for="h in holds(j.id)" :key="h.id" class="space-x-2">
                    <span>#{{ h.unit_id }} · {{ names[h.state] }}</span>
                    <span v-if="orderCredited(h)" class="text-xs text-gray-500">整单已退款</span>
                    <span v-else-if="h.state === 'uncertain' && unit(h.unit_id)?.state === 'expired'">权益已过期</span>
                    <template v-if="h.state === 'reserved' || h.state === 'uncertain'">
                      <button @click="edit = { action: 'spent_phone', job: j, hold: h }">已消耗</button>
                      <button @click="edit = { action: 'release_phone', job: j, hold: h }">未扣费</button>
                      <button
                        @click="edit = { action: 'uncertain_phone', job: j, hold: h }"
                      >
                        {{ h.state === 'reserved' ? '待核对' : '补充核对' }}
                      </button>
                    </template>
                    <template v-else-if="h.state === 'used'">
                      <button v-if="reviewsByHold.get(h.id)?.[0].delivery !== 'received' || !reviewsByHold.get(h.id)?.[0].service_ref"
                        @click="edit = { action: 'review_phone', job: j, hold: h }">补记交付</button>
                      <button v-if="unit(h.unit_id)?.cost && reviewsByHold.has(h.id)"
                        @click="edit = { action: 'refund', job: j, hold: h, stock: unit(h.unit_id) }">登记单份退款</button>
                      <button v-for="c in phoneRefunds.get(h.id)" :key="c.id" @click="showCashOrder(c.order_id)">
                        已退 {{ money(c.amount, c.currency) }} · 流水 #{{ c.id }}
                      </button>
                    </template>
                    <details v-if="reviewsByHold.get(h.id)?.length" class="mt-1 text-xs text-gray-500">
                      <summary class="cursor-pointer">{{ phoneDelivery[reviewsByHold.get(h.id)![0].delivery] }} · {{ reviewsByHold.get(h.id)?.length }} 次核对</summary>
                      <p v-for="r in reviewsByHold.get(h.id)" :key="r.id" class="mt-1">
                        {{ dateTime(r.occurred_at) }} · {{ names[r.billing] }} · {{ phoneDelivery[r.delivery] }} · {{ phoneReason[r.reason] }}
                        <span v-if="r.service_ref" class="break-all"> · {{ r.service_ref }}</span>
                      </p>
                    </details>
                  </div>
                  <button
                    v-if="j.unit_id && j.status === 'waiting' && !hasHold(j.id)"
                    @click="edit = { action: 'hold_phone', job: j }"
                  >
                    预留一份
                  </button>
                  <span v-else-if="!holds(j.id).length">—</span>
                </td>
                <td>{{ dateTime(j.updated_at) }}</td>
                <td class="space-x-3">
                  <template v-if="j.status === 'waiting' && j.unit_id">
                    <button @click="creating = j">本人授权</button>
                    <button @click="edit = { action: 'bind', job: j, stock: unit(j.unit_id) }">
                      关联已有
                    </button>
                  </template>
                  <button v-if="j.status === 'waiting' && j.account_id" @click="reauth(j)">重新授权</button>
                  <button v-if="j.status === 'failed'" @click="changeJob('retry', j)">重试失败项</button>
                  <button v-if="j.status === 'paused'" @click="changeJob('resume', j)">继续</button>
                  <button
                    v-if="['waiting', 'renew', 'verify'].includes(j.status)"
                    @click="changeJob('pause', j)"
                  >
                    暂停
                  </button>
                  <button
                    v-if="!['done', 'skipped', 'checking'].includes(j.status)"
                    @click="changeJob('skip', j)"
                  >
                    跳过
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <template v-else-if="section === 'removed'">
        <div class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th>账号</th>
                <th>本地移除</th>
                <th>上游删除确认</th>
                <th>记录</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="a in removed" :key="a.id">
                <td>
                  {{ a.name }}<small>{{ a.email }}</small>
                </td>
                <td>{{ dateTime(a.removed_at) }}</td>
                <td>
                  <span v-if="a.upstream_at">{{ dateTime(a.upstream_at) }}</span
                  ><button v-else @click="edit = { action: 'upstream_removed', owner: a }">
                    补录上游删除
                  </button>
                </td>
                <td><button @click="review = a">来源与记录</button></td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <MerchantQuality
        v-else-if="section === 'quality'"
        :books="books"
        :search="search"
        @filter="go('stock', undefined, $event)"
        @review="review = $event"
      />
      <div v-if="empty" class="card p-12 text-center text-gray-500">暂无匹配记录</div>
    </template>
    <CheckoutReview v-if="reviewOrder" :order="reviewOrder" :quote="books?.quotes?.[reviewOrder.id]"
      :saving="opening.has(reviewOrder.id)" @close="reviewOrder = undefined" @proceed="checkout" />
    <ReceiptForm
      v-if="edit?.action === 'receipt' && edit.order"
      :order="edit.order"
      :history="receipts(edit.order.id)"
      :checks="books?.delivery_checks"
      @close="edit = undefined"
      @saved="saved"
      @review="reviewPayment"
    />
    <BookAction v-else-if="edit" :edit="edit" :books="books" @close="edit = undefined" @saved="saved" />
    <AccountReview v-if="review" :account="review" @close="review = undefined" />
    <CreateAccountModal
      v-if="creating"
      :show="true"
      :initial-name="creating.proposed_name"
      :job-id="creating.id"
      @close="closeAuthorization"
    />
    <ReAuthAccountModal
      v-if="reAuthAccount"
      :show="true"
      :account="reAuthAccount"
      :job-id="reAuthJob"
      @close="reAuthAccount = null"
      @reauthorized="load()"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, defineAsyncComponent } from 'vue'
import { useIntervalFn, useEventListener } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import {
  bookAPI,
  phoneDelivery, phoneReason,
  cashCSV,
  claimAction,
  expenseState,
  dateTime,
  download,
  money,
  names,
  type Books,
  type CheckoutReview as ReviewRecord,
  type Cash,
  type Edit,
  type Hold,
  type Job,
  type Order,
  type Owner
} from '@/api/purchaseBook'
import { adminAPI } from '@/api/admin'
import type { Account } from '@/types'
import { nameMatcher } from '@/utils/nameSearch'
import { useAppStore } from '@/stores/app'
import BookAction from './BookAction.vue'
import ReceiptForm from './ReceiptForm.vue'
import CheckoutReview from './CheckoutReview.vue'
import { cashierLabels, cashierState, merchantResult, reopenPayment } from './cashier'
import { deliveryLabel, orderPhase, paymentLabels } from './receipt'
import { deliveryTarget, latestReview, openCheckout, pendingTotals, purchaseProgress, purchaseSet, shopURL, type CheckoutSelection } from './checkout'
import MerchantQuality from './MerchantQuality.vue'
import AccountReview from '@/components/account/AccountReview.vue'
const CreateAccountModal = defineAsyncComponent(() => import('@/components/account/CreateAccountModal.vue'))
const ReAuthAccountModal = defineAsyncComponent(
  () => import('@/components/admin/account/ReAuthAccountModal.vue')
)
const props = defineProps<{ section: string }>()
const route = useRoute(),
  router = useRouter(),
  app = useAppStore()
const books = ref<Books>(),
  edit = ref<Edit>(),
  review = ref<Owner>(),
  creating = ref<Job>(),
  reAuthJob = ref<number>(),
  reAuthAccount = ref<Account | null>(null)
const selected = ref<number[]>([])
const search = ref(''),
  status = ref(''),
  kind = ref(''),
  project = ref(''),
  expense = ref(''),
  payer = ref(''),
  month = ref('')
const busy = ref(false),
  error = ref('')
const filters = computed(
  () =>
    (
      ({
        orders: ['pending', 'review', 'paid', 'partial', 'delivered', 'delivery_closed', 'refunded', 'cancelled'],
        stock: ['ready', 'reserved', 'used', 'pending', 'expired', 'returned', 'void'],
        jobs: ['waiting', 'uncertain', 'phone_pending', 'failed', 'paused', 'renew', 'checking', 'verify', 'done', 'skipped']
      }) as Record<string, string[]>
    )[props.section] || []
)
const filterOrder = computed(() => Number(route.query.order) || 0),
  setId = computed(() => Number(route.query.set) || 0),
  merchant = computed(() => Number(route.query.merchant) || 0)
const setOrders = computed(() => setId.value && books.value ? purchaseSet(books.value, setId.value).orders : [])
const progress = computed(() => purchaseProgress(setOrders.value))
const match = computed(() => nameMatcher(search.value))
const owner = (id: number | null) => books.value?.accounts.find((a) => a.id === id)
const unitById = computed(() => new Map(books.value?.stock.map(s => [s.id, s])))
const unit = (id: number) => unitById.value.get(id)
function byId<T>(rows: T[], key: (row: T) => number) {
  const groups = new Map<number, T[]>()
  for (const row of rows) {
    const id = key(row)
    if (!groups.has(id)) groups.set(id, [])
    groups.get(id)!.push(row)
  }
  return groups
}
const reviewsByHold = computed(() => byId(books.value?.phone_reviews ?? [], r => r.hold_id))
const holdById = computed(() => new Map(books.value?.holds.map(h => [h.id, h])))
const phoneRefunds = computed(() => byId(books.value?.cash.filter(c => c.refund_hold_id) ?? [], c => c.refund_hold_id!))
const fullyRefunded = computed(() => new Set(books.value?.orders.filter(o => o.status === 'refunded').map(o => o.id)))
const orderCredited = (h: Hold) => fullyRefunded.value.has(unit(h.unit_id)?.order_id ?? 0)
const chargeJobs = computed(() => {
  const jobsById = new Map(books.value?.jobs.map(j => [j.id, j]))
  return new Map(books.value?.holds.filter(h => h.state === 'used').map(h => [h.unit_id, jobsById.get(h.job_id)]))
})
const pendingDelivery = (h: Hold) => h.state === 'used' && reviewsByHold.value.get(h.id)?.[0].delivery !== 'received' &&
  !orderCredited(h) && !(phoneRefunds.value.has(h.id) && unit(h.unit_id)?.cost === 0)
const receiptsByOrder = computed(() => byId(books.value?.receipts ?? [], (r) => r.order_id))
const holdsByJob = computed(() => byId(books.value?.holds ?? [], (h) => h.job_id))
const cashById = computed(() => new Map(books.value?.cash.map(c => [c.id, c])))
const refunds = computed(() => byId(books.value?.cash.filter(c => c.refund_of) ?? [], c => c.refund_of!))
const orderCredits = computed(() => new Set(books.value?.cash.filter(c => c.refund_of && !c.refund_hold_id).map(c => c.order_id)))
const stockCosts = computed(() => {
  const costs = new Map<number, number>()
  for (const s of books.value?.stock ?? []) costs.set(s.order_id, (costs.get(s.order_id) ?? 0) + s.cost)
  return costs
})
const orderResidual = (o: Order) => (o.net ?? 0) - (stockCosts.value.get(o.id) ?? 0)
const costShares = computed(() => byId(books.value?.allocations ?? [], f => f.target_order))
const claims = computed(() => byId(books.value?.cash.filter(c => c.claim_id) ?? [], c => c.claim_id!))
const receipts = (id: number) => receiptsByOrder.value.get(id) || []
const holds = (id: number) => holdsByJob.value.get(id) || []
const hasHold = (id: number) => holds(id).some((h) => h.state === 'reserved' || h.state === 'uncertain')
const ready = (order: number) =>
  books.value?.stock.filter((s) => s.order_id === order && s.state === 'ready').length
const unallocated = (o: Order) =>
  (o.net || 0) -
  (books.value?.allocations.filter((f) => f.payment_id === o.payment_id).reduce((n, f) => n + f.amount, 0) ||
    0)
const linked = (id: number) =>
  (!setId.value || (books.value?.purchase_sets?.[id] ?? id) === setId.value) &&
  (!filterOrder.value || filterOrder.value === id) &&
  (!merchant.value || books.value?.orders.some((o) => o.id === id && o.merchant_id === merchant.value))
const needsRefund = (o: Order) => o.status !== 'cancelled' && !o.refunded && receipts(o.id)[0]?.payment_state === 'refunded'
const state = (o: Order) => cashierState(books.value, o.id)
const automatic = (o: Order) => ['submitting', 'pending', 'syncing'].includes(state(o) ?? '')
const phase = (o: Order) => state(o) === 'pending' ? 'pending' : needsRefund(o) ? 'review' : orderPhase(o, books.value?.checkouts?.[o.id])
const inPhase = (o: Order, s: string) => phase(o) === s || (s === 'delivered' && phase(o) === 'delivery_closed')
const matchingOrders = computed(
  () =>
    books.value?.orders.filter(
      (o) =>
        linked(o.id) &&
        match.value(
          o.shop,
          String(o.id),
          o.merchant_order || '',
          ...receipts(o.id).map((r) => r.transaction_no || '')
        )
    ) || []
)
const orders = computed(() => matchingOrders.value.filter(o => !status.value || inPhase(o, status.value)))
const reviews = computed(() => {
  const byOrder: Record<number, ReviewRecord> = {}
  for (const o of orders.value) {
    const record = latestReview(books.value, o.id)
    if (record) byOrder[o.id] = record
  }
  return byOrder
})
const toPay = computed(() => books.value ? pendingTotals(matchingOrders.value, books.value) : [])
const stock = computed(
  () =>
    books.value?.stock.filter(
      (s) =>
        linked(s.order_id) &&
        (!status.value || s.state === status.value) &&
        (!kind.value || kind.value === s.product) &&
        match.value(
          s.shop,
          s.label,
          owner(s.account_id)?.name || '',
          owner(s.account_id)?.email || '',
          String(s.order_id)
        )
    ) || []
)
const jobs = computed(
  () =>
    books.value?.jobs.filter(
      (j) =>
        (!status.value ||
          j.status === status.value ||
          (status.value === 'phone_pending' && holds(j.id).some(pendingDelivery)) ||
          (status.value === 'uncertain' && holds(j.id).some((h) => h.state === 'uncertain'))) &&
        match.value(
          j.proposed_name,
          owner(j.account_id)?.name || '',
          unit(j.unit_id)?.label || '',
          String(j.id),
          ...holds(j.id).flatMap((h) => [String(h.unit_id), reviewsByHold.value.get(h.id)?.[0].service_ref || ''])
        )
    ) || []
)
const removed = computed(
  () => books.value?.accounts.filter((a) => a.removed_at && match.value(a.name, a.email)) || []
)
const cash = computed(
  () =>
    books.value?.cash.filter(
      (c) =>
        linked(c.order_id) &&
        (!payer.value || payer.value === c.payer) &&
        (!expense.value || expenseState(c) === expense.value) &&
        (!month.value || dateTime(c.occurred_at).startsWith(month.value)) &&
        c.project.includes(project.value) &&
        match.value(c.shop, c.merchant_order, c.transaction_no, c.operator_name, String(c.order_id), String(c.id),
          String(c.claim_id || ''), String(c.refund_of || ''))
    ) || []
)
const eligible = (c: Cash) => ['待报销', '待冲减'].includes(expenseState(c))
const chosen = computed(() =>
  cash.value.filter((c) => eligible(c) && selected.value.includes(c.id)).map((c) => c.id)
)
const empty = computed(
  () =>
    (
      ({
        orders: orders.value,
        stock: stock.value,
        cash: cash.value,
        jobs: jobs.value,
        removed: removed.value
      }) as Record<string, unknown[]>
    )[props.section]?.length === 0
)
const totals = computed(() =>
  [...new Set(cash.value.map((c) => c.currency))].map((currency) => {
    const summary = { currency, paid: 0, refunded: 0, company: 0, personal: 0, net: 0 }
    for (const c of cash.value.filter((c) => c.currency === currency)) {
      summary[c.refund_of ? 'refunded' : 'paid'] += c.amount
      const delta = c.refund_of ? -c.amount : c.amount
      summary[c.payer === 'company' ? 'company' : 'personal'] += delta
      summary.net += delta
    }
    return summary
  })
)
const opening = ref(new Set<number>())
async function paymentAction(id: number, reopen: boolean) {
  if (opening.value.has(id)) return
  opening.value.add(id)
  try {
    if (reopen) await reopenPayment(id)
    else {
      const result = await bookAPI.paymentResult(id)
      app.showInfo(cashierLabels[result])
    }
  } catch (e) {
    app.showWarning((e as Error).message || '同步失败，请核对原单')
  } finally {
    await load()
    opening.value.delete(id)
  }
}
const reviewOrder = ref<Order>()
async function checkout(choice: CheckoutSelection) {
  const o = reviewOrder.value
  if (!o || opening.value.has(o.id)) return
  opening.value.add(o.id)
  try {
    const copied = await openCheckout(o, books.value?.checkouts?.[o.id], choice)
    if (!copied) app.showWarning('请在商家页填写数量 ' + choice.quantity)
    if (status.value === 'pending') status.value = 'review'
  } catch (e) {
    app.showWarning((e as Error).message || '结算进度未确认，请先查原单')
  } finally {
    reviewOrder.value = undefined
    await load()
    opening.value.delete(o.id)
  }
}
function copyOrder(no: string) {
  void navigator.clipboard?.writeText(no).catch(() => app.showWarning('请在商家页填写原单号 ' + no))
}
function go(view: string, order?: number, merchantId?: number) {
  void router.replace({ query: { view, order, merchant: merchantId } })
}
function showSet(view: string, id: number) {
  status.value = ''
  search.value = ''
  void router.replace({ query: { view, set: id } })
}
function showCashOrder(order: number) {
  month.value = project.value = payer.value = search.value = expense.value = ''
  selected.value = []
  go('cash', order)
}
function addOther(id: number, next: 'account' | 'phone') {
  void router.replace({ query: { with: id, product: next === 'phone' ? 'openai-phone-verification' : 'chatgpt-plus' } })
}
async function load() {
  busy.value = true
  error.value = ''
  try {
    books.value = await bookAPI.read()
  } catch (e) {
    error.value = (e as Error).message || '读取失败，请重试'
  } finally {
    busy.value = false
  }
}
async function reviewPayment(id: number) {
  await saved(id)
  if (error.value || edit.value) return
  const order = books.value?.orders.find(o => o.id === id)
  if (order?.status === 'pending' && ['paid', 'refunded'].includes(receipts(id)[0]?.payment_state)) {
    edit.value = { action: 'pay', order }
  } else {
    app.showInfo('订单状态已有变化，请核对原单。')
  }
}
async function saved(id: number, next?: 'account' | 'phone') {
  const action = edit.value?.action
  edit.value = undefined
  app.showSuccess('已保存')
  selected.value = []
  if (action === 'reserve') {
    go('jobs')
    return
  }
  if (action === 'order') {
    if (next) {
      addOther(id, next)
      return
    }
    status.value = ''
    search.value = ''
    go('orders', id)
  }
  if (action === 'pay' || action === 'deliver' || action === 'review_delivery') status.value = ''
  await load()
  if ((action === 'receipt' || action === 'reset_checkout') && status.value) {
    const updated = books.value?.orders.find(o => o.id === id)
    if (updated) status.value = phase(updated)
  }
}
async function changeJob(action: string, j: Job) {
  try {
    await bookAPI.save(action, { job_id: j.id })
    await load()
  } catch (e) {
    app.showError((e as Error).message)
  }
}
async function closeAuthorization() {
  creating.value = undefined
  await load()
}
async function reauth(j: Job) {
  try {
    const account = await adminAPI.accounts.getById(j.account_id)
    reAuthJob.value = j.id
    reAuthAccount.value = account
  } catch {
    app.showError('账号读取失败')
  }
}
async function upload(c: Cash, event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    await bookAPI.upload(c.id, file)
    await load()
  } catch (e) {
    app.showError((e as Error).message)
  } finally {
    input.value = ''
  }
}
function claimRows(c: Cash) {
  return c.claim_id ? claims.value.get(c.claim_id) ?? [] : []
}
function exportCSV(rows: Cash[], claim?: number) {
  download(
    new Blob([cashCSV(rows, books.value?.cash, books.value?.purchase_sets)], { type: 'text/csv;charset=utf-8' }),
    claim ? '报销单-' + claim + '.csv' : '消费清单-' + (month.value || '全部') + '.csv'
  )
}
async function pack(rows: Cash[]) {
  try {
    download(await bookAPI.pack(rows.flatMap((c) => c.files)), '凭证-' + (month.value || '全部') + '.zip')
  } catch {
    app.showError('下载失败，请缩小月份范围或重试')
  }
}
onMounted(load)
function refreshPayments() {
  if (props.section === 'orders' && !busy.value && !document.hidden && !edit.value && !reviewOrder.value &&
      !opening.value.size && matchingOrders.value.some(o => automatic(o) ||
        (state(o) === 'browser' && Date.now() - Date.parse(o.created_at) < 30 * 60 * 1000))) void load()
}
useEventListener(document, 'visibilitychange', refreshPayments)
useEventListener(window, 'focus', refreshPayments)
useIntervalFn(refreshPayments, 3500)
useIntervalFn(() => {
  if (
    props.section === 'jobs' &&
    !busy.value &&
    !document.hidden &&
    !creating.value &&
    !edit.value &&
    !reAuthAccount.value
  )
    void load()
}, 15000)
</script>

<style scoped>
.books table {
  width: 100%;
  white-space: nowrap;
  text-align: left;
  font-size: 13px;
}
.books th,
.books td {
  padding: 13px 16px;
  border-bottom: 1px solid rgb(148 163 184 / 0.18);
}
.books th,
.books small {
  font-size: 12px;
  font-weight: 400;
  color: #8793a6;
}
.books small {
  display: block;
  margin-top: 4px;
}
.books button:not(.btn, .card) {
  @apply text-primary-600 hover:underline dark:text-primary-400;
}
.books .badge {
  @apply rounded-lg bg-gray-100 px-2 py-1 text-xs dark:bg-dark-700;
}
</style>
