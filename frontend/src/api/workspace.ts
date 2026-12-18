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
  offers: async (product: ProcurementProduct, offset = 0, refresh = false) =>
    (await apiClient.get<ProcurementPage>('/procurement/offers', { params: { product, offset, refresh: refresh ? 1 : undefined } })).data,
  trend: async (product: ProcurementProduct) =>
    (await apiClient.get<PriceTrend>('/procurement/trend', { params: { product } })).data,
  access: async () => (await apiClient.get<Access>('/access')).data,
  copyKey: async () => (await apiClient.post<{ key: string }>('/access/copy')).data.key,
  resetKey: async () => (await apiClient.post<Access>('/access/reset')).data,
  proxy: async () => (await apiClient.get<ProxyEndpoint>('/proxy')).data,
  saveProxy: async (proxy: ProxyEndpoint) => (await apiClient.put<ProxyEndpoint>('/proxy', proxy)).data
}
