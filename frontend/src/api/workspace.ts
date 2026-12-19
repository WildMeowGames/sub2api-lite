import { apiClient } from './client'

type ProxyEndpoint = { host: string; port: number }
type Access = { masked_key: string }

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

export interface MarketPoint {
  interval_minutes: number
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
  interval_minutes: number
  at: string
  price: number | null
  currency: string
  stock: number | null
  available: boolean
}

interface ProcurementPage {
  intervalMinutes: number
  observedAt: string
  historyFailed?: boolean
  offers: ProcurementOffer[]
  total: number
  generatedAt: string
  degraded: boolean
}

export const workspaceAPI = {
  offers: async (product: ProcurementProduct, offset = 0, refresh = false) =>
    (await apiClient.get<ProcurementPage>('/procurement/offers', { params: { product, offset, refresh: refresh ? 1 : undefined } })).data,
  procurementSettings: async () =>
    (await apiClient.get<{ interval_minutes: number }>('/procurement/settings')).data,
  saveProcurementSettings: async (interval_minutes: number) =>
    (await apiClient.put<{ interval_minutes: number }>('/procurement/settings', { interval_minutes })).data,
  market: async (product: ProcurementProduct, bounds: { from: string; to: string }) =>
    (await apiClient.get<MarketPoint[]>('/procurement/history', { params: { product, ...bounds } })).data,
  priceHistory: async (product: ProcurementProduct, bounds: { from: string; to: string }, url: string) =>
    (await apiClient.get<PricePoint[]>('/procurement/history', { params: { product, ...bounds, url } })).data,
  access: async () => (await apiClient.get<Access>('/access')).data,
  copyKey: async () => (await apiClient.post<{ key: string }>('/access/copy')).data.key,
  resetKey: async () => (await apiClient.post<Access>('/access/reset')).data,
  proxy: async () => (await apiClient.get<ProxyEndpoint>('/proxy')).data,
  saveProxy: async (proxy: ProxyEndpoint) => (await apiClient.put<ProxyEndpoint>('/proxy', proxy)).data
}
