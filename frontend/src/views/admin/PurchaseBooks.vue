<template>
  <section class="books space-y-4 text-sm text-gray-700 dark:text-gray-200">
    <div v-if="books && section === 'orders' && !inTrash" class="grid grid-cols-4 gap-3">
      <div v-for="card in spendCards" :key="card.label" class="card px-4 py-3">
        <div class="flex items-center justify-between text-xs text-gray-500 dark:text-gray-400">
          <span>{{ card.label }}</span><span>{{ card.count }}</span>
        </div>
        <div class="mt-1.5 flex flex-wrap gap-x-4 text-lg font-semibold tabular-nums">
          <span v-for="[currency, amount] in card.totals" :key="currency">{{ money(amount, currency) }}</span>
          <span v-if="!card.totals.size">—</span>
        </div>
      </div>
    </div>
    <div class="flex flex-wrap items-center gap-3">
      <div v-if="section === 'stock'" class="flex gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
        <button v-for="tab in stockTabs" :key="tab.key" class="btn px-3 py-1.5 text-xs"
          :class="panel === tab.key ? 'bg-white shadow-sm dark:bg-dark-700' : 'text-gray-500'"
          :aria-pressed="panel === tab.key" @click="switchPanel(tab.key)">{{ tab.label }} {{ tab.count }}</button>
      </div>
      <input v-model.trim="search" class="input !w-64" type="search"
        :placeholder="section === 'orders' ? '商家或订单号' : section === 'quality' ? '商家名称' : '商家、账号名或邮箱'" />
      <input v-if="section === 'orders' && !inTrash" v-model="month" type="month" aria-label="购入月份" class="input !w-auto" />
      <select v-if="!inTrash && (panel === 'orders' || panel === 'stock')" v-model="kind" class="input !w-auto" aria-label="商品类别">
        <option value="">全部商品</option><option value="account">账号</option><option value="phone">接码</option>
      </select>
      <select v-if="filters.length" v-model="status" class="input !w-auto" aria-label="状态">
        <option value="">全部状态</option>
        <option v-for="f in filters" :key="f" :value="f">{{ f === 'pending' ? '待交付' : f === 'ready' ? '待登录 / 可用' : names[f] }}</option>
      </select>
      <button v-if="filterOrder || merchant" class="btn btn-secondary" @click="go(section)">
        清除{{ filterOrder ? '批次 #' + filterOrder : '商家' }}筛选 ×
      </button>
      <span v-if="panel === 'stock' && books" class="text-xs text-gray-500">待登录 {{ awaitingLogin }} 个</span>
      <button v-if="panel === 'stock'" class="btn btn-secondary" @click="materialsOpen = true">补充登录资料</button>
      <button v-if="panel === 'stock' && eligible.length" class="btn btn-primary"
        :disabled="busy || startingLogin !== undefined || !chosen.length" @click="startSelected">
        批量登录{{ chosen.length ? '（' + chosen.length + '）' : '' }}
      </button>
      <button v-if="panel === 'jobs' && pendingJobs.length" class="btn btn-primary" :disabled="busy || startingLogin !== undefined" @click="openQueue(pendingJobs)">
        继续批量登录（{{ pendingJobs.length }}）
      </button>
      <button class="btn btn-secondary ml-auto" :disabled="busy" @click="load()">刷新</button>
      <button v-if="section === 'orders'" class="btn btn-secondary" :disabled="deleting" @click="toggleTrash">
        {{ inTrash ? '返回我的采购' : '已删除（' + (books?.deleted_orders?.length ?? 0) + '）' }}
      </button>
      <button v-if="section === 'orders' && !inTrash" class="btn btn-primary" @click="registering = true">登记采购</button>
    </div>
    <p v-if="error" role="alert" class="text-rose-600">{{ error }}</p>
    <p v-if="!books && !error">读取中…</p>
    <template v-if="books">
      <template v-if="inTrash">
        <p class="text-xs text-gray-500">已删除的采购暂不计入库存、支出和商家统计。恢复后保留原来的交付内容和登记时间。</p>
        <article v-for="o in deletedOrders" :key="o.id" class="card flex flex-wrap items-center gap-4 p-4">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-3">
              <b>#{{ o.id }} · {{ o.shop }}</b>
              <span class="badge">{{ names[o.product] }} × {{ o.quantity }}</span>
              <span>实付 {{ money(o.paid, o.currency) }}</span>
            </div>
            <p class="mt-2 break-words text-xs text-gray-500">{{ o.title }} · {{ o.status === 'recorded' ? '购入于' : '登记于' }} {{ dateTime(o.paid_at || o.created_at) }} · 删除于 {{ dateTime(o.deleted_at) }}</p>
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
        <div v-if="orders.length" class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th>购入时间</th><th>商家</th><th>商品</th><th>商家单号</th>
                <th class="text-right">实付</th><th>库存</th><th class="text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="o in orders" :key="o.id">
                <td class="tabular-nums">{{ dateTime(purchasedAt(o)) }}
                  <small v-if="!o.paid_at">下单时间</small>
                </td>
                <td>
                  <button @click="go('orders', undefined, o.merchant_id)">{{ o.shop }}</button>
                  <small v-if="o.platform !== 'manual'">{{ o.platform }}</small>
                </td>
                <td :title="o.title">
                  <a v-if="o.url" :href="o.url" target="_blank" rel="noopener noreferrer" class="hover:underline">{{ names[o.product] }} × {{ o.quantity }} ↗</a>
                  <span v-else>{{ names[o.product] }} × {{ o.quantity }}</span>
                </td>
                <td class="tabular-nums">{{ o.merchant_order || '—' }}
                  <small><a :href="'/usage?view=activity&order=' + o.id" target="_blank" rel="noopener" class="hover:underline">#{{ o.id }} · 日志</a></small>
                </td>
                <td class="text-right font-medium tabular-nums">{{ money(o.paid, o.currency) }}</td>
                <td>
                  <button v-if="o.delivered" @click="go('stock', o.id)">入库 {{ o.delivered }} · 已用 {{ o.used }}</button>
                  <span v-else class="text-xs text-gray-500">{{ names[o.status] }}</span>
                </td>
                <td class="space-x-3 text-right">
                  <button v-if="paymentByOrder.has(o.id)" @click="edit = { action: 'correct', order: o, cash: paymentByOrder.get(o.id) }">更正</button>
                  <button v-if="o.product === 'account' && ready(o.id)" @click="edit = { action: 'reserve', order: o }">登录任务</button>
                  <button v-if="['paid', 'partial'].includes(o.status)" @click="edit = { action: 'deliver', order: o }">入库</button>
                  <button class="delete-purchase" :disabled="busy || deleting" @click="changePurchase('delete_purchase', o)">删除</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <template v-else-if="panel === 'stock'">
        <div class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th class="w-8">
                  <input type="checkbox" aria-label="全选当前筛选中的待登录账号" :disabled="!eligible.length || startingLogin !== undefined"
                    :checked="eligible.length > 0 && chosen.length === eligible.length"
                    :indeterminate="chosen.length > 0 && chosen.length < eligible.length"
                    @change="selectVisible(($event.target as HTMLInputElement).checked)" />
                </th>
                <th>批次 / 序号</th>
                <th>商家</th>
                <th>账号 / 接码</th>
                <th>状态</th>
                <th>入库时间</th>
                <th>成本</th>
                <th>关联账号</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="s in stock" :key="s.id" :class="{ 'bg-primary-50 dark:bg-primary-950/30': chosen.includes(s.id) }">
                <td><input v-if="canLogin(s)" v-model="selected" type="checkbox" :value="s.id"
                  :disabled="startingLogin !== undefined" :aria-label="'选择 ' + (s.suggested_name || s.label || s.id)" /></td>
                <td>
                  <button @click="go('orders', s.order_id)">#{{ s.order_id }} - {{ s.ordinal }}</button
                  ><small v-if="s.replacement_for">补发自库存 #{{ s.replacement_for }}</small
                  ><small>库存 #{{ s.id }}</small>
                </td>
                <td>{{ s.shop }}</td>
                <td>
                  {{ s.suggested_name || names[s.product] }}<small v-if="s.label">{{ s.label }}</small>
                  <button v-if="books.delivery_units?.[s.id]" class="ml-2 text-xs" @click="viewItem(s.id)">查看交付</button>
                </td>
                <td>
                  {{ stockState(s) }}
                  <small v-if="s.phone_verified">已接码</small>
                  <small v-if="chargeJobs.has(s.id) && !s.account_id">
                    {{ chargeJobs.get(s.id)?.status === 'skipped' ? '未关联账号' : '等待原任务完成' }}
                  </small>
                </td>
                <td>{{ dateTime(s.delivered_at) }}</td>
                <td class="tabular-nums">
                  <strong>{{ money(s.total_cost ?? s.cost, s.currency) }}</strong>
                  <small v-if="s.phone_cost">购号 {{ money(s.cost, s.currency) }} ＋ 接码 {{ money(s.phone_cost, s.currency) }}</small>
                  <button v-for="id in s.phone_orders" :key="id" class="mr-1 text-xs" @click="go('orders', id)">接码单 #{{ id }}</button>
                </td>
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
                  <button v-if="canLogin(s)"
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
      <template v-else-if="panel === 'jobs'">
        <p class="text-xs text-gray-500">
          登录在后台逐个执行，关闭页面后仍会继续。需要短信或真人验证的账号会停止并显示原因。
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
                  {{ j.reason === 'account_deleted' ? '已删除' : j.unit_id && j.status === 'checking' ? names[j.phase || 'login_start'] || '登录中' : names[j.status] }}
                  <small v-if="j.reason !== 'account_deleted'">{{ names[j.reason] || j.reason }}</small>
                  <small v-if="j.retry_at">自动重试 {{ dateTime(j.retry_at) }}</small>
                </td>
                <td>
                  <div v-for="h in holds(j.id)" :key="h.id" class="space-x-2">
                    <span>#{{ h.unit_id }} · {{ names[h.state] }}</span>
                    <span v-if="h.state === 'uncertain' && unit(h.unit_id)?.state === 'expired'">权益已过期</span>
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
                    v-if="j.unit_id && j.status === 'waiting' && !hasHold(j.id) && !unit(j.unit_id)?.phone_verified"
                    @click="edit = { action: 'hold_phone', job: j }"
                  >
                    预留一份
                  </button>
                  <span v-else-if="!holds(j.id).length">{{ unit(j.unit_id)?.phone_verified ? '已接码' : '—' }}</span>
                </td>
                <td>{{ dateTime(j.updated_at) }}</td>
                <td class="space-x-3">
                  <template v-if="j.status === 'waiting' && j.unit_id">
                    <button @click="openQueue([j])">登录</button>
                    <button v-if="batchFor(j).length > 1" @click="openQueue(batchFor(j))">继续本批</button>
                    <button @click="edit = { action: 'bind', job: j, stock: unit(j.unit_id) }">
                      关联已有
                    </button>
                  </template>
                  <button v-if="j.status === 'waiting' && j.account_id" @click="reauth(j)">重新授权</button>
                  <button v-if="j.status === 'failed'" @click="changeJob('retry', j)">重试失败项</button>
                  <button v-if="j.status === 'paused'" @click="changeJob('resume', j)">继续</button>
                  <button
                    v-if="['waiting', 'login', 'renew', 'verify'].includes(j.status)"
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
      <MerchantQuality
        v-else-if="section === 'quality'"
        :books="books"
        :search="search"
        @filter="go('orders', undefined, $event)"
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
        将永久删除本笔库存、交付内容和实付记录，无法撤销。
        已添加的账号和其他采购会保留。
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
    <BaseDialog v-if="materialsOpen" show title="补充登录资料" @close="closeMaterials">
      <p class="mb-3 text-sm text-gray-500">每行填写邮箱----密码----2FA，按邮箱对应待登录库存。订单和原名称会保留。</p>
      <textarea v-model="materialsContent" class="input min-h-48 w-full font-mono text-sm" spellcheck="false" autocomplete="off" placeholder="邮箱----密码----2FA" />
      <template #footer>
        <button class="btn btn-secondary" :disabled="savingMaterials" @click="closeMaterials">取消</button>
        <button class="btn btn-primary" :disabled="savingMaterials || !materialsContent.trim()" @click="saveMaterials">{{ savingMaterials ? '保存中…' : '保存' }}</button>
      </template>
    </BaseDialog>
    <BookAction v-if="edit" :edit="edit" :books="books" @close="edit = undefined" @saved="saved" />
    <AccountReview v-if="review" :account="review" @close="review = undefined" />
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
import { computed, onMounted, ref, defineAsyncComponent, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import {
  bookAPI,
  phoneDelivery, phoneReason,
  dateTime,
  money,
  names,
  type Books,
  type DeletedOrder,
  type Edit,
  type Hold,
  type Job,
  type Order,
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
import { purchaseMonth, purchaseSummary } from './checkout'
import MerchantQuality from './MerchantQuality.vue'
import AccountReview from '@/components/account/AccountReview.vue'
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
  reAuthJob = ref<number>(),
  reAuthAccount = ref<Account | null>(null)
const search = ref(''),
  status = ref(''),
  kind = ref(''),
  month = ref('')
const busy = ref(false),
  error = ref('')
const panel = computed(() => props.section === 'stock' && route.query.panel === 'jobs' ? 'jobs' : props.section)
const stockTabs = computed(() => [
  { key: 'stock', label: '库存', count: books.value?.stock.length ?? 0 },
  { key: 'jobs', label: '登录任务', count: books.value?.jobs.length ?? 0 }
] as const)
const filters = computed(() => {
  if (panel.value === 'jobs') return ['login', 'waiting', 'account_deleted', 'uncertain', 'phone_pending', 'failed', 'paused', 'renew', 'checking', 'verify', 'done', 'skipped']
  if (panel.value === 'stock') return ['ready', 'reserved', 'used', 'pending', 'expired', 'void']
  return []
})
const filterOrder = computed(() => Number(route.query.order) || 0)
const merchant = computed(() => Number(route.query.merchant) || 0)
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
const chargeJobs = computed(() => {
  const jobsById = new Map(books.value?.jobs.map(j => [j.id, j]))
  return new Map(books.value?.holds.filter(h => h.state === 'used').map(h => [h.unit_id, jobsById.get(h.job_id)]))
})
const pendingDelivery = (h: Hold) => h.state === 'used' && reviewsByHold.value.get(h.id)?.[0].delivery !== 'received'
const holdsByJob = computed(() => byId(books.value?.holds ?? [], (h) => h.job_id))
const paymentByOrder = computed(() => new Map(books.value?.cash.map(c => [c.order_id, c])))
const orderById = computed(() => new Map(books.value?.orders.map(o => [o.id, o])))
const purchasedAt = (o: Order) => o.paid_at || paymentByOrder.value.get(o.id)?.occurred_at || o.created_at
const holds = (id: number) => holdsByJob.value.get(id) || []
const hasHold = (id: number) => holds(id).some((h) => h.state === 'reserved' || h.state === 'uncertain')
const readyByOrder = computed(() => byId(books.value?.stock.filter(s => s.state === 'ready') ?? [], s => s.order_id))
const ready = (order: number) => readyByOrder.value.get(order)?.length ?? 0
const linked = (id: number) =>
  (!filterOrder.value || filterOrder.value === id) &&
  (!merchant.value || orderById.value.get(id)?.merchant_id === merchant.value)
const matchingOrders = computed(() => books.value?.orders.filter(o =>
  linked(o.id) && (!kind.value || kind.value === o.product) &&
  match.value(o.shop, o.platform, String(o.id), o.merchant_order || '')
).sort((a, b) => Date.parse(purchasedAt(b)) - Date.parse(purchasedAt(a)) || b.id - a.id) ?? [])
const orders = computed(() => matchingOrders.value.filter(o => !month.value || purchaseMonth(purchasedAt(o)) === month.value))
const spendCards = computed(() => {
  const all = purchaseSummary(orders.value)
  const thisMonth = purchaseMonth(new Date().toISOString())
  const current = purchaseSummary(matchingOrders.value.filter(o => purchaseMonth(purchasedAt(o)) === thisMonth))
  return [
    { label: '本月消费', count: current.count + ' 笔', totals: current.totals },
    { label: month.value ? month.value + ' 消费' : '累计消费', count: all.count + ' 笔', totals: all.totals },
    { label: '账号消费', count: '账号 ' + all.accounts + ' 个', totals: all.accountTotals },
    { label: '接码消费', count: '接码 ' + all.phones + ' 份', totals: all.phoneTotals }
  ]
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
          s.suggested_name || '',
          orderById.value.get(s.order_id)?.merchant_order || '',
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
          j.status === status.value || j.reason === status.value ||
          (status.value === 'phone_pending' && holds(j.id).some(pendingDelivery)) ||
          (status.value === 'uncertain' && holds(j.id).some((h) => h.state === 'uncertain'))) &&
        match.value(
          j.proposed_name,
          unit(j.unit_id)?.shop || '',
          owner(j.account_id)?.email || '',
          owner(j.account_id)?.name || '',
          unit(j.unit_id)?.label || '',
          String(j.id),
          ...holds(j.id).flatMap((h) => [String(h.unit_id), reviewsByHold.value.get(h.id)?.[0].service_ref || ''])
        )
    ) || []
)
const awaitingLogin = computed(() => eligible.value.length)
const deletedByUnit = computed(() => new Set(books.value?.jobs.filter(j => j.reason === 'account_deleted' && j.unit_id).map(j => j.unit_id)))
function stockState(s: Stock) {
  if (s.state === 'pending') return '待交付'
  if (deletedByUnit.value.has(s.id) || owner(s.account_id)?.upstream_at) return '已删除'
  if (s.product === 'account') {
    if (s.state === 'ready') return '待登录'
    if (s.state === 'reserved') {
      const job = books.value?.jobs.find(j => j.unit_id === s.id && !['done', 'skipped'].includes(j.status))
      if (job) return job.status === 'checking' ? names[job.phase || 'login_start'] || '登录中' : names[job.status]
    }
    if (s.state === 'used' && s.account_id) return '已关联'
  }
  return names[s.state]
}
const empty = computed(() => {
  if (panel.value === 'orders') return !orders.value.length
  if (panel.value === 'stock') return !stock.value.length
  if (panel.value === 'jobs') return !jobs.value.length
  return false
})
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
async function recorded(id: number) {
  registering.value = false
  search.value = status.value = ''
  await router.replace({ query: purchaseDestination(id) })
  app.showSuccess('采购已入库')
}

const inTrash = computed(() => props.section === 'orders' && route.query.deleted === '1')
const deletedOrders = computed(() => books.value?.deleted_orders?.filter(o =>
  match.value(o.shop, o.platform, String(o.id), o.title, o.merchant_order || '')) ?? [])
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
  .filter(job => job.unit_id && ['waiting', 'paused', 'failed'].includes(job.status)).map(job => [job.unit_id, job])))
const materialsOpen = ref(false), materialsContent = ref(''), savingMaterials = ref(false)
function closeMaterials() {
  if (savingMaterials.value) return
  materialsOpen.value = false
  materialsContent.value = ''
}
async function saveMaterials() {
  savingMaterials.value = true
  try {
    const result = await bookAPI.save('login_material', { content: materialsContent.value })
    app.showSuccess('已保存 ' + result + ' 份登录资料')
    materialsOpen.value = false
    materialsContent.value = ''
    await load()
  } catch (e) {
    app.showError((e as Error).message || '保存失败')
  } finally {
    savingMaterials.value = false
  }
}
const selected = ref<number[]>([])
const startingLogin = ref<number>()
const canLogin = (s: Stock) => s.product === 'account' &&
  (s.state === 'ready' || (s.state === 'reserved' && waitingByUnit.value.has(s.id)))
const eligible = computed(() => stock.value.filter(canLogin))
const chosen = computed(() => eligible.value.filter(s => selected.value.includes(s.id)).map(s => s.id))
const pendingJobs = computed(() => jobs.value.filter(j => ['waiting', 'paused'].includes(j.status) && j.unit_id).sort((a, b) => a.id - b.id))
const batchFor = (j: Job) => j.batch_id ? pendingJobs.value.filter(item => item.batch_id === j.batch_id) : [j]
watch([search, status, kind, panel, filterOrder, merchant], () => { selected.value = [] })
function selectVisible(on: boolean) {
  selected.value = on ? eligible.value.map(s => s.id) : []
}
async function openQueue(list: Job[]) {
  const units = list.flatMap(j => unit(j.unit_id) ?? [])
  await beginLogins(units)
}
function loginFromStock(item: Stock) {
  return beginLogins([item])
}
function startSelected() {
  return beginLogins(eligible.value.filter(s => selected.value.includes(s.id)))
}
async function beginLogins(items: Stock[]) {
  if (startingLogin.value !== undefined || !items.length) return
  if (items.some(s => !books.value?.delivery_units?.[s.id])) {
    materialsOpen.value = true
    app.showInfo('请先补充所选账号的登录资料')
    return
  }
  startingLogin.value = items[0].id
  try {
    const ids = items.filter(s => s.state === 'ready').map(s => s.id)
    if (ids.length) await bookAPI.save('reserve', { unit_ids: ids, quantity: ids.length })
    await bookAPI.save('login', { unit_ids: items.map(s => s.id) })
    selected.value = []
    app.showSuccess('已加入后台登录队列')
    switchPanel('jobs')
    await load()
  } catch (e) {
    app.showError((e as Error).message || '无法启动登录')
    await load()
  } finally {
    startingLogin.value = undefined
  }
}
function go(view: string, order?: number, merchantId?: number) {
  void router.replace({ query: { view, order, merchant: merchantId } })
}
function switchPanel(next: 'stock' | 'jobs') {
  status.value = search.value = kind.value = ''
  void router.replace({ query: { view: 'stock', panel: next === 'jobs' ? 'jobs' : undefined } })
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
  if (action === 'reserve') {
    await load()
    switchPanel('jobs')
    return
  }
  if (action === 'deliver') status.value = ''
  await load()
}
async function changeJob(action: string, j: Job) {
  try {
    if (j.unit_id && ['resume', 'retry'].includes(action)) {
      await bookAPI.save('login', { unit_ids: [j.unit_id] })
    } else {
      await bookAPI.save(action, { job_id: j.id })
    }
    await load()
  } catch (e) {
    app.showError((e as Error).message)
  }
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
onMounted(load)
useIntervalFn(() => {
  if (
    (panel.value === 'jobs' || panel.value === 'stock' && books.value?.jobs.some(j => j.unit_id && ['login', 'checking'].includes(j.status))) &&
    !busy.value &&
    !document.hidden &&
    !edit.value &&
    !materialsOpen.value &&
    !reAuthAccount.value
  )
    void load()
}, 3000)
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
  padding: 10px 12px;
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
</style>
