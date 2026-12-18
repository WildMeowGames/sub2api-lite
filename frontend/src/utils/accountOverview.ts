import type { AccountOverview, OverviewRows } from '@/api/admin/accountAudio'

export const overviewCategories = [
  ['', '全部', 'All'],
  ['available', '可用', 'Available'],
  ['paused', '暂停', 'Paused'],
  ['restricted', '受限', 'Restricted'],
  ['abnormal', '异常', 'Error'],
  ['unconfirmed', '待确认', 'Unknown'],
  ['exhausted_5h', '5h 用尽', '5h exhausted'],
  ['exhausted_7d', '7d 用尽', '7d exhausted']
] as const

export function matchesCategory(row: AccountOverview, key: string) {
  if (key === 'exhausted_5h') return row.five_full
  if (key === 'exhausted_7d') return row.seven_full
  return !key || row.category === key
}

export function categoryCounts(rows: OverviewRows) {
  const entries = Object.values(rows)
  const counts: Record<string, number> = { '': entries.length }
  for (const row of entries) {
    counts[row.category] = (counts[row.category] || 0) + 1
    if (row.five_full) counts.exhausted_5h = (counts.exhausted_5h || 0) + 1
    if (row.seven_full) counts.exhausted_7d = (counts.exhausted_7d || 0) + 1
  }
  return counts
}
