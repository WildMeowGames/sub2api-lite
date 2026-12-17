import { apiClient } from './client'
import type { PublicSettings } from '@/types'

export async function getPublicSettings(): Promise<PublicSettings> {
  const { data } = await apiClient.get<PublicSettings>('/settings/public')
  return data
}
