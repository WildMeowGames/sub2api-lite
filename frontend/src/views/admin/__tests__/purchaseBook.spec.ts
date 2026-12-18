import { describe, expect, it, vi } from 'vitest'
import { minor, type Order } from '@/api/purchaseBook'
import { purchaseSummary } from '../checkout'

vi.mock('@/api/client', () => ({ apiClient: {} }))
describe('个人采购账本', () => {
  it('按成交数量统计账号和接码，分币种累计实付，费用单不算账号', () => {
    const base = { product: 'account', quantity: 4, paid: 2300, currency: 'CNY', status: 'recorded', paid_at: null } as Order
    const orders: Order[] = [base,
      { ...base, product: 'phone', quantity: 9, paid: 700 },
      { ...base, status: 'delivered', quantity: 3, currency: 'USD', paid: 204 },
      { ...base, product: 'fee', quantity: 1, paid: 33 }]
    const summary = purchaseSummary(orders)
    expect(summary).toMatchObject({ count: 4, accounts: 7, phones: 9 })
    expect(Object.fromEntries(summary.totals)).toEqual({ CNY: 3033, USD: 204 })
    expect(purchaseSummary(orders.slice(1, 2))).toMatchObject({ count: 1, accounts: 0, phones: 9 })
  })
  it('未支付或取消的采购不计入已购数量和实付', () => {
    const orders = [{ product: 'account', quantity: 4, paid: null, status: 'pending' },
      { product: 'phone', quantity: 3, paid: 200, status: 'cancelled' }] as Order[]
    const summary = purchaseSummary(orders)
    expect(summary).toMatchObject({ accounts: 0, phones: 0 })
    expect(summary.totals.size).toBe(0)
  })
  it('金额按分保存', () => {
    expect(minor('0.29')).toBe(29)
    expect(minor('68')).toBe(6800)
    expect(minor('0.1')).toBe(10)
    for (const text of ['', '-1', '1.005', 'NaN', '1e9']) expect(() => minor(text)).toThrow()
  })
})
