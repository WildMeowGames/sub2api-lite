import { describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { observeClient } from '@/api/clientObservations'
import { readReceipt, orderPhase } from '../receipt'
import { bookAPI, type Order } from '@/api/purchaseBook'
import ReceiptForm from '../ReceiptForm.vue'
import BookAction from '../BookAction.vue'
vi.mock('@/api/clientObservations', () => ({ observeClient: vi.fn() }))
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
  it('首次回执已退款时先存回执，原付款与实际退款同时核对且不入库', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const w = mount(ReceiptForm, { props: { order, history: [] } })
    await w.get('[aria-label="粘贴订单摘要"]').trigger('paste', { clipboardData: { getData: () =>
      '订单号 O-003\n订单状态 已退款\n实付 25.00\n交易号 P-003\n已发货 5 份' } })
    await w.get('form').trigger('submit', { submitter: w.get('button[value="review"]').element })
    await flushPromises()
    expect(w.emitted('review')).toEqual([[3]])
    expect(save).toHaveBeenCalledWith('receipt', expect.objectContaining({
      payment_state: 'refunded', confirm_delivery: false
    }), expect.any(String))
    const o = { ...order, merchant_order: 'O-003' }
    const pay = mount(BookAction, { props: { edit: { action: 'pay', order: o },
      books: { orders: [o], receipts: [{ id: 10, payment_state: 'refunded', order_id: 3, amount: 2500,
        paid_at: '2026-12-01T10:00:00Z', delivered: 5, transaction_no: 'P-003' }] } as any } })
    expect(pay.text()).not.toContain('同时入库')
    const field = (name: string) => pay.findAll('label').find(l => l.text().startsWith(name))!.get('input')
    await field('退款交易号').setValue('R-003')
    await field('退款金额').setValue('26.00')
    await field('退款到账时间').setValue('2026-12-02T20:01:00')
    await pay.get('input[type=checkbox]').setValue(true)
    await pay.get('form').trigger('submit')
    expect(pay.text()).toContain('不能超过原付款')
    expect(save).toHaveBeenCalledTimes(1)
    await field('退款金额').setValue('25.00')
    expect((pay.get('input[type=checkbox]').element as HTMLInputElement).checked).toBe(false)
    await pay.get('input[type=checkbox]').setValue(true)
    await pay.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith('pay', expect.objectContaining({ amount: 2500, transaction_no: 'P-003',
      confirm_delivery: false, refund: expect.objectContaining({ amount: 2500, transaction_no: 'R-003', confirmed: true }) }),
      expect.any(String))
    save.mockRestore()
  })
  it('保存后继续核对付款只写回执，未付款订单不显示该操作', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const w = mount(ReceiptForm, { props: { order, history: [] } })
    expect(w.find('button[value="review"]').exists()).toBe(false)
    await w.get('[aria-label="粘贴订单摘要"]').trigger('paste', { clipboardData: { getData: () => text } })
    await w.get('form').trigger('submit', { submitter: w.get('button[value="review"]').element })
    await flushPromises()
    expect(w.emitted('review')).toEqual([[3]])
    expect(save).toHaveBeenCalledOnce()
    expect(save.mock.calls[0][0]).toBe('receipt')
    save.mockRestore()
  })
  it('付款账单只预填明示的交易资料，变更实付后清除原确认', async () => {
    vi.mocked(observeClient).mockClear()
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const w = mount(BookAction, { props: { edit: { action: 'pay', order } } })
    const bill = '微信支付交易号 WX-001\n实付金额 25.00\n付款时间 2026-12-17 18:12:22\n已发货 5 份\n姓名 private'
    await w.get('[aria-label="粘贴付款账单"]').trigger('paste', { clipboardData: { getData: () => bill } })
    expect(w.text()).toContain('已填入交易号和实付')
    expect(save).not.toHaveBeenCalled()
    const check = w.get('input[type=checkbox]')
    await check.setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('pay', expect.objectContaining({
      transaction_no: 'WX-001', amount: 2500, method: 'wechat', confirm_delivery: false, merchant_order: ''
    }), expect.any(String))
    expect(JSON.stringify(vi.mocked(observeClient).mock.calls)).not.toMatch(/private|WX-001|25.00/)
    await w.findAll('input[inputmode=decimal]').at(-1)!.setValue('24.10')
    expect((check.element as HTMLInputElement).checked).toBe(false)
    save.mockRestore()
  })
  it('账单缺字段、未支付、已退或与回执冲突时保持原字段', async () => {
    const w = mount(BookAction, { props: { edit: { action: 'pay', order },
      books: { orders: [order], receipts: [{ order_id: 3, amount: 2500, method: 'wechat', transaction_no: 'WX-001' }] } as any } })
    for (const value of [
      '交易号 WX-001\n合计应付 25.00', '交易号 WX-001\n实付 25.00\n订单状态 待支付',
      '交易号 WX-001\n实付 25.00\n订单状态 已退款', '支付宝交易号 WX-001\n实付 25.00',
      '交易号 WX-001\n实付 22.00', '交易号 WX-002\n实付 25.00'
    ]) {
      await w.get('[aria-label="粘贴付款账单"]').trigger('paste', { clipboardData: { getData: () => value } })
      expect(w.find('[role=alert]').exists()).toBe(true)
      expect(w.text()).not.toContain('已填入交易号')
      const inputs = w.findAll('input').map(i => (i.element as HTMLInputElement).value)
      expect(inputs).toContain('WX-001')
      expect(inputs).toContain('25.00')
    }
  })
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
  it('16688 的合计应付和商品金额不进实付，不根据流程文字推测发货', () => {
    const page = [
      '订单详情', '订单编号', 'PAY-104 复制', '商品金额 ￥19.44', '数量 ×3', '赠送数量 1',
      '手续费 0.5443 元', '合计应付 ￥19.98', '订单状态 买家已付款', '下单时间 2026-12-17 14:00:00',
      '付款时间 2026-12-17 14:02:05', '卖家已发货', '交易成功', '发货内容', '交易单号 DO-NOT-STORE'
    ].join('\n')
    expect(readReceipt(page)).toEqual({
      merchant_order: 'PAY-104', quantity: '3', payment_fee: '0.5443', page_amount: '19.98',
      payment_state: 'paid', paid_at: '2026-12-17T14:02:05'
    })
  })
  it('链动小铺的订单实际金额配合支付成功时间才可带入实付', () => {
    const page = '订单号：DEMO-A\n购买数量：3\n订单实际金额：20.09 元\n下单时间 2026-12-17 14:00:00'
    expect(readReceipt(page)).toEqual({ merchant_order: 'DEMO-A', quantity: '3', page_amount: '20.09' })
    expect(readReceipt(page + '\n支付成功时间\n2026-12-17 14:02:05')).toMatchObject({
      payment_state: 'paid', amount: '20.09', paid_at: '2026-12-17T14:02:05'
    })
    expect(readReceipt(page + '\n订单状态：未付款').amount).toBeUndefined()
  })
  it('订单金额、已发货张数和未发货张数分开，忽略交付正文', () => {
    const page = '订单号：DEMO-B\n数量: 5\n订单金额: 33.48 元\n订单状态: 已付款\n已发货 3 张，2 张缺卡未发货'
    expect(readReceipt(page)).toEqual({
      merchant_order: 'DEMO-B', quantity: '5', delivered: '3', payment_state: 'paid', page_amount: '33.48'
    })
    expect(() => readReceipt('订单号 DEMO-B\n购买数量 1\n已发货 3 张')).toThrow('交付数量大于')
    expect(readReceipt('订单号 DEMO-B\n卡密：\n支付金额 99.00')).toEqual({ merchant_order: 'DEMO-B' })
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
  it('收货确认单独勾选，数量变化和重新粘贴后必须重核', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const w = mount(ReceiptForm, { props: { order: { ...order, delivered: 1 }, history: [] } })
    const paste = () => w.get('[aria-label="粘贴订单摘要"]').trigger('paste', { clipboardData: { getData: () => text } })
    await paste()
    expect(w.text()).toContain('可补入 1 份')
    const box = w.get('input[type="checkbox"]')
    expect((box.element as HTMLInputElement).checked).toBe(false)
    await box.setValue(true)
    await w.findAll('input[type=number]')[1].setValue('3')
    expect((box.element as HTMLInputElement).checked).toBe(false)
    await box.setValue(true)
    await paste()
    expect((box.element as HTMLInputElement).checked).toBe(false)
    await box.setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('receipt', expect.objectContaining({
      delivered: 2, expected_check: null, confirm_delivery: true
    }), expect.any(String))
    save.mockRestore()
  })
  it('核对付款会显示已保存的收货确认，可撤回并另行手动交付', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(3)
    const books = {
      receipts: [{ id: 7, order_id: 3, payment_state: 'paid', delivered: 2, amount: 2500 }],
      delivery_checks: { 7: { state: 'waiting', revision: 3, target: 2 } },
      orders: [order], stock: []
    } as any
    const w = mount(BookAction, { props: { edit: { action: 'pay', order }, books } })
    const box = w.get('input[type=checkbox]')
    expect((box.element as HTMLInputElement).checked).toBe(true)
    expect(w.text()).toContain('回执已确认收货')
    await box.setValue(false)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('pay', expect.objectContaining({
      receipt_id: 7, expected_check: 3, confirm_delivery: false
    }), expect.any(String))
    const manual = mount(BookAction, { props: { edit: { action: 'deliver', order: { ...order, delivered: 1 } }, books } })
    await manual.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('deliver', expect.objectContaining({
      expected_receipt: 7, expected_delivered: 1, quantity: 1
    }), expect.any(String))
    save.mockRestore()
  })
  it('未支付、已退和单纯费用不能勾选收货', async () => {
    for (const variation of [{ status: 'refunded' }, { product: 'fee' }, { delivered: 2 }]) {
      const w = mount(ReceiptForm, { props: { order: { ...order, ...variation } as Order, history: [] } })
      await w.get('[aria-label="粘贴订单摘要"]').trigger('paste', { clipboardData: { getData: () => text } })
      expect(w.find('input[type=checkbox]').exists()).toBe(false)
    }
  })
  it('保存后可继续选另一类，普通保存依然是单笔采购', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(22)
    const w = mount(BookAction, { props: { edit: { action: 'order' } } })
    const add = w.get('button[value="add"]')
    expect(add.text()).toBe('保存并选接码')
    await w.get('form').trigger('submit', { submitter: add.element })
    await flushPromises()
    expect(w.emitted('saved')).toEqual([[22, 'phone']])
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.emitted('saved')?.[1]).toEqual([22])
    save.mockRestore()
  })
  it('追加商品时携带原单和当前笔数，支付方式与数量仍然独立', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(23)
    const w = mount(BookAction, { props: {
      edit: { action: 'order', withOrder: order },
      books: { orders: [order], receipts: [], stock: [] } as any
    } })
    await w.findAll('select')[0].setValue('phone')
    await w.get('input[type="number"]').setValue(6)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('order', expect.objectContaining({
      product: 'phone', quantity: 6, with_order: order.id, expected_members: 1
    }), expect.any(String))
    expect(w.find('button[value="add"]').exists()).toBe(false)
    save.mockRestore()
  })
  it('已扣费仍可单独标记未交付，带上前次核对版本和服务流水号', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(11)
    const w = mount(BookAction, { props: {
      edit: { action: 'spent_phone', job: { id: 3 }, hold: { id: 11, unit_id: 20 } } as any,
      books: { orders: [], receipts: [], phone_reviews: [
        { id: 12, hold_id: 11, service_ref: 'TEST-REF', reason: 'timeout', delivery: 'unknown' }
      ] } as any
    } })
    await w.findAll('select')[0].setValue('missing')
    expect(w.text()).toContain('交付异常单独保留')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('spent_phone', expect.objectContaining({
      job_id: 3, hold_id: 11, previous_review: 12, review_reason: 'timeout',
      service_ref: 'TEST-REF', delivery_result: 'missing'
    }), expect.any(String))
    save.mockRestore()
  })
  it('任务结束后补记迟到交付，锁定原扣费流水，不再提交消耗操作', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(11)
    const w = mount(BookAction, { props: {
      edit: { action: 'review_phone', job: { id: 3, status: 'done' }, hold: { id: 11, unit_id: 20, state: 'used' } } as any,
      books: { orders: [], receipts: [], phone_reviews: [
        { id: 13, hold_id: 11, billing: 'used', service_ref: 'TEST-REF', reason: 'timeout', delivery: 'missing' }
      ] } as any
    } })
    expect(w.text()).toContain('库存和费用不变')
    expect(w.get('input[maxlength="128"]').attributes('readonly')).toBeDefined()
    expect(w.get('option[value="unknown"]').attributes('disabled')).toBeDefined()
    await w.findAll('select')[0].setValue('received')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledOnce()
    expect(save).toHaveBeenCalledWith('review_phone', expect.objectContaining({
      job_id: 3, hold_id: 11, previous_review: 13, review_reason: 'manual_review',
      service_ref: 'TEST-REF', delivery_result: 'received'
    }), expect.any(String))
    save.mockRestore()
  })
  it('同时复制两笔订单会留下识别失败原因，诊断不包含粘贴内容', async () => {
    vi.mocked(observeClient).mockClear()
    const w = mount(ReceiptForm, { props: { order, history: [] } })
    await w.get('[aria-label="粘贴订单摘要"]').trigger('paste', {
      clipboardData: { getData: () => text + '\n订单号：test_0002' }
    })
    expect(w.get('[role=alert]').text()).toContain('只粘贴一笔')
    expect(observeClient).toHaveBeenCalledWith(expect.objectContaining({
      reason: 'ambiguous_receipt', lines: 13, order: 3, fields: expect.arrayContaining(['merchant_order', 'amount'])
    }))
    expect(JSON.stringify(vi.mocked(observeClient).mock.calls)).not.toMatch(/secret-content|private-data|123456|test_0001/)
  })
})
