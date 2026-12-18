<template>
  <AppLayout>
    <nav class="mb-5 flex items-center gap-5 border-b border-gray-200 dark:border-dark-700" aria-label="采购管理">
      <button v-for="item in sections" :key="item[0]" class="border-b-2 px-1 pb-3 text-sm font-medium"
        :class="section===item[0]?'border-primary-600 text-primary-600 dark:text-primary-400':'border-transparent text-gray-500'"
        @click="router.replace({query:{view:item[0]}})">{{ item[1] }}</button>
    </nav>
    <WriteRecovery />
    <div v-if="section === 'market' && withId" class="card mb-4 flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
      <template v-if="withOrder">
        <b>同次采购 · #{{ withOrder.id }}</b>
        <span>{{ withOrder.shop }} · {{ names[withOrder.product] }} × {{ withOrder.quantity }}</span>
        <span class="text-xs text-gray-500">继续选择商品。各笔款项、交付和库存分别登记。</span>
      </template>
      <span v-else-if="linkError" role="alert" class="text-rose-600">{{ linkError }}</span>
      <span v-else>读取采购单…</span>
      <button class="ml-auto text-primary-600" @click="router.replace({ query: { view: 'orders', order: withId } })">返回原单</button>
      <button class="text-gray-500" @click="router.replace({ query: { product: active.id } })">改为单独采购</button>
    </div>
    <PurchaseBooks v-if="section!=='market'" :key="section" :section="section" />
    <KeepAlive v-else>
      <ProcurementOffers :key="active.id" :product="active.id" :source-url="active.url" @open-profile="profileOpen = true" @quote="quote=$event">
        <div role="group" :aria-label="t('nav.procurement')" class="inline-flex rounded-xl border border-gray-200 bg-white p-1 dark:border-dark-700 dark:bg-dark-800">
          <button v-for="item in products" :key="item.id" type="button" :aria-pressed="active.id === item.id"
            class="flex items-center gap-1.5 rounded-lg px-3 py-2 text-sm font-medium transition-colors"
            :class="active.id === item.id
              ? 'bg-primary-700 text-white dark:bg-primary-600'
              : 'text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700'"
            @click="selectProduct(item.id)">
            <Icon :name="item.icon" size="sm" />
            {{ t(item.label) }}
          </button>
        </div>
      </ProcurementOffers>
    </KeepAlive>
    <BookAction v-if="quote && (!withId || withOrder)" :edit="{action:'order',quote,withOrder}" :books="linkedBooks"
      @close="quote=undefined" @saved="showOrder" />
    <PurchaseProfileDialog v-if="profileOpen" @close="profileOpen = false" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { ProcurementProduct } from '@/api/workspace'
import { bookAPI, names, type Books, type Quote } from '@/api/purchaseBook'
import { purchaseSet } from './checkout'
import BookAction from './BookAction.vue'
import PurchaseBooks from './PurchaseBooks.vue'
import WriteRecovery from './WriteRecovery.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import ProcurementOffers from './ProcurementOffers.vue'
import PurchaseProfileDialog from './PurchaseProfileDialog.vue'

const profileOpen = ref(false)

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const quote=ref<Quote>()
const sections=[['market','市场报价'],['orders','我的采购'],['stock','库存'],['jobs','授权任务'],['cash','消费清单'],['quality','商家表现'],['removed','移除记录']] as const
const section=computed(()=>sections.find(s=>s[0]===route.query.view)?.[0]??'market')
const withId = computed(() => section.value === 'market' ? Number(route.query.with) || 0 : 0)
const linkedBooks = shallowRef<Books>()
const linkError = ref('')
const withOrder = computed(() => linkedBooks.value?.orders.find(o => o.id === withId.value && o.status !== 'cancelled' && o.product !== 'fee'))
watch(withId, async (id, _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  quote.value = undefined
  linkedBooks.value = undefined
  linkError.value = ''
  if (!id) return
  try {
    const b = await bookAPI.read()
    if (!current) return
    linkedBooks.value = b
    if (!withOrder.value) linkError.value = '原采购单不存在或已取消，请返回核对。'
  } catch {
    if (current) linkError.value = '原采购单暂时无法读取，请刷新或返回原单。'
  }
}, { immediate: true })
function showOrder(id:number, next?: 'account' | 'phone'){
  quote.value=undefined
  if (next) {
    void router.replace({query:{with:id,product:next==='account'?'chatgpt-plus':'openai-phone-verification'}})
  } else if (withOrder.value && linkedBooks.value) {
    void router.replace({query:{view:'orders',set:purchaseSet(linkedBooks.value, withOrder.value.id).first}})
  } else {
    void router.replace({query:{view:'orders',order:id}})
  }
}
const products = [
  {
    id: 'chatgpt-plus',
    label: 'procurement.category',
    icon: 'userCircle',
    url: 'https://priceai.cc/products/chatgpt-plus?tags=account_unverified'
  },
  {
    id: 'openai-phone-verification',
    label: 'procurement.phone',
    icon: 'chatBubble',
    url: 'https://priceai.cc/products/openai-phone-verification'
  }
] as const
const active = computed(() => products.find(item => item.id === route.query.product) ?? products[0])

function selectProduct(product: ProcurementProduct) {
  if (active.value.id === product) return
  router.replace({ query: { product, with: withId.value || undefined } })
}
</script>
