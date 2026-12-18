import { describe, expect, it } from 'vitest'
import type { Books, Order } from '@/api/purchaseBook'
import { purchaseProgress, purchaseSet } from '../checkout'

const order = {
  id: 1, product: 'account', quantity: 3, method: 'wechat', currency: 'CNY',
  status: 'pending', url: 'https://www.16688.com.cn/goods/G123', unit_price: 670
} as Order

describe('采购批次', () => {
  it('同次采购独立汇总两类交付，取消的单据不计入待收数量', () => {
    const books = {
      purchase_sets: { 1: 1, 2: 1, 3: 1 },
      orders: [
        { ...order, quantity: 10, paid_at: '2026-12-18', status: 'partial', delivered: 4 },
        { ...order, id: 2, quantity: 6, product: 'phone', method: 'alipay' },
        { ...order, id: 3, status: 'cancelled' },
        { ...order, id: 5 }
      ]
    } as unknown as Books
    const set = purchaseSet(books, 2)
    expect(set.first).toBe(1)
    expect(set.orders).toHaveLength(3)
    expect(purchaseProgress(set.orders)).toEqual([
      { product: 'account', planned: 10, paid: 10, delivered: 4 },
      { product: 'phone', planned: 6, paid: 0, delivered: 0 }
    ])
    expect(purchaseSet(books, 5).orders.map(o => o.id)).toEqual([5])
  })
})
