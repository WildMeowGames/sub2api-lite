<template>
  <SearchInput
    :model-value="searchQuery"
    :placeholder="t('admin.accounts.searchAccounts')"
    class="w-full sm:w-[16.5rem]"
    @update:model-value="$emit('update:searchQuery', $event)"
    @search="$emit('change')"
  />
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import SearchInput from '@/components/common/SearchInput.vue'

defineProps<{ searchQuery: string }>()
defineEmits(['update:searchQuery', 'change'])
const { t } = useI18n()
</script>
