<template>
  <BaseDialog show title="移除记录" width="wide" @close="$emit('close')">
    <input v-model.trim="query" type="search" class="input mb-3" placeholder="账号名或邮箱" />
    <p v-if="error" role="alert" class="text-sm text-rose-600">读取失败，请重新打开。</p>
    <p v-else-if="!list" class="text-sm text-gray-500">读取中…</p>
    <p v-else-if="!filtered.length" class="text-sm text-gray-500">暂无匹配记录</p>
    <div class="max-h-[60vh] space-y-2 overflow-auto">
      <article v-for="a in filtered" :key="a.id" class="space-y-2 rounded-lg border p-3 text-sm dark:border-dark-700">
        <div class="flex items-center justify-between gap-2">
          <button class="truncate font-medium text-primary-600" @click="review = a">{{ a.name }}</button>
          <span class="text-xs text-gray-500">本地移除 {{ dateTime(a.removed_at) }}</span>
        </div>
        <div class="flex justify-between gap-2 text-xs text-gray-500">
          <span class="truncate">{{ a.email }}</span>
          <button class="shrink-0 text-primary-600" @click="review = a">来源与记录</button>
        </div>
        <DeletionSnapshot v-if="a.deletion" :snapshot="a.deletion" />
      </article>
    </div>
  </BaseDialog>
  <AccountReview v-if="review" :account="review" @close="review = undefined" />
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { bookAPI, dateTime, type Owner } from '@/api/purchaseBook'
import { nameMatcher } from '@/utils/nameSearch'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AccountReview from './AccountReview.vue'
import DeletionSnapshot from './DeletionSnapshot.vue'

defineEmits<{ close: [] }>()
const list = ref<Owner[]>()
const query = ref('')
const error = ref(false)
const review = ref<Owner>()
const filtered = computed(() => {
  const matches = nameMatcher(query.value)
  return list.value?.filter(a => matches(a.name) || matches(a.email)) ?? []
})
onMounted(async () => {
  try {
    list.value = (await bookAPI.read()).accounts.filter(a => a.removed_at)
      .sort((a, b) => Date.parse(b.removed_at) - Date.parse(a.removed_at))
  } catch { error.value = true }
})
</script>
