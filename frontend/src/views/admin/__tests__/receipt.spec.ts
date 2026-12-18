import { describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { readReceipt, orderPhase } from '../receipt'
import { bookAPI, type Order } from '@/api/purchaseBook'
import ReceiptForm from '../ReceiptForm.vue'
import BookAction from '../BookAction.vue'
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot/></div>' } }))
const order = {
  id: 3,
  quantity: 5,
  unit_price: 500,
  payment_id: null,
  status: 'pending',
  currency: 'CNY',
  shop: '演示',
  platform: '16688',
  product: 'account',
  method: 'wechat',
  delivered: 0,
  merchant_order: null
} as unknown as Order
const text = [
  '订单号：test_0001',
  '支付状态 已支付',
  '支付方式',
  '支付宝支付',
  '实付金额：￥16.00 元',
  '购买数量 4',
  '已发货数量：2',
  '交易号：demo-transaction',
  '付款时间：2026-12-17 11:12:22',
  '联系电话：123456',
  '查单密码：private-data',
  '卡密：secret-content'
].join('\n')
describe('付款后回执', () => {
  it('只接受标有明确含义的单笔订单字段', () => {
    expect(readReceipt(text)).toEqual({
      merchant_order: 'test_0001',
      payment_state: 'paid',
      method: 'alipay',
      amount: '16.00',
      quantity: '4',
      delivered: '2',
      transaction_no: 'demo-transaction',
      paid_at: '2026-12-17T11:12:22'
    })
    expect(() => readReceipt(text + '\n订单号：test_0002')).toThrow('只粘贴一笔')
    expect(() => readReceipt('已付款\n￥10.00')).toThrow('未识别到')
  })
  it('只读取明示的手续费并保留小数精度', () => {
    expect(readReceipt('订单号 A-007\n实付金额 19.98\n手续费 ￥0.5443')).toEqual({
      merchant_order: 'A-007', amount: '19.98', payment_fee: '0.5443'
    })
    expect(readReceipt('订单号 A-007\n交易手续费：0.5443\n交易号 TX-123')).toEqual({
      merchant_order: 'A-007', transaction_no: 'TX-123', payment_fee: '0.5443'
    })
    expect(readReceipt('订单号 A-007\n应付 20.09\n手续费 3%')).toEqual({ merchant_order: 'A-007' })
  })
  it('不把未付款、退款、商品单价或总数量当成交付', () => {
    expect(readReceipt('订单号 A-007\n付款状态：未支付\n商品单价：2.19\n购买数量 6')).toEqual({
      merchant_order: 'A-007',
      payment_state: 'pending',
      quantity: '6'
    })
    expect(readReceipt('订单号 A-007\n订单状态：已退款').payment_state).toBe('refunded')
    expect(readReceipt('订单号 A-007\n订单状态：已完成\n金额：999\n已交付数量：0')).toEqual({
      merchant_order: 'A-007',
      delivered: '0'
    })
    expect(orderPhase(order)).toBe('pending')
    expect(orderPhase({ ...order, merchant_order: 'test_0001' })).toBe('review')
    expect(orderPhase({ ...order, merchant_order: 'test_0001', status: 'partial' })).toBe('partial')
  })
  it('粘贴时仅提交摘要，付款和库存需另行确认', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const wrapper = mount(ReceiptForm, { props: { order, history: [] } })
    await wrapper
      .find('[aria-label="粘贴订单摘要"]')
      .trigger('paste', { clipboardData: { getData: () => text } })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledOnce()
    expect(save).toHaveBeenCalledWith(
      'receipt',
      expect.objectContaining({ order_id: 3, platform: '16688', amount: 1600, quantity: 4, delivered: 2 }),
      expect.any(String)
    )
    expect(JSON.stringify(save.mock.calls)).not.toMatch(/secret-content|private-data|123456/)
    expect(wrapper.emitted('saved')).toEqual([[3]])
    save.mockRestore()
  })
  it('付款核对预填回执的实际数量、方式和金额，默认不自动入库', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const wrapper = mount(BookAction, {
      props: {
        edit: { action: 'pay', order: { ...order, merchant_order: 'test_0001' } },
        books: {
          receipts: [
            {
              id: 7,
              order_id: 3,
              payment_state: 'paid',
              method: 'alipay',
              amount: 1600,
              transaction_no: 'test-01',
              quantity: 4,
              delivered: 2
            }
          ],
          orders: [order],
          stock: []
        } as any
      }
    })
    expect(wrapper.text()).toContain('已收到 2 份')
    expect(wrapper.text()).toContain('已核实差异')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith(
      'pay',
      expect.objectContaining({
        method: 'alipay',
        amount: 1600,
        quantity: 4,
        receipt_id: 7,
        confirm_delivery: false
      }),
      expect.any(String)
    )
    save.mockRestore()
  })
})
