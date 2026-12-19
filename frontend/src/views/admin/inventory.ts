import type { Books, Job, Stock, Owner } from '@/api/purchaseBook'
import { jobIssue } from '@/utils/accountOverview'

// Keep the latest attempt on its inventory row. Renewals belong to the
// current account source, even when they have no unit_id of their own.
export function inventoryJobs(books: Books) {
  const sources = new Map<number, number>()
  for (const unit of books.stock) {
    if (unit.product === 'account' && unit.account_id && !unit.void_at) sources.set(unit.account_id, unit.id)
  }
  const byUnit = new Map<number, Job[]>()
  const standalone: Job[] = []
  for (const job of books.jobs) {
    const id = job.unit_id || sources.get(job.account_id)
    if (!id) {
      standalone.push(job)
      continue
    }
    const list = byUnit.get(id) ?? []
    list.push(job)
    byUnit.set(id, list)
  }
  for (const list of byUnit.values()) {
    list.sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at) || b.id - a.id)
  }
  return { byUnit, standalone }
}

export function inventoryStatus(s: Stock, job?: Job, banned = false) {
  if (s.product === 'phone') return s.state
  if (banned) return 'banned'
  if (job) {
    const issue = jobIssue(job)
    if (issue) return issue
    if (job.status === 'failed') return 'failed'
    if (['checking', 'login', 'renew', 'verify'].includes(job.status)) return 'processing'
    if (job.status === 'paused' || job.status === 'waiting') return 'waiting'
  }
  if (s.state === 'ready' || s.state === 'reserved') return 'waiting'
  if (s.state === 'used' && s.account_id) return 'linked'
  return s.state
}

export const inventoryLabels: Record<string, string> = {
  waiting: '待登录', processing: '登录中', linked: '已登录',
  failed: '登录失败', verification: '需二验', banned: '已封禁',
  ready: '可用', reserved: '已预留', used: '已使用', pending: '待入库', expired: '已过期', void: '已作废'
}

export function inventoryCanLogin(s: Stock, person?: Owner, job?: Job) {
  if (s.product !== 'account' || s.void_at || person?.upstream_at || job && jobIssue(job)) return false
  if (job && ['checking', 'login', 'renew', 'verify'].includes(job.status)) return false
  if (s.account_id) return person?.status === 'error'
  return s.state === 'ready' || s.state === 'reserved'
}
