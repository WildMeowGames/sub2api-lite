<template>
  <section class="books space-y-4 text-sm text-gray-700 dark:text-gray-200">
    <div class="flex flex-wrap items-center gap-3">
      <button v-if="section === 'orders'" class="btn btn-secondary" :disabled="deleting" @click="toggleTrash">
        {{ inTrash ? '返回我的采购' : '已删除（' + (books?.deleted_orders?.length ?? 0) + '）' }}
      </button>
      <input v-model.trim="search" class="input !w-64" placeholder="商家、订单号或账号" type="search" />
      <select v-if="filters.length && !inTrash" v-model="status" class="input !w-auto">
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
      <button v-if="section === 'orders' && !inTrash" class="btn btn-primary" @click="registering = true">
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
      <template v-if="inTrash">
        <p class="text-xs text-gray-500">已删除的采购暂不计入库存、支出和商家统计。恢复后保留原来的交付内容和登记时间。</p>
        <article v-for="o in deletedOrders" :key="o.id" class="card flex flex-wrap items-center gap-4 p-4">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-3">
              <b>#{{ o.id }} · {{ o.shop }}</b>
              <span class="badge">{{ names[o.product] }} × {{ o.quantity }}</span>
              <span>实付 {{ money(o.paid, o.currency) }}</span>
            </div>
            <p class="mt-2 break-words text-xs text-gray-500">{{ o.title }} · 登记于 {{ dateTime(o.created_at) }} · 删除于 {{ dateTime(o.deleted_at) }}</p>
          </div>
          <button :disabled="deleting || busy" @click="changePurchase('restore_purchase', o)">恢复</button>
          <button class="delete-purchase" :disabled="deleting || busy" @click="removeTarget = o">彻底删除</button>
        </article>
        <div v-if="!deletedOrders.length" class="card p-12 text-center text-gray-500">{{ search ? '暂无匹配记录' : '暂无已删除的采购' }}</div>
      </template>
      <template v-else-if="section === 'orders'">
        <div v-if="lastDeleted" role="status" class="flex items-center gap-3 text-xs text-gray-500">
          #{{ lastDeleted.id }} 已移至「已删除」
          <button :disabled="deleting || busy" @click="changePurchase('restore_purchase', lastDeleted)">撤回</button>
        </div>
        <div v-if="orders.length" class="flex flex-wrap items-center gap-5 text-xs text-gray-500">
          <span>共 {{ orders.length }} 笔采购</span>
          <span v-for="row in orderTotals" :key="row.currency">{{ row.currency }} 实付
            <b class="text-gray-900 dark:text-gray-100">{{ money(row.paid, row.currency) }}</b>
            <template v-if="row.refunded"> · 已退 {{ money(row.refunded, row.currency) }} · 净支出 {{ money(row.paid - row.refunded, row.currency) }}</template>
          </span>
        </div>
        <article v-for="o in orders" :key="o.id" class="card space-y-3 p-4">
          <header class="flex items-center gap-3">
            <a :href="'/usage?view=activity&order=' + o.id" target="_blank" rel="noopener" class="text-xs text-gray-500 hover:text-primary-600 hover:underline">#{{ o.id }} · 操作日志</a
            ><b>{{ o.shop }}</b
            ><span class="badge">{{ names[o.product] }} × {{ o.quantity }}</span
            ><span v-if="o.method !== 'other'">{{ names[o.method] }}</span
            ><button v-if="!setId && books.purchase_sets?.[o.id]" class="text-xs"
              @click="showSet('orders', books.purchase_sets[o.id])">同次采购 #{{ books.purchase_sets[o.id] }}</button
            ><button v-if="o.product !== 'fee' && !['cancelled','refunded'].includes(o.status)" class="text-xs"
              @click="addOther(o.id, o.product === 'account' ? 'phone' : 'account')">
              ＋ 同次登记{{ o.product === 'account' ? '接码' : '账号' }}</button
            ><span class="ml-auto text-xs text-gray-500">{{ dateTime(o.paid_at || o.created_at) }}</span
            ><b class="text-primary-600">{{ o.status === 'delivered' && o.product === 'fee' ? '已记账' : names[o.status] }}</b>
          </header>
          <p class="break-words text-gray-500">
            {{ o.title }} <span v-if="o.merchant_order"> · 商家单号 {{ o.merchant_order }}</span>
          </p>
          <div class="flex flex-wrap items-center gap-4">
            <span v-if="o.unit_price != null" class="text-xs text-gray-500">参考报价 {{ money(o.unit_price, o.currency) }} / 份</span>
            <span>实付 {{ money(o.paid, o.currency) }}</span
            ><span v-if="o.refunded">已退 {{ money(o.refunded, o.currency) }}</span>
            <button v-if="o.product !== 'fee' && o.paid_at" @click="go('stock', o.id)">
              入库 {{ o.delivered }}/{{ deliveryTarget(o) }} · 使用 {{ o.used }}
              <template v-if="o.cancelled_delivery"> · 未发货已退 {{ o.cancelled_delivery }} 份</template>
            </button>
            <div class="ml-auto flex items-center gap-3">
              <a v-if="o.url" :href="o.url" target="_blank" rel="noopener noreferrer">前往商品页</a>
              <template v-if="o.paid_at">
                <button @click="go('cash', o.id)">查流水</button>
                <button v-if="o.net" @click="edit = { action: 'refund', order: o }">登记退款</button>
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
              <button class="delete-purchase" :disabled="busy || deleting" @click="changePurchase('delete_purchase', o)">删除</button>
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
                  {{ names[s.product] }}<small v-if="s.label">{{ s.label }}</small>
                  <button v-if="books.delivery_units?.[s.id]" class="ml-2 text-xs" @click="viewItem(s.id)">查看交付</button>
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
                  <button v-if="s.product === 'account' && (s.state === 'ready' || (s.state === 'reserved' && waitingByUnit.has(s.id)))"
                    :disabled="busy || startingLogin !== undefined" @click="loginFromStock(s)">
                    {{ startingLogin === s.id ? '打开中…' : s.state === 'reserved' ? '继续登录' : '登录' }}
                  </button>
                  <template v-if="s.state === 'ready'">
                    <button v-if="s.product === 'account'" @click="edit = { action: 'bind', stock: s }">关联已有</button>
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
                  class="text-primary-600 hover:underline">#{{ j.id }} · 操作日志</a><small>{{ j.unit_id ? '库存授权' : j.reason === 'purchase_deleted' ? '接码核对' : '失效恢复' }}</small></td>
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
      <div v-if="empty && !inTrash" class="card p-12 text-center text-gray-500">暂无匹配记录</div>
    </template>
    <PurchaseRecord v-if="registering" @close="registering = false" @saved="recorded" />
    <BaseDialog v-if="removeTarget" show title="彻底删除采购记录？" width="narrow" @close="cancelRemove">
      <p class="break-words font-medium">
        #{{ removeTarget.id }} · {{ removeTarget.shop }} · {{ names[removeTarget.product] }} × {{ removeTarget.quantity }}
        · {{ money(removeTarget.paid, removeTarget.currency) }}
      </p>
      <p class="mt-3 text-sm leading-6 text-gray-500 dark:text-gray-400">
        将永久删除本笔{{ removeTarget.product === 'fee' ? '分摊记录' : '库存、交付内容' }}、流水和凭证，无法撤销。
        已添加的账号和其他采购会保留。此操作不会发起退款。
      </p>
      <template #footer>
        <button class="btn btn-secondary" :disabled="deleting" @click="cancelRemove">取消</button>
        <button class="btn btn-danger" :disabled="deleting" @click="changePurchase('purge_purchase', removeTarget)">{{ deleting ? '删除中…' : '确认彻底删除' }}</button>
      </template>
    </BaseDialog>
    <BaseDialog v-if="delivery" show :title="'库存 #' + delivery.id + ' · 交付内容'" @close="delivery = undefined">
      <pre class="whitespace-pre-wrap break-all rounded-xl bg-gray-50 p-4 text-sm dark:bg-dark-800">{{ delivery.content }}</pre>
      <template #footer>
        <button class="btn btn-secondary" @click="delivery = undefined">关闭</button>
        <button class="btn btn-primary" @click="copyToClipboard(delivery.content)">复制</button>
      </template>
    </BaseDialog>
    <BookAction v-if="edit" :edit="edit" :books="books" @close="edit = undefined" @saved="saved" />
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
import { useIntervalFn } from '@vueuse/core'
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
  type Cash,
  type DeletedOrder,
  type Edit,
  type Hold,
  type Job,
  type Order,
  type Product,
  type Stock,
  type Owner
} from '@/api/purchaseBook'
import { adminAPI } from '@/api/admin'
import type { Account } from '@/types'
import { nameMatcher } from '@/utils/nameSearch'
import { useAppStore } from '@/stores/app'
import BookAction from './BookAction.vue'
import PurchaseRecord from './PurchaseRecord.vue'
import { purchaseDestination } from './purchaseDelivery'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useClipboard } from '@/composables/useClipboard'
import { deliveryTarget, purchaseProgress, purchaseSet } from './checkout'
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
        orders: ['delivered', 'refunded'],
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
const orders = computed(() => books.value?.orders.filter(o => linked(o.id) &&
  (!status.value || o.status === status.value) &&
  match.value(o.shop, String(o.id), o.merchant_order || '', cashById.value.get(o.payment_id)?.transaction_no || '')
) ?? [])
const orderTotals = computed(() => {
  const grouped = new Map<string, { currency: string; paid: number; refunded: number }>()
  for (const o of orders.value) {
    const row = grouped.get(o.currency) ?? { currency: o.currency, paid: 0, refunded: 0 }
    row.paid += o.paid ?? 0
    row.refunded += o.refunded
    grouped.set(o.currency, row)
  }
  return [...grouped.values()]
})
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
        match.value(c.shop, c.merchant_order || '', c.transaction_no || '', c.operator_name, String(c.order_id), String(c.id),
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
const registering = ref(false)
const delivery = ref<{ id: number; content: string }>()
const { copyToClipboard } = useClipboard()
async function viewItem(id: number) {
  try {
    delivery.value = { id, content: await bookAPI.delivery(id) }
  } catch (e) {
    app.showError((e as Error).message || '无法读取交付内容')
  }
}
async function recorded(id: number, product: Product) {
  registering.value = false
  search.value = status.value = ''
  await router.replace({ query: purchaseDestination(id, product) })
  if (product === 'fee') await load()
  app.showSuccess(product === 'fee' ? '费用已登记' : '采购已入库')
}

const inTrash = computed(() => props.section === 'orders' && route.query.deleted === '1')
const deletedOrders = computed(() => books.value?.deleted_orders?.filter(o =>
  match.value(o.shop, String(o.id), o.title, o.merchant_order || '')) ?? [])
const lastDeletedId = ref<number>()
const lastDeleted = computed(() => books.value?.deleted_orders?.find(o => o.id === lastDeletedId.value))
const removeTarget = ref<DeletedOrder>()
const deleting = ref(false)

function toggleTrash() {
  search.value = status.value = ''
  void router.replace({ query: { view: 'orders', deleted: inTrash.value ? undefined : '1' } })
}

function cancelRemove() {
  if (!deleting.value) removeTarget.value = undefined
}

async function changePurchase(action: 'delete_purchase' | 'restore_purchase' | 'purge_purchase', order: Order | DeletedOrder) {
  if (deleting.value) return
  deleting.value = true
  const sibling = setOrders.value.find(row => row.id !== order.id)
  try {
    const data = { order_id: order.id, ...('deletion_id' in order ? { deletion_id: order.deletion_id } : {}) }
    await bookAPI.save(action, data)
    removeTarget.value = undefined
    lastDeletedId.value = action === 'delete_purchase' ? order.id : undefined
    await load()
    if (action === 'restore_purchase') {
      app.showSuccess('采购记录已恢复')
      if (inTrash.value) {
        search.value = status.value = ''
        go('orders')
      }
    } else if (action === 'purge_purchase') {
      app.showSuccess('采购记录已彻底删除')
    } else if (setId.value) {
      const remaining = sibling && books.value?.purchase_sets?.[sibling.id]
      if (remaining) showSet('orders', remaining)
      else go('orders', sibling?.id)
    } else if (filterOrder.value || (merchant.value && !books.value?.orders.some(row => row.merchant_id === merchant.value))) {
      go('orders')
    }
  } catch (e) {
    removeTarget.value = undefined
    app.showError((e as Error).message || '操作失败，请刷新后核对')
    await load()
  } finally {
    deleting.value = false
  }
}

const waitingByUnit = computed(() => new Map(books.value?.jobs
  .filter(job => job.unit_id && job.status === 'waiting').map(job => [job.unit_id, job])))
const startingLogin = ref<number>()
async function loginFromStock(item: Stock) {
  if (startingLogin.value !== undefined) return
  startingLogin.value = item.id
  try {
    // Reuse the existing interactive authorization flow. Never forward delivery text.
    if (item.state === 'ready') {
      await bookAPI.save('reserve', { order_id: item.order_id, unit_id: item.id, quantity: 1 })
      await load()
    }
    const job = waitingByUnit.value.get(item.id)
    if (!job) throw new Error('无法打开登录，请刷新库存或查看授权任务')
    creating.value = job
  } catch (e) {
    app.showError((e as Error).message || '无法打开登录')
    await load()
  } finally {
    startingLogin.value = undefined
  }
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
async function saved() {
  const action = edit.value?.action
  edit.value = undefined
  app.showSuccess('已保存')
  selected.value = []
  if (action === 'reserve') {
    go('jobs')
    return
  }
  if (action === 'deliver' || action === 'review_delivery') status.value = ''
  await load()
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
.books .delete-purchase {
  @apply text-rose-600 hover:underline dark:text-rose-400;
}
.books button:not(.btn, .card, .delete-purchase) {
  @apply text-primary-600 hover:underline dark:text-primary-400;
}
.books .badge {
  @apply rounded-lg bg-gray-100 px-2 py-1 text-xs dark:bg-dark-700;
}
</style>
