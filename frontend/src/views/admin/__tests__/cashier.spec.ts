import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { bookAPI, type Books, type Order } from '@/api/purchaseBook'
import type { ProcurementOffer } from '@/api/workspace'
import { cashierState, merchantResult, paymentWindow } from '../cashier'
import PurchaseRow from '../PurchaseRow.vue'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showInfo: vi.fn(), showWarning: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (s: string) => s }) }))

const offer = { id: 'demo', sourceId: 'shop', stockCount: 6, price: 6.7, currency: 'CNY',
  url: 'https://wzyp.cn/item/test', status: 'in_stock' } as ProcurementOffer
const render = () => mount(PurchaseRow, { props: { product: 'openai-phone-verification', method: 'wechat', offer, offset: 30 } })
function mockWindow() {
  const doc = document.implementation.createHTMLDocument()
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  const tab = { document: doc, close: vi.fn(), closed: false }
  vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
  return { doc, tab, click }
}
afterEach(() => vi.restoreAllMocks())

describe('商品卡片直接付款', () => {
  it('未获弹窗时不创建订单', async () => {
    vi.spyOn(window, 'open').mockReturnValue(null)
    const buy = vi.spyOn(bookAPI, 'purchase')
    const w = render()
    await w.find('button[title]').trigger('click')
    expect(w.text()).toContain('允许弹出')
    expect(buy).not.toHaveBeenCalled()
  })
  it('按库存修正数量，商家上调总价时再次点击才接受', async () => {
    const { doc, click } = mockWindow()
    const buy = vi.spyOn(bookAPI, 'purchase').mockResolvedValueOnce({ state: 'price', total: 4050 })
      .mockResolvedValueOnce({ state: 'ready', id: 23, total: 4050, url: 'https://pay.example.com/p' })
    const w = render()
    await w.get('input').setValue('10')
    await w.get('button[title]').trigger('click')
    await flushPromises()
    expect(buy).toHaveBeenCalledWith(expect.objectContaining({ quantity: 6, offset: 30, product: 'openai-phone-verification' }),
      'wechat', expect.any(String), 4020, undefined)
    expect(w.text()).toContain('40.50')
    expect(click).not.toHaveBeenCalled()
    await w.get('button[title]').trigger('click')
    await flushPromises()
    expect(buy.mock.calls[1][3]).toBe(4050)
    expect(doc.querySelector('a')?.href).toBe('https://pay.example.com/p')
    expect(w.emitted('created')).toEqual([[23]])
  })
  it('前置验证仅打开已选商品', async () => {
    const { doc } = mockWindow()
    vi.spyOn(bookAPI, 'purchase').mockResolvedValueOnce({ state: 'browser', id: 24 })
    const w = render()
    await w.get('button[title]').trigger('click')
    await flushPromises()
    expect(doc.querySelector('a')?.href).toBe(offer.url)
    expect(w.emitted('created')).toEqual([[24]])
  })
  it('付款结果只指向本单，不拼接联系方式或密码', () => {
    const { click } = mockWindow()
    expect(() => paymentWindow().visit('javascript:void(0)')).toThrow()
    expect(click).not.toHaveBeenCalled()
    const o = { platform: 'wzyp', merchant_order: 'demo-1' } as Order
    expect(merchantResult(o, 'pending')).toBeUndefined()
    expect(merchantResult(o, 'paid')).toBe('https://wzyp.cn/order/result/demo-1')
    expect(merchantResult({ ...o, merchant_order: '../other' }, 'paid')).toBeUndefined()
    const books = { cashier_states: { 1: 'browser' }, receipts: [{ order_id: 1, payment_state: 'paid' }] } as unknown as Books
    expect(cashierState(books, 1)).toBe('paid')
  })
})
