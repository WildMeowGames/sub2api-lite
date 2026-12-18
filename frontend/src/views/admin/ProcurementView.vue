<template>
  <AppLayout>
    <nav class="mb-5 flex items-center gap-5 border-b border-gray-200 dark:border-dark-700" aria-label="采购管理">
      <button v-for="item in sections" :key="item[0]" class="border-b-2 px-1 pb-3 text-sm font-medium"
        :class="section===item[0]?'border-primary-600 text-primary-600 dark:text-primary-400':'border-transparent text-gray-500'"
        @click="router.replace({query:{view:item[0]}})">{{ item[1] }}</button>
    </nav>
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
    <BookAction v-if="quote" :edit="{action:'order',quote}" @close="quote=undefined" @saved="showOrder" />
    <PurchaseProfileDialog v-if="profileOpen" @close="profileOpen = false" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { ProcurementProduct } from '@/api/workspace'
import type { Quote } from '@/api/purchaseBook'
import BookAction from './BookAction.vue'
import PurchaseBooks from './PurchaseBooks.vue'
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
function showOrder(id:number){
  quote.value=undefined
  void router.replace({query:{view:'orders',order:id}})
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
  router.replace({ query: product === products[0].id ? {} : { product } })
}
</script>
