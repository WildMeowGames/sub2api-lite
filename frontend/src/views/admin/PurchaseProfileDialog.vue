<template>
  <BaseDialog show :title="t('procurement.profile')" width="narrow" @close="close">
    <div v-if="loading" class="py-8 text-center text-sm text-gray-500">{{ t('common.loading') }}</div>
    <p v-else-if="loadFailed" class="text-sm text-red-600 dark:text-red-400" role="alert">
      {{ t('procurement.readFailed') }}
      <button class="ml-2 underline" @click="load">{{ t('procurement.retry') }}</button>
    </p>
    <form v-else id="purchase-profile" class="space-y-4" autocomplete="off" novalidate @submit.prevent="save">
      <div v-for="field in fields" :key="field">
        <label :for="'purchase-' + field" class="text-sm font-medium text-gray-800 dark:text-gray-100">
          {{ t('procurement.' + field) }}
        </label>
        <div class="relative mt-1.5">
          <input :id="'purchase-' + field" v-model="profile[field]" class="input"
            :class="field === 'password' ? 'pr-20' : 'pr-11'"
            :type="field === 'password' && !visible ? 'password' : field === 'email' ? 'email' : 'text'"
            :autocomplete="field === 'password' ? 'new-password' : 'off'"
            :disabled="saving" :aria-invalid="invalid[field]" :aria-describedby="'purchase-help-' + field"
            :spellcheck="false" @input="saveFailed = false" />
          <div class="absolute inset-y-0 right-1.5 flex items-center">
            <button v-if="field === 'password'" type="button" class="field-button"
              :aria-label="t(visible ? 'procurement.hidePassword' : 'procurement.showPassword')" @click="visible = !visible">
              <Icon :name="visible ? 'eyeOff' : 'eye'" size="sm" />
            </button>
            <button type="button" class="field-button" :disabled="!values[field]"
              :aria-label="t('procurement.copyField', { field: t('procurement.' + field) })"
              :title="t('procurement.copyField', { field: t('procurement.' + field) })"
              @click="copyToClipboard(values[field])">
              <Icon name="copy" size="sm" />
            </button>
          </div>
        </div>
        <p :id="'purchase-help-' + field" class="mt-1.5 text-xs leading-5"
          :class="invalid[field] ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
          {{ invalid[field] ? t('procurement.' + field + 'Invalid')
            : field === 'contact' && shortQQ ? t('procurement.qqHint') : t('procurement.' + field + 'Hint') }}
        </p>
      </div>
      <p v-if="saveFailed" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('procurement.saveFailed') }}</p>
      <div class="flex items-start gap-2 rounded-xl bg-gray-50 p-3 text-xs leading-5 text-gray-600 dark:bg-dark-700 dark:text-gray-300">
        <Icon name="lock" size="sm" class="mt-0.5 shrink-0" />
        {{ clearing ? t('procurement.clearHint') : t('procurement.profileHint') }}
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
      <button type="submit" form="purchase-profile" class="btn btn-primary"
        :disabled="loading || loadFailed || saving || !changed || !valid">{{ t('common.save') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { workspaceAPI, type PurchaseProfile } from '@/api/workspace'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'

const { t } = useI18n()
const emit = defineEmits<{ close: [] }>()
const { copyToClipboard } = useClipboard()
const app = useAppStore()
const fields = ['email', 'contact', 'password'] as const
const loading = ref(true)
const loadFailed = ref(false)
const saving = ref(false)
const saveFailed = ref(false)
const visible = ref(false)
const profile = ref<PurchaseProfile>({ email: '', contact: '', password: '' })
let original: PurchaseProfile = { ...profile.value }
const values = computed(() => ({
  email: profile.value.email.trim(),
  contact: profile.value.contact.trim(),
  password: profile.value.password
}))
const changed = computed(() => fields.some(field => values.value[field] !== original[field]))
const clearing = computed(() => changed.value && fields.every(field => !values.value[field]))
const shortQQ = computed(() => /^\d{5}$/.test(values.value.contact))
const invalid = computed(() => {
  const { email, contact, password } = values.value
  return {
    email: !!email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email),
    contact: !!contact && (contact.length > 64 || (contact.length < 6 && !shortQQ.value)),
    password: password.length > 1 && ('0123456789'.includes(password) ||
      '9876543210'.includes(password) || /^(\d)\1+$/.test(password))
  }
})
const valid = computed(() => fields.every(field => !invalid.value[field]))

function close() {
  if (!saving.value) emit('close')
}

async function load() {
  loading.value = true
  loadFailed.value = false
  try {
    original = await workspaceAPI.purchaseProfile()
    profile.value = { ...original }
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!valid.value || !changed.value || saving.value || loading.value || loadFailed.value) return
  saving.value = true
  saveFailed.value = false
  try {
    await workspaceAPI.savePurchaseProfile(values.value)
    app.showSuccess(t(clearing.value ? 'procurement.cleared' : 'procurement.saved'))
    emit('close')
  } catch {
    saveFailed.value = true
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.field-button {
  @apply rounded-lg p-2 text-gray-500 hover:bg-gray-100 hover:text-primary-700 disabled:opacity-40 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-primary-300;
}
</style>
