import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { bookAPI } from '@/api/purchaseBook'
import type { ProcurementOffer } from '@/api/workspace'
import BookAction from '../BookAction.vue'
import PurchaseRecord from '../PurchaseRecord.vue'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot/><slot name="footer"/></div>' } }))
afterEach(() => vi.restoreAllMocks())

const offer = { sourceId: 'ldxp-demo', sourceStoreName: '测试店', sourceTitle: '示例',
  url: 'https://wzyp.cn/item/demo', price: 6.7, currency: 'CNY', stockCount: 0 } as ProcurementOffer

describe('购后登记', () => {
  it('按粘贴行数记账，已下架商品也可按实付入库，不再询价', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(12)
    const open = vi.spyOn(window, 'open')
    const w = mount(PurchaseRecord, { props: { offer, product: 'openai-phone-verification' } })
    await w.get('textarea').setValue(' first \r\n\r\nsecond\n')
    await w.get('input[inputmode=decimal]').setValue('12.93')
    expect(w.find('details').exists()).toBe(false)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('record_purchase', expect.objectContaining({
      shop: '测试店', source_id: 'ldxp-demo', product: 'phone', quantity: 2, amount: 1293,
      unit_price: 670, items: ['first', 'second']
    }), expect.any(String))
    expect(open).not.toHaveBeenCalled()
    expect(w.emitted('saved')).toEqual([[12]])
    for (const field of ['merchant_order', 'transaction_no', 'method', 'at', 'operator_name', 'payment_fee', 'project', 'payer']) {
      expect(save.mock.calls[0][1]).not.toHaveProperty(field)
    }
  })
  it('明确填零时显示零元并可入库，空白与负数均不提交', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(12)
    const w = mount(PurchaseRecord, { props: { offer } })
    await w.get('textarea').setValue('a----b----c')
    for (const value of ['', '-1']) {
      await w.get('input[inputmode=decimal]').setValue(value)
      await w.get('form').trigger('submit')
      expect(save).not.toHaveBeenCalled()
    }
    await w.get('input[inputmode=decimal]').setValue('0')
    expect(w.text()).toContain('实付 ¥0.00')
    expect(w.text()).toContain('平均每份 ¥0.00')
    await w.get('form').trigger('submit')
    expect(save).toHaveBeenCalledWith('record_purchase', expect.objectContaining({ amount: 0, quantity: 1 }), expect.any(String))
  })
  it('更正历史实付只提交原金额和新金额，不显示虚构的入库进度', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(5)
    const w = mount(BookAction, { props: { edit: { action: 'correct',
      order: { id: 7, status: 'recorded', product: 'account', paid: 123, currency: 'CNY', shop: '示例' },
      cash: { id: 5, amount: 123 }
    } as any } })
    expect(w.text()).not.toContain('已入库')
    const amount = w.get<HTMLInputElement>('input[inputmode=decimal]')
    expect(amount.element.value).toBe('1.23')
    await amount.setValue('1.29')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(save).toHaveBeenCalledWith('correct', { order_id: 7, cash_id: 5, previous: 123, amount: 129 }, expect.any(String))
  })
  it('拒绝重复行和缺少实付的批次，保留输入便于修改', async () => {
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(11)
    const w = mount(PurchaseRecord, { props: { offer } })
    await w.get('textarea').setValue('a----b----c\na----b----c')
    await w.get('form').trigger('submit')
    expect(save).not.toHaveBeenCalled()
    await w.get('input[inputmode=decimal]').setValue('1')
    await w.get('form').trigger('submit')
    expect(w.text()).toContain('内容重复')
    expect(save).not.toHaveBeenCalled()
    await w.get('textarea').setValue('')
    expect(w.find('input[type=number]').exists()).toBe(false)
    await w.get('form').trigger('submit')
    expect(save).not.toHaveBeenCalled()
    expect(w.text()).toContain('未识别到有效交付内容')
    await w.get('textarea').setValue('a----b----c')
    await w.get('form').trigger('submit')
    expect(save).toHaveBeenCalledWith('record_purchase', expect.objectContaining({
      product: 'account', quantity: 1, amount: 100, items: ['a----b----c']
    }), expect.any(String))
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
})
