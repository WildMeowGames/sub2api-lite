<template>
  <!-- 窄屏两列网格铺满宽度，sm 起恢复单行流式排布 -->
  <div class="grid w-full grid-cols-2 gap-2 sm:flex sm:w-auto sm:flex-wrap sm:items-center">
    <SearchInput
      :model-value="searchQuery"
      :placeholder="t('admin.accounts.searchAccounts')"
      class="col-span-2 sm:w-44"
      @update:model-value="$emit('update:searchQuery', $event)"
      @search="$emit('change')"
    />
    <Select :model-value="filters.type" class="min-w-0 sm:w-32" :options="tOpts" @update:model-value="updateType" @change="$emit('change')" />
    <Select :model-value="filters.status" class="min-w-0 sm:w-32" :options="sOpts" @update:model-value="updateStatus" @change="$emit('change')" />
    <Select :model-value="filters.privacy_mode" class="min-w-0 sm:w-36" :options="privacyOpts" @update:model-value="updatePrivacyMode" @change="$emit('change')" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'; import { useI18n } from 'vue-i18n'; import Select from '@/components/common/Select.vue'; import SearchInput from '@/components/common/SearchInput.vue'
import { overviewCategories } from '@/utils/accountOverview'
const props = defineProps<{ searchQuery: string; filters: Record<string, any> }>()
const emit = defineEmits(['update:searchQuery', 'update:filters', 'change']); const { t, locale } = useI18n()
const updateType = (value: string | number | boolean | null) => { emit('update:filters', { ...props.filters, type: value }) }
const updateStatus = (value: string | number | boolean | null) => { emit('update:filters', { ...props.filters, status: value }) }
const updatePrivacyMode = (value: string | number | boolean | null) => { emit('update:filters', { ...props.filters, privacy_mode: value }) }
const tOpts = computed(() => [
  { value: '', label: t('admin.accounts.allTypes') },
  { value: 'oauth', label: t('admin.accounts.oauthType') },
  { value: 'apikey', label: t('admin.accounts.apiKey') }
])
const sOpts = computed(() => [
  { value: '', label: t('admin.accounts.allStatus') },
  ...overviewCategories.slice(1).map(([value, cn, en]) => ({ value, label: locale.value.startsWith('zh') ? cn : en })),
  { value: 'active', label: t('admin.accounts.status.active') },
  { value: 'inactive', label: t('admin.accounts.status.inactive') },
  { value: 'error', label: t('admin.accounts.status.error') },
  { value: 'rate_limited', label: t('admin.accounts.status.rateLimited') },
  { value: 'temp_unschedulable', label: t('admin.accounts.status.tempUnschedulable') },
  { value: 'unschedulable', label: t('admin.accounts.status.unschedulable') }
])
const privacyOpts = computed(() => [
  { value: '', label: t('admin.accounts.allPrivacyModes') },
  { value: '__unset__', label: t('admin.accounts.privacyUnset') },
  { value: 'training_on', label: t('admin.accounts.trainingAllow') },
  { value: 'training_off', label: t('admin.accounts.trainingDeny') },
  { value: 'training_pending', label: t('admin.accounts.trainingPending') },
  { value: 'training_set_cf_blocked', label: t('admin.accounts.trainingBlocked') },
  { value: 'training_set_failed', label: t('admin.accounts.trainingFailed') }
])
</script>
