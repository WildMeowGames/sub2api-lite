<template>
  <BaseDialog show width="narrow" :title="account.name" :close-on-escape="!saving"
    :show-close-button="!saving" @close="emit('close')">
    <div class="space-y-4">
      <div class="flex items-center justify-between gap-3 text-sm text-gray-500 dark:text-gray-400">
        <span>{{ t('admin.accounts.trainingStatus') }}</span>
        <span>{{ t(trainingStatusKey(status)) }}</span>
      </div>
      <TrainingSharingField v-model="allowed" name="edit-training" :disabled="saving" />
      <p v-if="failed" role="alert" class="text-sm text-red-600 dark:text-red-400">
        {{ t(status === 'training_set_cf_blocked' ? 'admin.accounts.privacyCfBlocked' : 'admin.accounts.privacyFailed') }}
      </p>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button type="button" class="btn btn-primary" :disabled="saving" @click="save">
        {{ t(saving ? 'common.saving' : 'common.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import TrainingSharingField from '@/components/account/TrainingSharingField.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem } from '@/types'
import { trainingChoice, trainingStatusKey } from '@/utils/trainingSharing'

const props = defineProps<{ account: AccountListItem }>()
const emit = defineEmits<{ close: []; updated: [account: Account] }>()
const { t } = useI18n()
const app = useAppStore()
const allowed = ref(trainingChoice(props.account))
const status = ref(props.account.extra?.privacy_mode)
const saving = ref(false)
const failed = ref(false)

async function save() {
  if (saving.value) return
  saving.value = true
  failed.value = false
  const id = props.account.id
  try {
    const account = await adminAPI.accounts.setPrivacy(id, allowed.value)
    const expected = allowed.value ? 'training_on' : 'training_off'
    if (account.id !== id || account.extra?.privacy_mode !== expected || account.extra?.training_allowed !== allowed.value) {
      throw new Error('Unconfirmed training setting')
    }
    emit('updated', account)
    app.showSuccess(t(allowed.value ? 'admin.accounts.privacyTrainingOn' : 'admin.accounts.privacyTrainingOff'))
    emit('close')
  } catch {
    failed.value = true
    // 同步失败时服务端可能已保存待重试的选择，不能将旧状态或请求值当作结果。
    const latest = await adminAPI.accounts.getById(id).catch(() => null)
    status.value = latest?.extra?.privacy_mode
    if (latest) emit('updated', latest)
  } finally {
    saving.value = false
  }
}
</script>
