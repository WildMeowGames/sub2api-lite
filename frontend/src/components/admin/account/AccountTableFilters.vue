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
    <Select :model-value="filters.privacy_mode" class="min-w-0 sm:w-36" :options="privacyOpts" @update:model-value="updatePrivacyMode" @change="$emit('change')" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import SearchInput from '@/components/common/SearchInput.vue'

defineProps<{ searchQuery: string; filters: { privacy_mode: string } }>()
const emit = defineEmits(['update:searchQuery', 'update:filters', 'change'])
const { t } = useI18n()
const updatePrivacyMode = (value: string | number | boolean | null) => {
  emit('update:filters', { privacy_mode: value })
}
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
