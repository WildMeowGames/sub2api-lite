import { apiClient } from './client'
import type { Group } from '@/types'

export async function getAvailable(): Promise<Group[]> {
  const { data } = await apiClient.get<Group[]>('/groups/available')
  return data
}

export const userGroupsAPI = { getAvailable }
export default userGroupsAPI
