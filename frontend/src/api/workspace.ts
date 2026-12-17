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

export interface PurchaseLimits {
  minimum?: number
  maximum?: number | null
  unavailable?: boolean
}

export interface MarketPoint {
  stock: number | null
  stock_samples: number
  at: string
  samples: number
  shops: number
  low: number | null
  median: number | null
  up: number
  down: number
  flat: number
}

export interface PricePoint {
  at: string
  price: number | null
  currency: string
  stock: number | null
  available: boolean
}

interface ProcurementPage {
  observedAt: string
  historyFailed?: boolean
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
  purchaseLimits: async (url: string) =>
    (await apiClient.get<PurchaseLimits>('/procurement/limits', { params: { url } })).data,
  market: async (product: ProcurementProduct, hours: number) =>
    (await apiClient.get<MarketPoint[]>('/procurement/history', { params: { product, hours } })).data,
  priceHistory: async (product: ProcurementProduct, hours: number, url: string) =>
    (await apiClient.get<PricePoint[]>('/procurement/history', { params: { product, hours, url } })).data,
  access: async () => (await apiClient.get<Access>('/access')).data,
  copyKey: async () => (await apiClient.post<{ key: string }>('/access/copy')).data.key,
  resetKey: async () => (await apiClient.post<Access>('/access/reset')).data,
  proxy: async () => (await apiClient.get<ProxyEndpoint>('/proxy')).data,
  saveProxy: async (proxy: ProxyEndpoint) => (await apiClient.put<ProxyEndpoint>('/proxy', proxy)).data
}
