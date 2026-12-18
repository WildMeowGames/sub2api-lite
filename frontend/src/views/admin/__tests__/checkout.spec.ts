import { describe, expect, it } from 'vitest'
import type { Order } from '@/api/purchaseBook'
import { purchaseMonth, purchaseSummary } from '../checkout'

describe('个人采购汇总', () => {
  it('按本地购入时间归月，并分别统计两种支出', () => {
    const month = purchaseMonth(new Date(2026, 0, 1, 0, 1).toISOString())
    expect(month).toBe('2026-01')
    const orders = [
      { product: 'account', paid: 27566, quantity: 66, currency: 'CNY' },
      { product: 'phone', paid: 7053, quantity: 79, currency: 'CNY' }
    ] as Order[]
    const result = purchaseSummary(orders)
    expect(result.totals.get('CNY')).toBe(34619)
    expect(result.accountTotals.get('CNY')).toBe(27566)
    expect(result.phoneTotals.get('CNY')).toBe(7053)
  })
})
