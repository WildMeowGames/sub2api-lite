import { describe, expect, it } from 'vitest'
import type { Books, Order } from '@/api/purchaseBook'
import { deliveryTarget, purchaseProgress, purchaseSet } from '../checkout'

const order = {
  id: 1, product: 'account', quantity: 3, method: 'wechat', currency: 'CNY',
  status: 'pending', url: 'https://www.16688.com.cn/goods/G123', unit_price: 670
} as Order

describe('采购批次', () => {
  it('同次采购独立汇总两类交付，保留取消和退款的单据但不算在待收数量里', () => {
    const books = {
      purchase_sets: { 1: 1, 2: 1, 3: 1, 4: 1 },
      orders: [
        { ...order, quantity: 10, paid_at: '2026-12-18', status: 'partial', delivered: 4 },
        { ...order, id: 2, quantity: 6, product: 'phone', method: 'alipay' },
        { ...order, id: 3, status: 'cancelled' }, { ...order, id: 4, status: 'refunded' },
        { ...order, id: 5 }
      ]
    } as unknown as Books
    const set = purchaseSet(books, 2)
    expect(set.first).toBe(1)
    expect(set.orders).toHaveLength(4)
    expect(purchaseProgress(set.orders)).toEqual([
      { product: 'account', planned: 10, paid: 10, delivered: 4 },
      { product: 'phone', planned: 6, paid: 0, delivered: 0 }
    ])
    expect(purchaseSet(books, 5).orders.map(o => o.id)).toEqual([5])
  })
  it('未发货退款只减少应收数量，实付份数和原始采购计划保留', () => {
    const partial = { ...order, status: 'delivery_closed', paid_at: '2026-12-18', cancelled_delivery: 1, delivered: 2, refunded: 666 }
    expect(deliveryTarget(partial)).toBe(2)
    expect(deliveryTarget({ ...partial, cancelled_delivery: 0 })).toBe(3)
    expect(purchaseProgress([partial])).toEqual([{ product: 'account', planned: 3, paid: 3, delivered: 2, returned: 1 }])
    expect(deliveryTarget({ ...partial, cancelled_delivery: 3, delivered: 0 })).toBe(0)
  })
})
