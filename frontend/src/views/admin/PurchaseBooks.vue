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
      <input v-model.trim="search" class="input !w-64" type="search"
        :placeholder="section === 'orders' ? '商家或订单号' : section === 'quality' ? '商家名称' : '商家、账号名或邮箱'" />
      <DateRangePicker v-if="section === 'orders' && !inTrash" v-bind="period" allow-all @change="period = $event" />
      <select v-if="!inTrash && (section === 'orders' || (section === 'stock' && showProducts))" v-model="kind" class="input !w-auto" aria-label="商品类别">
        <option value="">全部商品</option><option value="account">账号</option><option value="phone">接码</option>
      </select>
      <div v-if="section === 'stock' && filters.length > 1" role="group" aria-label="库存状态"
        class="flex flex-wrap gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
        <button v-for="f in filters" :key="f.key" class="btn px-2.5 py-1.5 text-xs"
          :class="status === f.key ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500 dark:text-gray-400'"
          :aria-pressed="status === f.key" @click="status = f.key">{{ f.label }} <span class="ml-1 tabular-nums">{{ f.count }}</span></button>
      </div>
      <button v-if="filterOrder || merchant" class="btn btn-secondary" @click="go(section)">
        清除{{ filterOrder ? '批次 #' + filterOrder : '商家' }}筛选 ×
      </button>
      <template v-if="section === 'stock' && eligible.length">
        <button v-if="missingMaterials" class="btn btn-secondary" @click="materialsOpen = true">补充登录资料</button>
        <button class="btn btn-primary" :disabled="busy || startingLogin !== undefined || !chosen.length" @click="startSelected">
          批量登录{{ chosen.length ? '（' + chosen.length + '）' : '' }}
        </button>
      </template>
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
                  <button v-if="o.product === 'account' && ready(o.id)" @click="go('stock', o.id)">去登录</button>
                  <button v-if="['paid', 'partial'].includes(o.status)" @click="edit = { action: 'deliver', order: o }">入库</button>
                  <button class="delete-purchase" :disabled="busy || deleting" @click="changePurchase('delete_purchase', o)">删除</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
      <template v-else-if="section === 'stock'">
        <div v-if="stock.length" class="card overflow-auto">
          <table>
            <thead>
              <tr>
                <th v-if="eligible.length" class="w-8">
                  <input type="checkbox" aria-label="全选当前筛选中的待登录账号" :disabled="startingLogin !== undefined"
                    :checked="chosen.length === eligible.length" :indeterminate="chosen.length > 0 && chosen.length < eligible.length"
                    @change="selectVisible(($event.target as HTMLInputElement).checked)" />
                </th>
                <th>{{ stockHeading }}</th>
                <th>商家 / 批次</th>
                <th>状态</th>
                <th>入库时间</th>
                <th class="text-right">成本</th>
                <th class="text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="{ item: s, person, name, label, job, state, tasks } in stock" :key="s.id">
                <tr :class="{ 'bg-primary-50 dark:bg-primary-950/30': chosen.includes(s.id) }">
                  <td v-if="eligible.length"><input v-if="canLogin(s)" v-model="selected" type="checkbox" :value="s.id"
                    :disabled="startingLogin !== undefined" :aria-label="'选择 ' + (s.suggested_name || s.label || s.id)" /></td>
                  <td>
                    <button v-if="person" class="font-medium" @click="review = person">{{ name }}</button>
                    <span v-else class="font-medium">{{ name }}</span>
                    <small v-if="label && label !== name" class="max-w-72 truncate" :title="label">{{ label }}</small>
                  </td>
                  <td>{{ s.shop }}<small><button @click="go('orders', s.order_id)">#{{ s.order_id }} · 第 {{ s.ordinal }} 份</button></small></td>
                  <td>
                    <span class="inline-flex items-center gap-1.5 font-medium" :class="statusColor(state)"
                      :title="s.used_at ? '关联于 ' + dateTime(s.used_at) : undefined">
                      <span class="h-1.5 w-1.5 rounded-full bg-current"></span>{{ inventoryLabels[state] || names[state] }}
                    </span>
                    <small v-if="job && state === 'processing'">{{ names[job.phase || job.status] || names[job.status] }}</small>
                    <small v-else-if="job?.reason && job.status !== 'done' && ['failed', 'verification', 'banned', 'reauth'].includes(state)"
                      class="max-w-52 truncate" :title="names[job.reason] || job.reason">{{ names[job.reason] || job.reason }}</small>
                    <small v-else-if="s.phone_verified && !s.account_id">已接码</small>
                    <small v-if="job?.retry_at">自动重试 {{ dateTime(job.retry_at) }}</small>
                    <small v-if="chargeJobs.has(s.id) && !s.account_id">
                      {{ chargeJobs.get(s.id)?.status === 'skipped' ? '未关联账号' : '等待原任务完成' }}
                    </small>
                  </td>
                  <td class="tabular-nums">{{ dateTime(s.delivered_at) }}</td>
                  <td class="text-right tabular-nums">
                    <strong>{{ money(s.total_cost ?? s.cost, s.currency) }}</strong>
                    <small v-if="s.phone_cost">购号 {{ money(s.cost, s.currency) }} ＋ 接码 {{ money(s.phone_cost, s.currency) }}</small>
                  </td>
                  <td class="space-x-3 text-right">
                    <button v-if="canLogin(s)" :disabled="busy || startingLogin !== undefined" @click="loginFromStock(s)">
                      {{ startingLogin === s.id ? '提交中…' : job?.status === 'failed' ? '重试' : job?.status === 'paused' ? '继续' : '登录' }}
                    </button>
                    <button v-if="s.product === 'phone' && s.state === 'ready'" @click="edit = { action: 'consume', stock: s }">登记消耗</button>
                    <button v-if="job && !job.unit_id && job.status === 'waiting'" @click="reauth(job)">重新授权</button>
                    <button v-if="job && !job.unit_id && ['failed', 'paused'].includes(job.status)" @click="changeJob(job.status === 'failed' ? 'retry' : 'resume', job)">{{ job.status === 'failed' ? '重试' : '继续' }}</button>
                    <button v-if="job && ['login', 'renew', 'verify'].includes(job.status)" @click="changeJob('pause', job)">暂停</button>
                    <button v-if="books.delivery_units?.[s.id]" @click="viewItem(s.id)">查看交付</button>
                    <a v-if="job" :href="'/usage?view=activity&job=' + job.id" target="_blank" rel="noopener"
                      class="text-primary-600 hover:underline dark:text-primary-400">日志</a>
                    <button :aria-expanded="expanded === s.id" @click="expanded = expanded === s.id ? undefined : s.id">{{ expanded === s.id ? '收起' : '更多' }}</button>
                  </td>
                </tr>
                <tr v-if="expanded === s.id" class="bg-gray-50 dark:bg-dark-800">
                  <td :colspan="eligible.length ? 7 : 6">
                    <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
                      <span>库存 #{{ s.id }}</span>
                      <span v-if="s.used_at">{{ s.product === 'account' ? '关联' : '使用' }}时间 {{ dateTime(s.used_at) }}</span>
                      <button v-for="id in s.phone_orders" :key="id" @click="go('orders', id)">接码单 #{{ id }}</button>
                      <button v-if="s.state === 'used' && !s.void_at && (s.account_id || chargeJobs.get(s.id)?.status === 'skipped')"
                        @click="edit = { action: 'rebind', stock: s }">{{ s.account_id ? '更正归属' : '补记归属' }}</button>
                      <button v-if="s.product === 'account' && (s.state === 'ready' || job?.status === 'waiting' && job.unit_id)"
                        @click="edit = { action: 'bind', stock: s, job: s.state === 'reserved' ? job : undefined }">关联已有</button>
                      <button v-if="canLogin(s)" @click="materialsOpen = true">补充登录资料</button>
                    </div>
                    <div v-for="j in tasks" :key="j.id" class="mt-2 flex flex-wrap items-center gap-3 text-xs">
                      <a class="text-primary-600 hover:underline" :href="'/usage?view=activity&job=' + j.id" target="_blank" rel="noopener">
                        {{ j.unit_id ? '库存登录' : '重新授权' }} #{{ j.id }}</a>
                      <span>{{ names[j.phase || ''] || names[j.status] }} · {{ dateTime(j.updated_at) }}</span>
                      <span v-if="j.status !== 'done' && j.reason && j.reason !== 'verified'">{{ names[j.reason] || j.reason }}</span>
                      <button v-if="j.status === 'waiting'" @click="changeJob('pause', j)">暂停</button>
                      <button v-if="!['done', 'skipped', 'checking'].includes(j.status)" @click="changeJob('skip', j)">跳过并释放</button>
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
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
        <details v-if="standalone.length" class="card px-4 py-3 text-xs">
          <summary class="cursor-pointer">未关联库存的授权记录（{{ standalone.length }}）</summary>
          <div v-for="j in standalone" :key="j.id" class="mt-3 flex items-center gap-4">
            <button v-if="owner(j.account_id)" @click="review = owner(j.account_id)">{{ owner(j.account_id)?.name }}</button>
            <span v-else>{{ j.proposed_name || '#' + j.id }}</span>
            <span>{{ names[jobIssue(j) || j.status] }}</span>
            <span v-if="j.reason">{{ names[j.reason] || j.reason }}</span>
            <span>{{ dateTime(j.updated_at) }}</span>
            <button v-if="j.status === 'waiting' && j.account_id" @click="reauth(j)">重新授权</button>
            <button v-if="j.status === 'failed'" @click="changeJob('retry', j)">重试</button>
            <button v-if="j.status === 'paused'" @click="changeJob('resume', j)">继续</button>
            <button v-if="['waiting', 'renew', 'verify'].includes(j.status)" @click="changeJob('pause', j)">暂停</button>
            <button v-if="!['done', 'skipped', 'checking'].includes(j.status)" @click="changeJob('skip', j)">跳过</button>
            <a class="ml-auto text-primary-600 hover:underline" :href="'/usage?view=activity&job=' + j.id" target="_blank" rel="noopener">日志</a>
          </div>
        </details>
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
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import { dateRange, rangeBounds } from '@/utils/dateRange'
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
  type Job,
  type Order,
  type Stock,
  type Owner
} from '@/api/purchaseBook'
import { adminAPI } from '@/api/admin'
import type { Account } from '@/types'
import { inventoryJobs, inventoryLabels, inventoryStatus } from './inventory'
import { jobIssue } from '@/utils/accountOverview'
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
  period = ref(dateRange('all'))
const busy = ref(false),
  error = ref('')
const expanded = ref<number>()
const jobs = computed(() => books.value ? inventoryJobs(books.value) : { byUnit: new Map<number, Job[]>(), standalone: [] as Job[] })
const filterOrder = computed(() => Number(route.query.order) || 0)
const merchant = computed(() => Number(route.query.merchant) || 0)
const match = computed(() => nameMatcher(search.value))
const owners = computed(() => new Map(books.value?.accounts.map(a => [a.id, a])))
const owner = (id: number | null) => id ? owners.value.get(id) : undefined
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
const orders = computed(() => {
  const { from, to } = rangeBounds(period.value)
  if (!from) return matchingOrders.value
  const start = Date.parse(from), end = Date.parse(to)
  return matchingOrders.value.filter(o => {
    const time = Date.parse(purchasedAt(o))
    return time >= start && time < end
  })
})
const spendCards = computed(() => {
  const all = purchaseSummary(orders.value)
  const thisMonth = purchaseMonth(new Date().toISOString())
  const current = purchaseSummary(matchingOrders.value.filter(o => purchaseMonth(purchasedAt(o)) === thisMonth))
  return [
    { label: '本月消费', count: current.count + ' 笔', totals: current.totals },
    { label: period.value.preset === 'all' ? '累计消费' : '区间消费', count: all.count + ' 笔', totals: all.totals },
    { label: '账号消费', count: '账号 ' + all.accounts + ' 个', totals: all.accountTotals },
    { label: '接码消费', count: '接码 ' + all.phones + ' 份', totals: all.phoneTotals }
  ]
})
const showProducts = computed(() => new Set(books.value?.stock.map(s => s.product)).size > 1)
const matchingStock = computed(() => (books.value?.stock ?? []).filter(s =>
  linked(s.order_id) && (!kind.value || kind.value === s.product)
).map(item => {
  const person = owner(item.account_id)
  const tasks = jobs.value.byUnit.get(item.id) ?? []
  const job = tasks[0]
  const state = inventoryStatus(item, job, !!person?.upstream_at)
  const name = person?.name || item.suggested_name || job?.proposed_name ||
    (item.product === 'account' ? '账号' : '接码') + ' #' + item.id
  const label = person?.email || item.label
  return { item, person, name, label, tasks, job, state }
}).filter(({ item, person, job }) => match.value(
  item.shop, item.label, item.suggested_name || '', orderById.value.get(item.order_id)?.merchant_order || '',
  person?.name || '', person?.email || '', job?.proposed_name || '', String(item.order_id)
)))
const standalone = computed(() => filterOrder.value || merchant.value || kind.value || status.value ? [] :
  jobs.value.standalone.filter(j => match.value(j.proposed_name, owner(j.account_id)?.name || '', owner(j.account_id)?.email || '', String(j.id))))
const filters = computed(() => {
  const counts = new Map<string, number>()
  for (const { state } of matchingStock.value) counts.set(state, (counts.get(state) ?? 0) + 1)
  return [{ key: '', label: '全部', count: matchingStock.value.length },
    ...Object.entries(inventoryLabels).filter(([key]) => counts.has(key))
      .map(([key, label]) => ({ key, label, count: counts.get(key)! }))]
})
watch(filters, list => {
  if (status.value && !list.some(f => f.key === status.value)) status.value = ''
})
const stock = computed(() => matchingStock.value.filter(row => !status.value || row.state === status.value))
const stockHeading = computed(() => {
  const products = new Set(stock.value.map(row => row.item.product))
  return products.size > 1 ? '账号 / 接码' : products.has('phone') ? '接码' : '账号'
})
function statusColor(state: string) {
  if (['banned', 'failed'].includes(state)) return 'text-rose-600 dark:text-rose-400'
  if (['verification', 'reauth', 'paused'].includes(state)) return 'text-amber-700 dark:text-amber-400'
  if (['linked', 'ready'].includes(state)) return 'text-emerald-700 dark:text-emerald-400'
  return state === 'processing' ? 'text-primary-600' : 'text-gray-500'
}
const empty = computed(() => props.section === 'orders' ? !orders.value.length :
  props.section === 'stock' && !stock.value.length && !standalone.value.length)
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
const canLogin = (s: Stock) => {
  if (s.product !== 'account' || s.account_id) return false
  const job = jobs.value.byUnit.get(s.id)?.[0]
  return s.state === 'ready' || (s.state === 'reserved' && !!job && jobIssue(job) !== 'banned' &&
    ['waiting', 'paused', 'failed'].includes(job.status))
}
const eligible = computed(() => stock.value.map(row => row.item).filter(canLogin))
const missingMaterials = computed(() => eligible.value.some(s => !books.value?.delivery_units?.[s.id]))
const chosen = computed(() => eligible.value.filter(s => selected.value.includes(s.id)).map(s => s.id))
watch([search, status, kind, () => props.section, filterOrder, merchant], () => {
  selected.value = []
  expanded.value = undefined
})
watch(showProducts, visible => { if (props.section === 'stock' && !visible) kind.value = '' })
function selectVisible(on: boolean) {
  selected.value = on ? eligible.value.map(s => s.id) : []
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
    status.value = ''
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
  edit.value = undefined
  app.showSuccess('已保存')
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
    props.section === 'stock' && books.value?.jobs.some(j => ['login', 'checking', 'renew', 'verify'].includes(j.status)) &&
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
