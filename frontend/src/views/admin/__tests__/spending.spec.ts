import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { bookAPI, type Books } from '@/api/purchaseBook'
import PurchaseBooks from '../PurchaseBooks.vue'

const replace = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ replace }) }))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin', () => ({ adminAPI: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/components/account/AccountReview.vue', () => ({ default: {} }))
vi.mock('../MerchantQuality.vue', () => ({ default: {} }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot/></div>' } }))
afterEach(() => vi.restoreAllMocks())

describe('消费清单', () => {
  it('只展示精简的支出明细，按月份或商家筛选后重新汇总', async () => {
    const base = { id: 1, product: 'account', quantity: 3, status: 'recorded', paid: 543,
      currency: 'CNY', shop: '甲店', platform: 'manual', merchant_order: 'ORDER-ONE', paid_at: null }
    const payment = { id: 8, order_id: 1, amount: 543, currency: 'CNY', occurred_at: '2026-11-05T09:00:00Z' }
    vi.spyOn(bookAPI, 'read').mockResolvedValue({
      orders: [base, { ...base, id: 2, shop: '乙店', product: 'phone', quantity: 8, paid: 109, merchant_order: 'ORDER-TWO' }],
      cash: [payment, { ...payment, id: 9, order_id: 2, amount: 109, occurred_at: '2026-12-05T09:00:00Z' }],
      jobs: [], receipts: [], accounts: [], allocations: [], stock: [], holds: []
    } as unknown as Books)
    const w = mount(PurchaseBooks, { props: { section: 'cash' } })
    await flushPromises()
    expect(w.findAll('th').map(el => el.text())).toEqual(['购入时间', '商家', '商家单号', '商品', '实付', '操作'])
    expect(w.findAll('tbody tr')).toHaveLength(2)
    expect(w.text()).toContain('账号 3 个')
    expect(w.text()).toContain('接码 8 份')
    expect(w.text()).toContain('¥6.52')
    expect(w.find('select, input[type=checkbox], input[type=file]').exists()).toBe(false)
    expect(w.text()).not.toMatch(/报销|凭证|导出|付款方|支付方|项目|经办/)
    await w.get('input[type=month]').setValue('2026-12')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.text()).not.toContain('账号 3 个')
    expect(w.text()).toContain('¥1.09')
    await w.get('input[type=month]').setValue('')
    await w.get('input[type=search]').setValue('jiadian')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.text()).toContain('ORDER-ONE')
    await w.get('tbody button').trigger('click')
    expect(replace).toHaveBeenCalledWith({ query: { view: 'orders', order: 1 } })
    await w.get('tbody td:last-child button').trigger('click')
    expect(w.get<HTMLInputElement>('input[inputmode=decimal]').element.value).toBe('5.43')
    w.unmount()
  })
})
