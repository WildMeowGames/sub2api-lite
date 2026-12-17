<template>
  <AppLayout>
    <section class="space-y-4" :aria-busy="loading">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-2">
          <h2 class="mr-1 text-lg font-semibold text-gray-900 dark:text-white">ChatGPT Plus</h2>
          <span class="rounded-lg bg-primary-100 px-2 py-1 text-xs font-medium text-primary-800 dark:bg-primary-900/50 dark:text-primary-200">
            {{ t('procurement.category') }}
          </span>
          <span class="inline-flex items-center gap-1 text-xs text-gray-500 dark:text-gray-400">
            <Icon name="check" size="sm" />{{ t('procurement.filtered') }}
          </span>
        </div>
        <div class="flex flex-wrap items-center gap-3">
          <label class="flex cursor-pointer items-center gap-2 text-sm text-gray-600 dark:text-gray-300">
            <input v-model="inStockOnly" type="checkbox" class="accent-primary-600" />
            {{ t('procurement.inStockOnly') }}
          </label>
          <label class="relative">
            <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
            <input v-model="search" type="search" class="input w-64 pl-9" :placeholder="t('procurement.search')" :aria-label="t('procurement.search')" />
          </label>
          <button class="btn btn-primary" :disabled="loading" :title="t('procurement.refreshHint')" @click="load(0)">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading && !requestedOffset }" />
            {{ t('procurement.refresh') }}
          </button>
        </div>
      </div>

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
          <span v-if="generatedAt">{{ t('procurement.updated', { time: formatTime(generatedAt) }) }}</span>
          <a href="https://priceai.cc/products/chatgpt-plus?tags=account_unverified" target="_blank" rel="noopener noreferrer" class="external">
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
        <article v-for="shop in merchants" :key="shop.id" class="card min-w-0 px-4 py-3.5 hover:border-primary-300 dark:hover:border-primary-700">
          <header class="flex h-7 items-center gap-2">
            <span aria-hidden="true" class="grid h-7 w-7 shrink-0 place-items-center rounded-lg bg-primary-50 text-sm font-semibold text-primary-700 dark:bg-primary-900/50 dark:text-primary-300">
              {{ Array.from(shop.name)[0] }}
            </span>
            <h3 class="min-w-0 flex-1 truncate text-sm font-semibold text-gray-900 dark:text-gray-100" :title="shop.name">
              <a v-if="shop.url" :href="shop.url" target="_blank" rel="noopener noreferrer" class="hover:text-primary-600">
                {{ shop.name }} <Icon name="externalLink" size="xs" class="inline text-gray-400" />
              </a>
              <template v-else>{{ shop.name }}</template>
            </h3>
            <button v-if="shop.offers.length > 1" class="inline-flex items-center gap-1 rounded-lg bg-gray-100 px-2 py-1 text-xs text-gray-600 hover:text-primary-700 dark:bg-dark-700 dark:text-gray-200"
              :aria-expanded="expanded.has(shop.id)" @click="toggleShop(shop.id)">
              {{ expanded.has(shop.id) ? t('common.collapse') : t('procurement.seeAll', { count: shop.offers.length }) }}
              <Icon :name="expanded.has(shop.id) ? 'chevronUp' : 'chevronDown'" size="xs" />
            </button>
          </header>

          <div v-for="offer in expanded.has(shop.id) ? shop.offers : shop.offers.slice(0, 1)" :key="offer.id"
            class="mt-3 border-gray-100 dark:border-dark-700 [&+div]:border-t [&+div]:pt-3">
            <div class="flex items-center gap-2 tabular-nums">
              <strong class="text-xl font-semibold leading-6 text-gray-900 dark:text-white">{{ formatPrice(offer) }}</strong>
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
            <footer class="mt-2.5 flex h-5 items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
              <time :datetime="offer.sourceUpdatedAt || offer.capturedAt">
                {{ t('procurement.updated', { time: formatTime(offer.sourceUpdatedAt || offer.capturedAt) }) }}
              </time>
              <a v-if="offer.url" class="external" :href="offer.url" target="_blank" rel="noopener noreferrer">
                {{ t('procurement.view') }} <Icon name="externalLink" size="xs" />
              </a>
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
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { workspaceAPI, type ProcurementOffer } from '@/api/workspace'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { availability, groupMerchants } from './procurement'

const { t } = useI18n()
const search = ref('')
const inStockOnly = ref(false)
const offers = shallowRef<ProcurementOffer[]>([])
const total = ref(0)
const nextOffset = ref(0)
const requestedOffset = ref(0)
const generatedAt = ref('')
const loading = ref(false)
const loaded = ref(false)
const degraded = ref(false)
const error = ref('')
const expanded = ref(new Set<string>())
const merchants = computed(() => groupMerchants(offers.value, search.value, inStockOnly.value))
const hasMore = computed(() => nextOffset.value > 0 && nextOffset.value < total.value)

function resetFilters() {
  search.value = ''
  inStockOnly.value = false
}

function toggleShop(id: string) {
  if (expanded.value.has(id)) expanded.value.delete(id)
  else expanded.value.add(id)
}

function formatTime(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  const pad = (n: number) => String(n).padStart(2, '0')
  const time = pad(date.getHours()) + ':' + pad(date.getMinutes())
  if (date.toDateString() === new Date().toDateString()) return time
  return pad(date.getMonth() + 1) + '/' + pad(date.getDate()) + ' ' + time
}

function formatPrice(offer: ProcurementOffer) {
  if (offer.price == null) return '—'
  const unit = offer.currency === 'CNY' ? '¥' : offer.currency + ' '
  return unit + offer.price.toFixed(2)
}

function stockLabel(offer: ProcurementOffer) {
  const status = availability(offer)
  if (status === 'inStock' && offer.stockCount != null && offer.stockCount > 0) {
    return t('procurement.stock', { count: offer.stockCount })
  }
  return t('procurement.' + status)
}

async function load(offset: number) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  requestedOffset.value = offset
  try {
    const page = await workspaceAPI.offers(offset)
    // Prices can move between clicks. The next offset counts raw rows, including duplicates.
    const byId = new Map((offset ? offers.value : []).map(offer => [offer.id, offer]))
    for (const offer of page.offers) byId.set(offer.id, offer)
    offers.value = [...byId.values()]
    total.value = page.total
    nextOffset.value = page.offers.length === 30 ? offset + page.offers.length : 0
    generatedAt.value = page.generatedAt
    degraded.value = page.degraded || (offset > 0 && degraded.value)
    if (!offset) expanded.value.clear()
    loaded.value = true
  } catch (cause) {
    error.value = (cause as { status?: number }).status === 429 ? 'procurement.limited' : 'procurement.failed'
  } finally {
    loading.value = false
  }
}

onMounted(() => load(0))
</script>

<style scoped>
.merchant-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr));
  align-items: start;
  gap: 12px;
}

.external {
  @apply inline-flex items-center gap-1 font-medium text-primary-700 hover:underline dark:text-primary-400;
}
</style>
