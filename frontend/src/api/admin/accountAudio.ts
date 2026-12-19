import { apiClient } from '../client'

export interface RefreshSettings {
  enabled: boolean
  interval_minutes: number
}

export interface AudioSettings extends RefreshSettings {
  last_scan_at?: string
}

export interface AccountAutomationSettings {
  pause_on_degraded: boolean
  auto_relogin_enabled: boolean
}

export interface AudioCheck {
  checked_at: string
  verdict: 'healthy' | 'degraded' | 'inconclusive'
  reason: string
  http_status?: number
  automatic: boolean
}

export interface AccessSnapshot {
  reason?: 'account_deleted' | 'account_deactivated' | 'email_verification_required' | 'phone_verification_required'
  confirmed_at: string
  source: 'login' | 'renew'
  five_used?: number
  seven_used?: number
  five_at?: string
  seven_at?: string
  five_reset?: string
  seven_reset?: string
}

export interface AccountOverview {
  category: 'available' | 'paused' | 'degraded' | 'exhausted_5h' | 'exhausted_7d' | 'restricted' | 'abnormal' | 'verification' | 'deleted' | 'unconfirmed'
  deletion?: AccessSnapshot
  verification?: AccessSnapshot
  five_full: boolean
  seven_full: boolean
  schedulable: boolean
  refreshable: boolean
  quota_error?: string
  quota_updated?: string
  testable: boolean
  audio?: AudioCheck
  disabled_at?: string
  disable_reason?: 'manual' | 'degraded'
}

export interface AccessInventory {
  id: number
  order_id: number
  job_id: number
  name: string
  email: string
  category: 'deleted' | 'verification'
  snapshot: AccessSnapshot
  shop: string
  paid_at: string | null
  cost: number
  phone_cost: number
  total_cost: number
  currency: string
}

export type OverviewRows = Record<number, AccountOverview>
export interface TrainingSettings {
  enabled: boolean
  confirmed: number
  pending: number
  failed: number
}
const base = '/admin/accounts'

export const accountAudio = {
  async trainingSettings() {
    return (await apiClient.get<TrainingSettings>(base + '/training-settings')).data
  },
  async saveTrainingSettings(enabled: boolean) {
    return (await apiClient.put<TrainingSettings>(base + '/training-settings', { enabled })).data
  },
  async liveConcurrency(account_ids: number[], signal: AbortSignal) {
    return (await apiClient.post<Record<number, number>>(base + '/live-concurrency', { account_ids }, { signal, timeout: 3000 })).data
  },
  async automationSettings() {
    return (await apiClient.get<AccountAutomationSettings>(base + '/automation-settings')).data
  },
  async saveAutomationSettings(settings: AccountAutomationSettings) {
    return (await apiClient.put<AccountAutomationSettings>(base + '/automation-settings', settings)).data
  },
  async refreshSettings() {
    return (await apiClient.get<RefreshSettings>(base + '/refresh-settings')).data
  },
  async saveRefreshSettings(enabled: boolean, interval_minutes: number) {
    return (await apiClient.put<RefreshSettings>(base + '/refresh-settings', { enabled, interval_minutes })).data
  },
  async settings() {
    return (await apiClient.get<AudioSettings>(base + '/audio-settings')).data
  },
  async save(enabled: boolean, interval_minutes: number) {
    return (await apiClient.put<AudioSettings>(base + '/audio-settings', { enabled, interval_minutes })).data
  },
  async overviewWithAccessStock(filters: { search?: string }) {
    return (await apiClient.get<{ rows: OverviewRows; access_stock: AccessInventory[] }>(base + '/overview', {
      params: { ...filters, include_access_stock: 1 }
    })).data
  },
  async overview(filters: { search?: string }) {
    return (await apiClient.get<OverviewRows>(base + '/overview', { params: filters })).data
  },
  async check(id: number, signal: AbortSignal) {
    return (await apiClient.post<AudioCheck>(base + '/' + id + '/audio-probe', {}, { signal, timeout: 30000 })).data
  }
}
