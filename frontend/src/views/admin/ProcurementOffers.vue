<template>
  <section class="space-y-4" :aria-busy="loading">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <slot />
        <span class="inline-flex items-center gap-1 text-xs text-gray-500 dark:text-gray-400">
          <Icon name="check" size="sm" />{{ t('procurement.filtered') }}
        </span>
      </div>
      <div class="flex flex-wrap items-center gap-3">
        <label class="relative">
          <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
          <input v-model="search" type="search" class="input w-60 pl-9" :placeholder="t('procurement.search')" :aria-label="t('procurement.search')" />
        </label>
        <button class="btn btn-primary" :disabled="loading" :title="t('procurement.refreshHint')" @click="load(0, true)">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading && !requestedOffset }" />
          {{ t('procurement.refresh') }}
        </button>
      </div>
    </div>

    <ProcurementTrend v-if="loaded || error" class="card px-5 py-4" :product="product" :observed-at="observedAt" :interval-minutes="intervalMinutes" />
    <div v-if="historyFailed" role="alert" class="text-sm text-amber-700 dark:text-amber-300">{{ t('procurement.saveHistoryFailed') }}</div>

    <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
      <div class="flex items-center gap-3 tabular-nums" aria-live="polite">
        <template v-if="loaded">
          <strong class="text-sm font-semibold text-gray-800 dark:text-gray-100">{{ t('procurement.merchants', { count: merchants.length }) }}</strong>
          <span>{{ t('procurement.loaded', { count: offers.length, total }) }}</span>
          <span>{{ t('procurement.sorted') }}</span>
        </template>
        <span v-else-if="loading">{{ t('common.loading') }}</span>
      </div>
      <div class="flex items-center gap-2">
        <span v-if="observedAt || generatedAt">{{ t('procurement.updated', { time: formatTime(observedAt || generatedAt) }) }}</span>
        <a :href="sourceUrl" target="_blank" rel="noopener noreferrer" class="external">
          PriceAI <Icon name="externalLink" size="xs" />
        </a>
      </div>
    </div>

    <div v-if="error || degraded" role="alert" class="flex items-center gap-2 rounded-xl bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:bg-amber-900/30 dark:text-amber-200">
      <Icon name="exclamationTriangle" size="sm" />
      {{ t(error || 'procurement.degraded') }}
      <button v-if="error" class="ml-2 font-medium underline" @click="load(requestedOffset)">{{ t('procurement.retry') }}</button>
    </div>

    <div v-if="!loaded && loading" class="merchant-grid" aria-hidden="true">
      <div v-for="n in 8" :key="n" class="card h-44 animate-pulse"></div>
    </div>
    <div v-else-if="merchants.length" class="merchant-grid">
      <article v-for="shop in merchants" :key="shop.id" class="card min-w-0 px-4 py-3.5 transition-[opacity,filter]"
        :class="blocked.has(shop.id) ? 'grayscale opacity-50 hover:opacity-75' : 'hover:border-primary-300 dark:hover:border-primary-700'">
        <header class="flex h-7 items-center gap-1.5">
          <button type="button" class="shop-action -ml-1 hover:text-amber-500" :aria-pressed="favorites.has(shop.id)"
            :class="favorites.has(shop.id) ? 'text-amber-500' : 'text-gray-400'"
            :aria-label="t(favorites.has(shop.id) ? 'procurement.unfavorite' : 'procurement.favorite', { name: shop.name })"
            :title="t(favorites.has(shop.id) ? 'procurement.unfavorite' : 'procurement.favorite', { name: shop.name })"
            @click="toggleShopFlag(favorites, shop.id)">
            <Icon name="star" :class="{ 'fill-current': favorites.has(shop.id) }" />
          </button>
          <h3 class="min-w-0 flex-1 truncate text-sm font-semibold text-gray-900 dark:text-gray-100" :title="shop.name">
            <a v-if="shop.url" :href="shop.url" target="_blank" rel="noopener noreferrer" class="hover:text-primary-600">
              {{ shop.name }} <Icon name="externalLink" size="xs" class="inline text-gray-400" />
            </a>
            <template v-else>{{ shop.name }}</template>
          </h3>
          <button v-if="shop.offers.length > 1" class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-lg bg-gray-100 px-2 py-1 text-xs text-gray-600 hover:text-primary-700 dark:bg-dark-700 dark:text-gray-200"
            :aria-expanded="expanded.has(shop.id)" @click="toggleShopFlag(expanded, shop.id)">
            {{ expanded.has(shop.id) ? t('common.collapse') : t('procurement.seeAll', { count: shop.offers.length }) }}
            <Icon :name="expanded.has(shop.id) ? 'chevronUp' : 'chevronDown'" size="xs" />
          </button>
          <button type="button" class="shop-action hover:text-rose-600" :aria-pressed="blocked.has(shop.id)"
            :class="blocked.has(shop.id) ? 'bg-gray-200 text-gray-800 dark:bg-dark-600 dark:text-gray-100' : 'text-gray-400'"
            :aria-label="t(blocked.has(shop.id) ? 'procurement.unblock' : 'procurement.block', { name: shop.name })"
            :title="t(blocked.has(shop.id) ? 'procurement.unblock' : 'procurement.block', { name: shop.name })"
            @click="toggleShopFlag(blocked, shop.id)">
            <Icon name="ban" size="sm" :stroke-width="blocked.has(shop.id) ? 2.5 : 1.7" />
          </button>
        </header>
        <RouterLink v-if="summary.has(shop.id)" class="mt-1 block text-xs text-primary-600 hover:underline dark:text-primary-400"
          :to="{path:'/admin/procurement',query:{view:'orders',merchant:summary.get(shop.id)?.id}}">
          已购 {{ summary.get(shop.id)?.paid }} · {{ product === 'chatgpt-plus' ? '已启用' : '已消耗' }} {{ summary.get(shop.id)?.used }}
          <template v-if="product === 'chatgpt-plus'"> · 曾降智 {{ summary.get(shop.id)?.bad }} · 已移除 {{ summary.get(shop.id)?.removed }}</template>
        </RouterLink>

        <div v-for="offer in expanded.has(shop.id) ? shop.offers : shop.offers.slice(0, 1)" :key="offer.id"
          class="mt-3 border-gray-100 dark:border-dark-700 [&+div]:border-t [&+div]:pt-3">
          <div class="flex items-center gap-2 tabular-nums">
            <strong class="text-xl font-semibold leading-6 text-gray-900 dark:text-white">{{ formatQuote(offer.price, offer.currency) }}</strong>
            <span class="rounded-md px-1.5 py-0.5 text-xs font-medium"
              :class="availability(offer) === 'inStock'
                ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-300'">
              {{ stockLabel(offer) }}
            </span>
            <span v-if="offer.minOrderQuantity && offer.minOrderQuantity > 1" class="text-xs text-amber-700 dark:text-amber-300">
              {{ t('procurement.minimum', { count: offer.minOrderQuantity }) }}
            </span>
            <span v-else class="ml-auto truncate text-xs text-gray-500 dark:text-gray-400">{{ offer.platformSalesText }}</span>
          </div>
          <p class="mt-2 line-clamp-2 h-10 break-words text-[13px] leading-5 text-gray-600 dark:text-gray-300" :title="offer.sourceTitle">
            {{ offer.sourceTitle }}
          </p>
          <div class="mt-3 flex items-center gap-2">
            <a v-if="offer.url" :href="offer.url" target="_blank" rel="noopener noreferrer"
              class="btn btn-secondary btn-sm flex-1 justify-center">
              前往商品页 <Icon name="externalLink" size="xs" />
            </a>
            <button type="button" class="btn btn-primary btn-sm flex-1"
              @click="emit('register', offer)">登记采购</button>
          </div>
          <footer class="mt-2.5 flex items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
            <time :datetime="offer.sourceUpdatedAt || offer.capturedAt">
              {{ t('procurement.updated', { time: formatTime(offer.sourceUpdatedAt || offer.capturedAt) }) }}
            </time>
            <button v-if="offer.url" type="button" class="external ml-auto" @click="history = { shop: shop.name, offer }">
              {{ t('procurement.history') }}
            </button>
            <span>{{ offer.url.startsWith('https://wzyp.cn/') ? 'wzyp' : offer.url.startsWith('https://www.16688.') ? '16688' : '' }}</span>
          </footer>
        </div>
      </article>
    </div>
    <div v-else-if="loaded" class="card flex flex-col items-center gap-3 py-16 text-sm text-gray-500 dark:text-gray-400">
      <Icon name="shoppingBag" size="xl" />
      {{ offers.length ? t('procurement.noMatch') : t('procurement.empty') }}
      <button v-if="offers.length" class="external" @click="resetFilters">{{ t('procurement.reset') }}</button>
    </div>

    <div v-if="hasMore" class="flex justify-center pb-3">
      <button class="btn btn-secondary" :disabled="loading" @click="load(nextOffset)">
        <Icon v-if="loading && requestedOffset" name="refresh" size="sm" class="animate-spin" />
        <Icon v-else name="chevronDown" size="sm" />
        {{ t('procurement.more') }} ({{ offers.length }}/{{ total }})
      </button>
    </div>
    <p v-else-if="nextOffset > 300 && total > nextOffset" class="text-center text-xs text-gray-500">{{ t('procurement.limitReached') }}</p>
    <BaseDialog v-if="history" show width="wide" :title="history.shop" @close="history = null">
      <a class="external mb-4 text-sm" :href="history.offer.url" target="_blank" rel="noopener noreferrer">
        {{ history.offer.sourceTitle }} <Icon name="externalLink" size="xs" />
      </a>
      <ProcurementTrend :product="product" :link="history.offer.url" :observed-at="observedAt" :interval-minutes="intervalMinutes" />
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useStorage } from '@vueuse/core'
import { workspaceAPI, type ProcurementOffer, type ProcurementProduct } from '@/api/workspace'
import Icon from '@/components/icons/Icon.vue'
import { availability, formatQuote, groupMerchants } from './procurement'
import { sourceCounts } from './merchantQuality'
import { bookAPI } from '@/api/purchaseBook'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ProcurementTrend from './ProcurementTrend.vue'

const emit = defineEmits<{ register: [offer: ProcurementOffer] }>()
const props = defineProps<{
  product: ProcurementProduct
  sourceUrl: string
}>()
const { t } = useI18n()
const search = ref('')
const favoritesKey = 'procurement.' + props.product + '.favorites'
const favorites = useStorage(favoritesKey, new Set<string>())
if (props.product === 'openai-phone-verification') {
  // 旧版已保存过空收藏列表。只补一次默认商家，手动取消后不再添加。
  const seeded = useStorage(favoritesKey + '.seeded', false)
  if (!seeded.value) {
    favorites.value.add('ldxp-2xz9m71j') // 云智仓AI
    seeded.value = true
  }
}
// Seed once per product. An explicitly cleared set must stay empty on reload.
const blocked = useStorage('procurement.' + props.product + '.blocked', new Set([
  '16688-s654941', // 传统ai
  '16688-s902803', // 坤坤AI
  '16688-s402946', // 凌创-ai
  'ldxp-av20r3ge' // bend AI
]))
const offers = shallowRef<ProcurementOffer[]>([])
const total = ref(0)
const nextOffset = ref(0)
const requestedOffset = ref(0)
const generatedAt = ref('')
const observedAt = ref('')
const historyFailed = ref(false)
const history = shallowRef<{ shop: string; offer: ProcurementOffer } | null>(null)
let loadedThrough = 0
const loading = ref(false)
const intervalMinutes = useStorage('procurement.intervalMinutes', 10)
const loaded = ref(false)
const degraded = ref(false)
const error = ref('')
const expanded = ref(new Set<string>())
const merchants = computed(() => groupMerchants(offers.value, search.value))
const hasMore = computed(() => nextOffset.value > 0 && nextOffset.value <= 300 && nextOffset.value < total.value)

function resetFilters() {
  search.value = ''
}

function toggleShopFlag(set: Set<string>, id: string) {
  if (set.has(id)) set.delete(id)
  else set.add(id)
}

function formatTime(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  const pad = (n: number) => String(n).padStart(2, '0')
  const time = pad(date.getHours()) + ':' + pad(date.getMinutes())
  if (date.toDateString() === new Date().toDateString()) return time
  return pad(date.getMonth() + 1) + '/' + pad(date.getDate()) + ' ' + time
}

function stockLabel(offer: ProcurementOffer) {
  const status = availability(offer)
  if (status === 'inStock' && offer.stockCount != null && offer.stockCount > 0) {
    return t('procurement.stock', { count: offer.stockCount })
  }
  return t('procurement.' + status)
}

let active = false
let timer: number | undefined
function schedule() {
  window.clearTimeout(timer)
  if (!active) return
  const next = Date.parse(observedAt.value) + intervalMinutes.value * 60000 + 5000 - Date.now()
  const delay = !Number.isFinite(next) || degraded.value || error.value ? 60000 : Math.max(15000, next)
  timer = window.setTimeout(() => load(0), delay)
}

async function load(offset: number, manual = false) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  requestedOffset.value = offset
  try {
    const byId = new Map((offset ? offers.value : []).map(offer => [offer.id, offer]))
    const lastOffset = offset || Math.max(0, loadedThrough)
    let stale = offset > 0 && degraded.value
    let missed = offset > 0 && historyFailed.value
    let timestamp = observedAt.value
    let latest = generatedAt.value
    let count = total.value
    let current = offset
    let next = 0
    do {
      const page = await workspaceAPI.offers(props.product, current, manual)
      for (const offer of page.offers) byId.set(offer.id, offer)
      count = page.total
      if (!current) {
        intervalMinutes.value = page.intervalMinutes
        latest = page.generatedAt
        timestamp = page.observedAt
      }
      stale ||= page.degraded
      missed ||= !!page.historyFailed
      next = page.offers.length === 30 ? current + page.offers.length : 0
      if (!next || next >= count || next > lastOffset) break
      current = next
    } while (true)
    loadedThrough = current
    offers.value = [...byId.values()]
    total.value = count
    nextOffset.value = next
    generatedAt.value = latest
    observedAt.value = timestamp
    degraded.value = stale
    historyFailed.value = missed
    loaded.value = true
  } catch (cause) {
    error.value = (cause as { status?: number }).status === 429 ? 'procurement.limited' : 'procurement.failed'
  } finally {
    loading.value = false
    schedule()
  }
}

watch(intervalMinutes, schedule)

function stop() {
  active = false
  window.clearTimeout(timer)
}

const summary=shallowRef(new Map<string,{id:number;paid:number;used:number;bad:number;removed:number}>())
async function refreshSummary(){
  const books=await bookAPI.read()
  const rows=new Map<string,{id:number;paid:number;used:number;bad:number;removed:number}>()
  const product=props.product==='chatgpt-plus'?'account':'phone'
  for(const order of books.orders){
    if (order.paid == null || order.product !== product || order.platform === 'manual') continue
    const key=order.external_id
    if(!rows.has(key)){
      const counts = sourceCounts(books, books.stock.filter(s => s.merchant_id === order.merchant_id && s.product === product))
      rows.set(key,{id:order.merchant_id,paid:0,used:0,bad:counts.degraded,removed:counts.removed})
    }
    const row=rows.get(key)!
    row.paid+=order.quantity
    row.used+=order.used
  }
  summary.value=rows
}
onActivated(() => {
  active = true
  void refreshSummary().catch(()=>{summary.value=new Map()})
  if (!loaded.value || Date.now() - Date.parse(observedAt.value) >= intervalMinutes.value * 60000) load(0)
  else schedule()
})
onDeactivated(stop)
onBeforeUnmount(stop)
</script>

<style scoped>
.merchant-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr));
  align-items: start;
  gap: 12px;
}

.shop-action {
  @apply inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-gray-100 dark:hover:bg-dark-700;
}

.external {
  @apply inline-flex items-center gap-1 font-medium text-primary-700 hover:underline dark:text-primary-400;
}
</style>
