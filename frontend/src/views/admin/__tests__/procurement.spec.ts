import { describe, expect, it } from 'vitest'
import type { ProcurementOffer } from '@/api/workspace'
import { clampQuantity, groupMerchants, quantityRange } from '../procurement'

function offer(id: string, sourceId: string, changes: Partial<ProcurementOffer> = {}): ProcurementOffer {
  return {
    id, sourceId, sourceStoreName: '同名店', sourceName: '商家', sourceTitle: '同一件商品',
    price: 5, currency: 'CNY', stockCount: 10, status: 'in_stock', effectiveStatus: 'available',
    url: 'https://item.example/' + id, shopUrl: 'https://shop.example/' + sourceId,
    sourceUpdatedAt: '', capturedAt: '', minOrderQuantity: null, platformSalesText: '',
    ...changes
  }
}

describe('procurement merchant cards', () => {
  it('keeps identical titles and shop names separate by merchant, preserving each offer', () => {
    const shops = groupMerchants([
      offer('a1', 'a'), offer('b1', 'b', { price: 4 }),
      offer('a2', 'a', { price: 3 }), offer('c1', 'c', { price: 1, stockCount: 0 })
    ])
    expect(shops.map(s => s.id)).toEqual(['a', 'b', 'c'])
    expect(shops[0].offers.map(o => o.id)).toEqual(['a2', 'a1'])
  })

  it('matches display names only, including pinyin, initials and multiple words', () => {
    const offers = [
      offer('a1', 'a', { sourceStoreName: '', sourceName: 'Test Shop', stockCount: 0 }),
      offer('b1', 'b', { sourceStoreName: '传统AI', sourceTitle: 'Another product', url: 'javascript:alert(1)', shopUrl: 'data:text/html,unsafe' })
    ]
    expect(groupMerchants(offers, 'Test shop')[0].name).toBe('Test Shop')
    expect(groupMerchants(offers, '', true).map(s => s.id)).toEqual(['b'])
    expect(groupMerchants(offers, 'product')).toHaveLength(0)
    expect(groupMerchants(offers, 'CHUANTONG ai')).toHaveLength(1)
    const [shop] = groupMerchants(offers, ' ctai ')
    expect(shop.url).toBe('')
    expect(shop.offers[0].url).toBe('')
  })
})

describe('Plus purchase quantities', () => {
  it('uses store limits and clamps invalid or out-of-range quantities', () => {
    const row = offer('a', 'a', { minOrderQuantity: 2, stockCount: 15 })
    const range = quantityRange(row, { minimum: 3, maximum: 5 })
    expect([1, 3.5, 4, 99].map(q => clampQuantity(q, range))).toEqual([3, 3, 4, 5])
    expect(quantityRange(row, { minimum: 3 }).maximum).toBe(15)
    expect(quantityRange(row, { minimum: 16 }).disabled).toBe(true)
    expect(quantityRange(row, { maximum: 0 }).disabled).toBe(true)
    expect(quantityRange({ ...row, status: 'out_of_stock' }).disabled).toBe(true)
  })
})
