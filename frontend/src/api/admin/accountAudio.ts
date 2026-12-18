import { apiClient } from '../client'

export interface RefreshSettings {
  enabled: boolean
  interval_minutes: number
}

export interface AudioSettings extends RefreshSettings {
  last_scan_at?: string
}

export interface AudioCheck {
  checked_at: string
  verdict: 'healthy' | 'degraded' | 'inconclusive'
  reason: string
  http_status?: number
  automatic: boolean
}

export interface AccountOverview {
  category: 'available' | 'paused' | 'exhausted_5h' | 'exhausted_7d' | 'restricted' | 'abnormal' | 'unconfirmed'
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

export type OverviewRows = Record<number, AccountOverview>
const base = '/admin/accounts'

export const accountAudio = {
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
  async overview(filters: { search?: string }) {
    return (await apiClient.get<OverviewRows>(base + '/overview', { params: filters })).data
  },
  async check(id: number, signal: AbortSignal) {
    return (await apiClient.post<AudioCheck>(base + '/' + id + '/audio-probe', {}, { signal, timeout: 30000 })).data
  }
}
