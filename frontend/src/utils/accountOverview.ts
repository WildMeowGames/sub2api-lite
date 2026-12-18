import type { AccountOverview, OverviewRows } from '@/api/admin/accountAudio'

export const overviewCategories = [
  ['', '全部', 'All'],
  ['available', '可用', 'Available'],
  ['exhausted_5h', '5h 用尽', '5h exhausted'],
  ['exhausted_7d', '7d 用尽', '7d exhausted'],
  ['restricted', '其他受限', 'Other limits'],
  ['paused', '暂停', 'Paused'],
  ['abnormal', '异常', 'Error'],
  ['deleted', '已删除', 'Deleted'],
  ['unconfirmed', '待确认', 'Unknown']
] as const

export function matchesCategory(row: AccountOverview, key: string) {
  if (key === 'exhausted_5h') return row.five_full
  if (key === 'exhausted_7d') return row.seven_full
  return !key || row.category === key
}

export function categoryCounts(rows: OverviewRows) {
  const entries = Object.values(rows)
  const counts: Record<string, number> = {}
  for (const [key] of overviewCategories) {
    counts[key] = entries.reduce((total, row) => matchesCategory(row, key) ? total + 1 : total, 0)
  }
  return counts
}
