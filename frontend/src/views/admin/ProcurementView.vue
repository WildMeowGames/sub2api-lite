<template>
  <AppLayout>
    <KeepAlive>
      <ProcurementOffers :key="active.id" :product="active.id" :source-url="active.url" @open-profile="profileOpen = true">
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
    <PurchaseProfileDialog v-if="profileOpen" @close="profileOpen = false" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { ProcurementProduct } from '@/api/workspace'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import ProcurementOffers from './ProcurementOffers.vue'
import PurchaseProfileDialog from './PurchaseProfileDialog.vue'

const profileOpen = ref(false)

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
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
