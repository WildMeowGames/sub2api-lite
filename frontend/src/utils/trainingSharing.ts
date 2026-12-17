import type { AccountListItem } from '@/types'

export function canSetTraining(account: AccountListItem) {
  return account.platform === 'openai' && account.type === 'oauth' && account.parent_account_id == null
}

export function trainingChoice(account: AccountListItem) {
  const saved = account.extra?.training_allowed
  if (typeof saved === 'boolean') return saved
  // 旧版只尝试过关闭，失败记录也保留原意。
  return !['training_off', 'training_set_failed', 'training_set_cf_blocked'].includes(String(account.extra?.privacy_mode))
}

export function trainingStatusKey(mode: unknown) {
  switch (mode) {
    case 'training_on': return 'admin.accounts.trainingAllow'
    case 'training_off': return 'admin.accounts.trainingDeny'
    case 'training_pending': return 'admin.accounts.trainingPending'
    case 'training_set_cf_blocked': return 'admin.accounts.trainingBlocked'
    case 'training_set_failed': return 'admin.accounts.trainingFailed'
    default: return 'admin.accounts.privacyUnset'
  }
}
