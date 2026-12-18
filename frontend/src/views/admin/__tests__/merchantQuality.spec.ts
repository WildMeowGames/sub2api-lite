import { describe, expect, it } from 'vitest'
import type { Books, Order, Stock } from '@/api/purchaseBook'
import type { OverviewRows } from '@/api/admin/accountAudio'
import { merchantQuality, phoneCosts, sourceCounts } from '../merchantQuality'

const day = (n: number) => new Date(Date.UTC(2026, 0, n)).toISOString()
const now = Date.parse(day(15))
function sample() {
  const order = { id: 1, merchant_id: 1, shop: '甲店', quantity: 3, paid_at: day(1), paid: 1000, currency: 'CNY', product: 'account' } as Order
  const stock = { id: 1, order_id: 1, ordinal: 1, merchant_id: 1, product: 'account', paid_at: day(1),
    used_at: day(2), delivered_at: day(2), state: 'used', account_id: 101, cost: 334, currency: 'CNY' } as Stock
  const b = { orders: [order], stock: [stock,
    { ...stock, id: 2, ordinal: 2, cost: 333, account_id: 102 },
    { ...stock, id: 3, ordinal: 3, cost: 333, used_at: null, account_id: null, state: 'ready' }],
    accounts: [{ id: 101, ever_degraded: true, removed_at: day(12), upstream_at: day(14) }, { id: 102 }],
    source_history: { 1: { degraded_at: day(3), removed_at: day(12), upstream_at: day(14) } },
    jobs: [], holds: [],
    week: { 1: 'healthy', 2: 'abnormal' }, week_details: { 1: { result: 'healthy' } } } as unknown as Books
  return { b, stock, order }
}
describe('商家七日表现', () => {
  it('账号含接码成本，直接支出仍按收款商家统计一次', () => {
    const { b, order } = sample()
    b.orders.push({ ...order, product: 'phone', id: 8, merchant_id: 2, shop: '手机店', paid: 301 })
    b.stock[0].phone_cost = 101
    b.stock[1].phone_cost = 100
    b.stock[2].phone_cost = 100
    const rows = merchantQuality(b, '', undefined, now)
    expect(rows.map(r => [r.paid, r.cost, r.accountUnits, r.phoneUnits])).toEqual([[1000, 1301, 3, 0], [301, 0, 0, 3]])
    expect(rows[0].weekCost).toBe(868)
  })
  it('按实付与分摊余数计算成本，历史质量独立于当前移除和可用状态', () => {
    const { b } = sample()
    const [row] = merchantQuality(b, 'jiadian', { 102: { category: 'available' } } as OverviewRows, now)
    expect(row).toMatchObject({ cost: 1000, weekCost: 667, mature: 3, activated: 2, stored: 1, healthy: 1, abnormal: 1, pending: 0 })
    expect(row.week[0].evidence?.result).toBe('healthy')
    expect(Object.fromEntries(row.counts)).toMatchObject({ 已购: 3, 曾降智: 1, 本地移除: 1, 上游删除: 1, 当前可用: 1 })
    expect(merchantQuality(b, '', undefined, now)[0].counts[2][1]).toBe('—')
  })
  it('仅记账的历史采购计入已购和支出，不凭空增加库存和七日样本', () => {
    const { b, order } = sample()
    b.orders = [{ ...order, status: 'recorded', paid_at: null } as Order]
    b.stock = []
    const [row] = merchantQuality(b, '', undefined, now)
    expect(row).toMatchObject({ cost: 1000, mature: 0, stored: 0, pending: 0, undelivered: 0 })
    expect(Object.fromEntries(row.counts)).toMatchObject({ 已购: 3, 未启用库存: 0 })
  })
  it('未启用先换号时付费份额跟随补发，重复补发不增加已购数或七日分母', () => {
    const { b, stock } = sample()
    b.stock[2].void_at = day(3)
    b.stock.push({ ...stock, id: 4, ordinal: 4, cost: 0, account_id: 103, used_at: day(4), delivered_at: day(3), replacement_for: 3 })
    b.week[4] = 'healthy'
    const [row] = merchantQuality(b, '', undefined, now)
    expect(row).toMatchObject({ mature: 3, activated: 3, stored: 0, weekCost: 1000, healthy: 2 })
    expect(row.week.find(s => s.id === 103)?.paid).toBe(333)
    expect(Object.fromEntries(row.counts)).toMatchObject({ 已购: 3, 免费补发: 1 })
  })
  it('已用后再次绑定时，接码按实际消耗时间或对应任务只分配一次，其他币种不混加', () => {
    const { b, stock, order } = sample()
    b.stock[0].void_at = day(3)
    b.orders.push({ ...order, id: 2, merchant_id: 2, quantity: 1, shop: '乙店', paid: 800 })
    b.stock.push({ ...stock, id: 4, order_id: 2, merchant_id: 2, cost: 800, used_at: day(4) })
    const phone = { ...stock, id: 5, product: 'phone' as const, cost: 70, used_at: day(2) }
    b.stock.push(phone, { ...phone, id: 6, used_at: day(5), cost: 80 }, { ...phone, id: 7, currency: 'USD' },
      { ...phone, id: 8, used_at: day(3), cost: 60 })
    b.jobs.push({ id: 10, unit_id: 4 } as Books['jobs'][number])
    b.holds.push({ state: 'used', job_id: 10, unit_id: 8 } as Books['holds'][number])
    b.phone_attribution = {
      5: { target_unit: 1, charged_at: day(2), reason: 'time' },
      6: { target_unit: 4, charged_at: day(5), reason: 'time' },
      7: { target_unit: null, charged_at: day(2), reason: 'currency' },
      8: { target_unit: 4, charged_at: day(3), reason: 'task' }
    }
    const [first, second] = merchantQuality(b, '', undefined, now)
    expect([first.cost, second.cost]).toEqual([1070, 940])
    expect([first.weekCost, second.weekCost]).toEqual([737, 940])
    expect(second.pending).toBe(1)
    expect(phoneCosts(b).unassigned.get('USD')?.amount).toBe(70)
    expect(Object.fromEntries(second.counts)).toMatchObject({ 曾降智: 0, 本地移除: 0, 上游删除: 0 })
  })
  it('无对应来源的费用按币种单列，重复绑定的同一个账号只计一次', () => {
    const { b, stock } = sample()
    b.stock.push({ ...stock, id: 4 }, { ...stock, id: 5, product: 'phone', cost: 67, used_at: day(1) },
      { ...stock, id: 6, product: 'phone', cost: 68, account_id: null })
    b.source_history![4] = { degraded_at: day(10) }
    b.phone_attribution = {
      5: { charged_at: day(1), target_unit: null, reason: 'no_source' },
      6: { charged_at: day(2), target_unit: null, reason: 'no_owner' }
    }
    expect(sourceCounts(b, b.stock)).toEqual({ degraded: 1, removed: 1, upstream: 1 })
    const charges = phoneCosts(b)
    expect(charges.allocated.size).toBe(0)
    expect(charges.unassigned.get('CNY')?.amount).toBe(135)
  })
  it('第七天区分过期和延迟交付，晚到的启用不会改写当日库存', () => {
    const { b } = sample()
    b.stock[0].used_at = day(11)
    b.stock[1].used_at = day(12)
    b.stock[1].delivered_at = day(10)
    b.stock[2].expires_at = day(8)
    const [row] = merchantQuality(b, '', undefined, now)
    expect(row).toMatchObject({ activated: 0, stored: 1, inactive: 1, undelivered: 1, mature: 3 })
    expect(row.week).toHaveLength(0)
  })
})
