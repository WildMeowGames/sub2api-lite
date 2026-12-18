import { afterEach, describe, expect, it, vi } from 'vitest'
import { bookAPI, type Books, type CheckoutAttempt, type Order } from '@/api/purchaseBook'
import { checkSelection, deliveryTarget, latestReview, openCheckout, pendingTotals, purchaseProgress, purchaseSet, shopURL } from '../checkout'
import type { PurchaseLimits } from '@/api/workspace'
import { orderPhase } from '../receipt'

vi.mock('@/api/client', () => ({ apiClient: {} }))
const order = {
  id: 1, product: 'account', quantity: 3, method: 'wechat', currency: 'CNY',
  status: 'pending', url: 'https://www.16688.com.cn/goods/G123', unit_price: 670
} as Order
const waiting = { id: 10, state: 'unconfirmed' } as CheckoutAttempt
afterEach(() => vi.restoreAllMocks())

describe('前往商家结算', () => {
  const now = Date.parse('2026-12-18T09:00:00Z')
  const limits: PurchaseLimits = {
    trace_id: 'demo', checked_at: new Date(now).toISOString(), minimum: 2, maximum: 4,
    stock: { state: 'ready' }, payment: { state: 'ready' }, methods: ['wechat'],
    estimate: { quantity: 3, method: 'wechat', progress: { state: 'ready' }, total: 1998 }
  }
  it('按所选数量和方式比较最新整单价，过期、未公开或变更的报价不会串用', () => {
    const check = (data: PurchaseLimits, method = 'wechat', qty = 3, at = now) =>
      checkSelection(order, 2009, method, qty, data, at)
    expect(check(limits)).toMatchObject({ changed: true, total: 1998, blocked: '' })
    expect(check({ ...limits, stock: { state: 'hidden' }, maximum: null }).total).toBe(1998)
    expect(check(limits, 'wechat', 3, now + 300001).total).toBeUndefined()
    expect(check(limits, 'wechat', 2).total).toBeUndefined()
    expect(check(limits, 'wechat', 5).blocked).toContain('可购范围')
    expect(check(limits, 'alipay').blocked).toContain('不可用')
    expect(check({ ...limits, pending: true }).total).toBeUndefined()
    expect(check({ ...limits, maximum: 0 }).blocked).toContain('无可购库存')
    expect(check({ ...limits, payment: { state: 'failed' } }).total).toBeUndefined()
  })
  it('已确认未下单的旧核对不再带入付款', () => {
    const books = { checkouts: { 1: waiting }, checkout_reviews: { 10: { total: 1998 } } } as unknown as Books
    expect(latestReview(books, 1)?.total).toBe(1998)
    books.checkouts![1] = { ...waiting, state: 'not_ordered' }
    expect(latestReview(books, 1)).toBeUndefined()
  })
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
  it('只合计本次商家整单报价，剔除未知结果、已付和待核对记录', () => {
    const orders = [order, { ...order, id: 2 }, { ...order, id: 3, method: 'alipay' },
      { ...order, id: 4, currency: 'USD' }, { ...order, id: 5, status: 'paid' },
      { ...order, id: 6 }, { ...order, id: 7, merchant_order: 'OUT-1' }]
    const books = { quotes: { 1: { method: 'wechat', quantity: 3, total: 2009 },
      2: { method: 'wechat', quantity: 1, total: 670 }, 3: { method: 'wechat', quantity: 3, total: 2009 } },
      checkouts: { 6: waiting } } as unknown as Books
    expect(pendingTotals(orders, books)).toEqual([
      { currency: 'CNY', method: 'wechat', count: 2, quoted: 1, total: 2009 },
      { currency: 'CNY', method: 'alipay', count: 1, quoted: 0, total: 0 },
      { currency: 'USD', method: 'wechat', count: 1, quoted: 0, total: 0 }
    ])
    expect(orderPhase(order, waiting)).toBe('review')
    expect(orderPhase(order, { ...waiting, state: 'not_ordered' })).toBe('pending')
  })
  it('未发货退款只减少应收数量，实付份数和原始采购计划保留', () => {
    const partial = { ...order, status: 'delivery_closed', paid_at: '2026-12-18', cancelled_delivery: 1, delivered: 2, refunded: 666 }
    expect(deliveryTarget(partial)).toBe(2)
    expect(deliveryTarget({ ...partial, cancelled_delivery: 0 })).toBe(3)
    expect(purchaseProgress([partial])).toEqual([{ product: 'account', planned: 3, paid: 3, delivered: 2, returned: 1 }])
    expect(deliveryTarget({ ...partial, cancelled_delivery: 3, delivered: 0 })).toBe(0)
  })
  it('结算进度保存成功才前往商品页', async () => {
    const link = { click: vi.fn(), href: '', rel: '' }
    const tab = { document: { createElement: () => link, body: { append: vi.fn() } }, close: vi.fn() }
    vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    const save = vi.spyOn(bookAPI, 'save').mockImplementation(async () => {
      expect(link.click).not.toHaveBeenCalled()
      return 1
    })
    await openCheckout(order)
    expect(save).toHaveBeenCalledWith('checkout', { order_id: 1, previous_checkout: null })
    expect(link.click).toHaveBeenCalledOnce()
    expect(link.href).toBe(order.url)
    expect(link.rel).toContain('noreferrer')
    expect(tab.close).not.toHaveBeenCalled()
    const choice = { quantity: 2, method: 'alipay', accept_changes: true, review_trace: 'trace', expected_total: 1332 }
    save.mockResolvedValue(1)
    await openCheckout(order, undefined, choice)
    expect(save).toHaveBeenLastCalledWith('checkout', { order_id: 1, previous_checkout: null, ...choice })
  })
  it('旧窗口、未确认、网络失败或弹窗被拦截都不重复打开商家页', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const save = vi.spyOn(bookAPI, 'save').mockRejectedValue(new Error('网络异常'))
    await expect(openCheckout(order, waiting)).rejects.toThrow('原单')
    expect(open).not.toHaveBeenCalled()
    await expect(openCheckout(order)).rejects.toThrow('拦截')
    expect(save).not.toHaveBeenCalled()
    const tab = { document: { createElement: vi.fn() }, close: vi.fn() }
    open.mockReturnValue(tab as unknown as Window)
    await expect(openCheckout(order, { ...waiting, state: 'not_ordered' })).rejects.toThrow('网络异常')
    expect(tab.close).toHaveBeenCalledOnce()
    expect(save).toHaveBeenCalledOnce()
    expect(save).toHaveBeenCalledWith('checkout', { order_id: 1, previous_checkout: 10 })
    expect(tab.document.createElement).not.toHaveBeenCalled()
    expect(shopURL('https://wzyp.cn/item/ABC123')).toBe(true)
    expect(shopURL('https://wzyp.cn/item/ABC123?redirect=1')).toBe(false)
  })
})
