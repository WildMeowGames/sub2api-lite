import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import BookAction from '../BookAction.vue'
import type { Quote } from '@/api/purchaseBook'
import { cashCSV, paymentFee, type Cash } from '@/api/purchaseBook'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/workspace', () => ({ workspaceAPI: { purchaseLimits: request } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot /></div>' } }))
const quote = {
  quantity: 3, product: 'chatgpt-plus', offset: 0,
  offer: { url: 'https://wzyp.cn/item/demo', sourceStoreName: '示例', currency: 'CNY', price: 6.70, stockCount: 9 }
} as Quote
function render() {
  return mount(BookAction, { props: { edit: { action: 'order', quote } } })
}
const partial = {
  pending: true, minimum: 1, maximum: 9, unit_price: 650, trace_id: 'mock-123',
  price: { state: 'ready' }, stock: { state: 'ready' }, payment: { state: 'retrying', reason: 'network' }
}
const ready = { ...partial, pending: false, methods: ['wechat', 'alipay'], payment: { state: 'ready' },
  estimate: { quantity: 3, method: 'wechat', total: 2009, buyer_fee: true, fee: '0.59', progress: { state: 'ready' } } }

describe('商家询价和手续费', () => {
  beforeEach(() => { localStorage.clear(); vi.useFakeTimers(); request.mockReset() })
  afterEach(() => { vi.useRealTimers() })
  it('网络慢时保留已确认的库存和价格，按商家整单金额展示', async () => {
    request.mockResolvedValueOnce(partial).mockRejectedValueOnce({ status: 0 }).mockResolvedValue(ready)
    const w = render()
    await flushPromises()
    expect(w.text()).toContain('9 份')
    expect(w.text()).toContain('¥6.50')
    expect(w.text()).toContain('自动重试')
    await vi.advanceTimersByTimeAsync(410)
    expect(w.text()).toContain('正在重新连接')
    expect(w.text()).toContain('9 份')
    await vi.advanceTimersByTimeAsync(1010)
    expect(w.text()).toContain('商家应付合计 ¥20.09')
    expect(w.text()).toContain('已含手续费 0.59')
    expect(w.get('button.btn-primary').attributes('disabled')).toBeUndefined()
    expect(request.mock.calls.map(a => a[2])).toEqual(['start','poll','poll'])
    w.unmount()
  })
  it('更改数量和支付方式会使旧结果失效，关闭后停止轮询', async () => {
    request.mockResolvedValueOnce(ready).mockResolvedValue(partial)
    const w = render()
    await flushPromises()
    await w.get('input[type="number"]').setValue(2)
    await w.get('select').setValue('alipay')
    expect(w.text()).not.toContain('商家应付合计 ¥20.09')
    await vi.advanceTimersByTimeAsync(305)
    expect(request.mock.calls[1][4]).toEqual({ method:'alipay', quantity:2 })
    w.unmount()
    await vi.advanceTimersByTimeAsync(30000)
    expect(request).toHaveBeenCalledTimes(2)
  })
  it('未确认与无货分开，确认售罄时阻止保存，允许手动刷新', async () => {
    request.mockResolvedValueOnce({ ...partial, pending:false, maximum:0 }).mockResolvedValue(ready)
    const w = render()
    await flushPromises()
    expect(w.text()).toContain('商家可购数量不足')
    expect(w.get('button.btn-primary').attributes('disabled')).toBeDefined()
    await w.get('button[type="button"]').trigger('click')
    await flushPromises()
    expect(request.mock.calls[1][2]).toBe('retry')
    expect(w.text()).toContain('商家应付合计')
    w.unmount()
  })
  it('商家要求本人验证时保留市场参考，仅经明确选择允许保存计划', async () => {
    const challenge = { state: 'failed', reason: 'verification_required' }
    request.mockResolvedValue({ pending: false, stock: challenge, price: challenge, payment: { state: 'blocked' } })
    const w = render()
    await flushPromises()
    expect(w.text()).toContain('商家要求本人验证')
    expect(w.text()).toContain('按市场报价估算 ¥20.10')
    expect(w.text()).not.toContain('可购数量不足')
    expect(w.get('a').attributes('href')).toBe(quote.offer.url)
    expect(w.get('button.btn-primary').attributes('disabled')).toBeDefined()
    await w.get('input[type="checkbox"]').setValue(true)
    expect(w.get('button.btn-primary').attributes('disabled')).toBeUndefined()
    await vi.advanceTimersByTimeAsync(60000)
    expect(request).toHaveBeenCalledOnce()
    w.unmount()
  })
  it('店铺仅支持支付宝时切换支付偏好并按选定份数重新询价', async () => {
    const single = { ...ready, methods: ['alipay'], estimate: undefined }
    request.mockResolvedValueOnce(single).mockResolvedValue({
      ...single, estimate: { ...ready.estimate, total: 2005, fee: '0.546', method: 'alipay' }
    })
    const w = render()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(320)
    expect(request.mock.calls[1][4]).toEqual({ method: 'alipay', quantity: 3 })
    expect(w.text()).toContain('商家应付合计 ¥20.05')
    expect(w.text()).toContain('已含手续费 0.546 元')
    w.unmount()
  })
  it('保留四位手续费，金额列只计算实际付款', () => {
    expect(paymentFee('0.5443',1998)).toBe('0.5443')
    expect(paymentFee('',1998)).toBeUndefined()
    expect(() => paymentFee('20',1998)).toThrow()
    const csv=cashCSV([{amount:1998,payment_fee:0.5443,files:[],occurred_at:'2026-12-01'} as unknown as Cash])
    expect(csv).toContain('"19.98","0.5443"')
  })
})
