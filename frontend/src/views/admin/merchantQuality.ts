import type { Books, Order, Stock } from '@/api/purchaseBook'
import type { OverviewRows } from '@/api/admin/accountAudio'
import { nameMatcher } from '@/utils/nameSearch'

const day7 = (at: string) => Date.parse(at) + 7 * 86400000
const key = (v: Order | Stock) => v.merchant_id + '-' + v.currency
const at = (s: Stock) => Date.parse(s.used_at)
function group<T, K>(values: T[], by: (v: T) => K) {
  const map = new Map<K, T[]>()
  for (const value of values) {
    const k = by(value)
    if (!map.has(k)) map.set(k, [])
    map.get(k)!.push(value)
  }
  return map
}

export function sourceCounts(b: Books, units: Stock[]) {
  const degraded = new Set<number>(), removed = new Set<number>(), upstream = new Set<number>()
  for (const s of units) {
    if (s.product !== 'account' || !s.account_id) continue
    const history = b.source_history?.[s.id]
    if (history?.degraded_at) degraded.add(s.account_id)
    if (history?.removed_at) removed.add(s.account_id)
    if (history?.upstream_at) upstream.add(s.account_id)
  }
  const deletedUnits = new Set(b.jobs.filter(j => j.unit_id && j.reason === 'account_deleted').map(j => j.unit_id))
  return { degraded: degraded.size, removed: removed.size, upstream: upstream.size + units.filter(s => !s.account_id && deletedUnits.has(s.id)).length }
}

export function phoneCosts(b: Books) {
  const allocated = new Map<number, number>()
  const unassigned = new Map<string, { amount: number; units: Stock[] }>()
  for (const phone of b.stock) {
    if (phone.product !== 'phone' || !phone.used_at) continue
    const target = b.phone_attribution?.[phone.id]?.target_unit
    if (target) allocated.set(target, (allocated.get(target) ?? 0) + phone.cost)
    else {
      const row = unassigned.get(phone.currency) ?? { amount: 0, units: [] }
      row.amount += phone.cost
      row.units.push(phone)
      unassigned.set(phone.currency, row)
    }
  }
  // The priced stock view includes historical charges and live consumption.
  for (const account of b.stock) {
    if (account.product === 'account' && account.phone_cost != null) allocated.set(account.id, account.phone_cost)
  }
  return { allocated, unassigned }
}

export function merchantQuality(b: Books, search: string, live?: OverviewRows, now = Date.now(), phone = phoneCosts(b).allocated) {
  const orders = b.orders.filter(o => (o.paid_at || o.status === 'recorded') && o.paid != null && o.status !== 'cancelled')
  const byOrder = new Map(orders.map(o => [o.id, o]))
  const accountUnits = b.stock.filter(s => s.product === 'account' && byOrder.has(s.order_id))
  const stocks = group(accountUnits, key)
  const owners = new Map(b.accounts.map(a => [a.id, a]))
  const match = nameMatcher(search)
  const replacement = new Map(accountUnits.filter(s => s.replacement_for).map(s => [s.replacement_for, s]))
  // A replacement made before first use inherits the original paid share.
  // Once a paid share has been used, later free replacements add no cost.
  const shares = new Map<number, number>()
  for (const s of accountUnits) {
    if (s.replacement_for) continue
    let target = s
    while (!target.used_at && replacement.has(target.id)) target = replacement.get(target.id)!
    shares.set(target.id, s.cost)
  }
  return [...group(orders, key)].filter(([, batches]) => batches.some(o => match(o.shop))).map(([k, batches]) => {
    const base = batches[0]
    const units = stocks.get(k) ?? []
    const history = sourceCounts(b, units)
    const ids = new Set(units.flatMap(s => s.account_id ? [s.account_id] : []))
    const accounts = [...ids].flatMap(id => owners.get(id) ?? [])
    const accountBatches = batches.filter(o => o.product === 'account')
    const paid = batches.reduce((sum, o) => sum + (o.paid ?? 0), 0)
    const accountUnits = accountBatches.reduce((sum, o) => sum + o.quantity, 0)
    const phoneUnits = batches.filter(o => o.product === 'phone').reduce((sum, o) => sum + o.quantity, 0)
    const cost = accountBatches.reduce((sum, o) => sum + (o.paid ?? 0), 0)
      + units.reduce((sum, s) => sum + (phone.get(s.id) ?? 0), 0)
    const mature = units.filter(s => !s.replacement_for && day7(s.paid_at) <= now)
    let activated = 0, stored = 0, undelivered = 0, inactive = 0
    for (const s of mature) {
      const cutoff = day7(s.paid_at)
      let item = s
      while (replacement.has(item.id) && Date.parse(replacement.get(item.id)!.delivered_at) <= cutoff && !(at(item) <= cutoff)) {
        item = replacement.get(item.id)!
      }
      if (at(item) <= cutoff) activated++
      else if (Date.parse(item.void_at) <= cutoff || Date.parse(item.expires_at) <= cutoff) inactive++
      else if (Date.parse(item.delivered_at) <= cutoff) stored++
      else undelivered++
    }
    const enabled = units.filter(s => s.used_at && s.account_id).sort((a, b) => at(a) - at(b) || a.id - b.id)
    const week = [...group(enabled, s => s.account_id!)].filter(([, items]) => day7(items[0].used_at) <= now)
      .map(([id, items]) => {
        const s = items[0]
        const paid = items.reduce((sum, item) => sum + (shares.get(item.id) ?? 0), 0)
        const service = items.reduce((sum, item) => sum + (phone.get(item.id) ?? 0), 0)
        return { id, owner: owners.get(id), unit: s, paid, service, cost: paid + service,
          verdict: b.week[s.id] ?? 'pending', evidence: b.week_details?.[s.id] }
      })
    return {
      key: k, id: base.merchant_id, currency: base.currency, shop: base.shop, cost, week, paid, accountUnits, phoneUnits, orders: batches.length,
      weekCost: week.reduce((n, s) => n + s.cost, 0),
      healthy: week.filter(s => s.verdict === 'healthy').length,
      abnormal: week.filter(s => s.verdict === 'abnormal').length,
      pending: week.filter(s => s.verdict === 'pending').length,
      mature: mature.length, activated, stored, undelivered, inactive,
      counts: [
        ['已购', accountUnits],
        ['未启用库存', units.filter(s => ['ready', 'reserved'].includes(s.state)).length],
        ['当前可用', live ? accounts.filter(a => live[a.id]?.category === 'available' &&
          enabled.some(s => s.account_id === a.id && !s.void_at)).length : '—'],
        ['曾降智', history.degraded],
        ['本地移除', history.removed],
        ['上游删除', history.upstream],
        ['免费补发', units.filter(s => s.replacement_for).length]
      ] as const
    }
  })
}
