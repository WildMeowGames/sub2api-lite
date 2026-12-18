import { afterEach, describe, expect, it, vi } from 'vitest'
import { bookAPI, type Books, type CheckoutAttempt, type Order } from '@/api/purchaseBook'
import { openCheckout, pendingTotals, shopURL } from '../checkout'
import { orderPhase } from '../receipt'

vi.mock('@/api/client', () => ({ apiClient: {} }))
const order = {
  id: 1, product: 'account', quantity: 3, method: 'wechat', currency: 'CNY',
  status: 'pending', url: 'https://www.16688.com.cn/goods/G123', unit_price: 670
} as Order
const waiting = { id: 10, state: 'unconfirmed' } as CheckoutAttempt
afterEach(() => vi.restoreAllMocks())

describe('前往商家结算', () => {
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
