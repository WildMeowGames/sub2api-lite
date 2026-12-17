import { describe, expect, it } from 'vitest'
import type { ProcurementOffer } from '@/api/workspace'
import { groupMerchants } from '../procurement'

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

  it('searches the fallback shop name and individual titles, with optional stock filtering', () => {
    const offers = [
      offer('a1', 'a', { sourceStoreName: '', sourceName: 'Test Shop', stockCount: 0 }),
      offer('b1', 'b', { sourceTitle: 'Another product', url: 'javascript:alert(1)', shopUrl: 'data:text/html,unsafe' })
    ]
    expect(groupMerchants(offers, 'Test shop')[0].name).toBe('Test Shop')
    expect(groupMerchants(offers, '', true).map(s => s.id)).toEqual(['b'])
    const [shop] = groupMerchants(offers, ' product ')
    expect(shop.url).toBe('')
    expect(shop.offers[0].url).toBe('')
  })
})
