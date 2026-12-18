import { apiClient } from './client'

type ProxyEndpoint = { host: string; port: number }
type Access = { masked_key: string }

export interface PurchaseProfile {
  email: string
  contact: string
  password: string
}

export type ProcurementProduct = 'chatgpt-plus' | 'openai-phone-verification'

export interface ProcurementOffer {
  id: string
  sourceId: string
  sourceStoreName: string
  sourceName: string
  sourceTitle: string
  price: number | null
  currency: string
  stockCount: number | null
  status: string
  effectiveStatus: string
  url: string
  shopUrl: string
  sourceUpdatedAt: string
  capturedAt: string
  minOrderQuantity: number | null
  platformSalesText: string
}

export interface MerchantProgress {
  state: 'idle' | 'queued' | 'waiting' | 'checking' | 'retrying' | 'blocked' | 'hidden' | 'ready' | 'manual' | 'failed'
  attempt?: number
  retry_at?: string
  reason?: string
}

export interface MerchantChoice {
  method: string
  quantity: number
}
export interface MerchantTotal extends MerchantChoice {
  progress: MerchantProgress
  total?: number
  subtotal?: number
  fee?: string
  buyer_fee?: boolean
}
export interface PurchaseLimits {
  estimate?: MerchantTotal
  trace_id?: string
  checked_at?: string
  pending?: boolean
  stock?: MerchantProgress
  price?: MerchantProgress
  payment?: MerchantProgress
  methods?: string[]
  unit_price?: number
  minimum?: number
  maximum?: number | null
}

export interface PriceTrend {
  sampledAt: string
  dates: string[]
  lowest: (number | null)[]
  average: (number | null)[]
}

interface ProcurementPage {
  observedAt: string
  offers: ProcurementOffer[]
  total: number
  generatedAt: string
  degraded: boolean
}

export const workspaceAPI = {
  purchaseProfile: async () =>
    (await apiClient.post<PurchaseProfile>('/procurement/profile/read')).data,
  savePurchaseProfile: async (profile: PurchaseProfile) =>
    (await apiClient.put<{ saved: boolean }>('/procurement/profile', profile)).data,
  offers: async (product: ProcurementProduct, offset = 0, refresh = false) =>
    (await apiClient.get<ProcurementPage>('/procurement/offers', { params: { product, offset, refresh: refresh ? 1 : undefined } })).data,
  purchaseLimits: async (url: string, checkout = false, mode: 'start' | 'poll' | 'retry' = 'start', signal?: AbortSignal, choice?: MerchantChoice) =>
    (await apiClient.get<PurchaseLimits>('/procurement/limits', {
      params: { url, ...choice, checkout: checkout ? 1 : undefined, poll: mode === 'poll' ? 1 : undefined, retry: mode === 'retry' ? 1 : undefined },
      signal
    })).data,
  trend: async (product: ProcurementProduct) =>
    (await apiClient.get<PriceTrend>('/procurement/trend', { params: { product } })).data,
  access: async () => (await apiClient.get<Access>('/access')).data,
  copyKey: async () => (await apiClient.post<{ key: string }>('/access/copy')).data.key,
  resetKey: async () => (await apiClient.post<Access>('/access/reset')).data,
  proxy: async () => (await apiClient.get<ProxyEndpoint>('/proxy')).data,
  saveProxy: async (proxy: ProxyEndpoint) => (await apiClient.put<ProxyEndpoint>('/proxy', proxy)).data
}
