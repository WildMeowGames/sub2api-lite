<template>
  <div class="flex flex-wrap items-center gap-3">
    <slot name="before"></slot>
    <button v-if="!hideRefresh" data-testid="manual-refresh" @click="$emit('refresh')" :disabled="loading" class="btn btn-secondary gap-1.5" :title="refreshTitle">
      <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
      {{ refreshLabel }}
    </button>
    <slot name="after"></slot>
    <slot name="beforeCreate"></slot>
    <button @click="$emit('create')" class="btn btn-primary">{{ t('admin.accounts.createAccount') }}</button>
    <slot name="afterCreate"></slot>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ loading: boolean, refreshLabel: string, refreshTitle: string, hideRefresh?: boolean }>()
defineEmits(['refresh', 'create'])

const { t } = useI18n()
</script>
