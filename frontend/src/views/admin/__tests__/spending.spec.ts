import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { bookAPI, type Books } from '@/api/purchaseBook'
import PurchaseBooks from '../PurchaseBooks.vue'

const { replace, showSuccess, showInfo, showError } = vi.hoisted(() => ({ replace: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn(), showError: vi.fn() }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ replace }) }))
vi.mock('vue-i18n', async (original) => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/api/admin', () => ({ adminAPI: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showInfo, showError }) }))
vi.mock('@/components/account/AccountReview.vue', () => ({ default: { props: ['account'], template: '<div data-testid="review">{{ account.id }}</div>' } }))
vi.mock('../MerchantQuality.vue', () => ({ default: {} }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot/></div>' } }))
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })

describe('消费清单', () => {
  it('全选包含已登录、封禁和二验行，直接提交批量登录，由后台自动跳过', async () => {
    const stock = Array.from({ length: 6 }, (_, i) => ({ id: i + 1, order_id: 1, product: 'account',
      label: 'bulk-' + i + '@example.invalid', state: i === 4 ? 'ready' : 'used',
      account_id: i === 4 ? null : i + 1, currency: 'CNY', cost: 100 }))
    const accounts = stock.filter(s => s.account_id).map(s => ({ id: s.account_id, name: s.label, email: s.label,
      status: s.id === 2 ? 'error' : 'active', upstream_at: s.id === 3 ? '2026-12-19T00:00:00Z' : '' }))
    const jobs = [
      { id: 2, account_id: 2, status: 'failed', reason: 'network' },
      { id: 4, account_id: 4, status: 'failed', reason: 'email_verification_required' },
      { id: 6, account_id: 6, status: 'checking', phase: 'login_password' }
    ]
    vi.spyOn(bookAPI, 'read').mockResolvedValue({ stock, jobs, accounts, orders: [], holds: [], cash: [],
      receipts: [], delivery_units: { 2: true, 5: true } } as unknown as Books)
    const save = vi.spyOn(bookAPI, 'save').mockResolvedValue(2)
    const w = mount(PurchaseBooks, { props: { section: 'stock' } })
    await flushPromises()
    const bulk = w.findAll('button').find(b => b.text().startsWith('批量登录'))!
    expect(bulk.attributes('disabled')).toBeDefined()
    await w.get('thead input[type=checkbox]').setValue(true)
    expect(w.findAll('tbody input[type=checkbox]:checked')).toHaveLength(6)
    expect(bulk.text()).toContain('6')
    expect(bulk.attributes('disabled')).toBeUndefined()
    await bulk.trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledTimes(1)
    expect(save).toHaveBeenCalledWith('login', { unit_ids: [1, 2, 3, 4, 5, 6] })
    expect(showSuccess).toHaveBeenCalledWith('已加入 2 个后台登录任务，其余自动跳过')
    expect(w.text()).not.toMatch(/继续登录|重新授权|需要本人授权/)
    w.unmount()
  })

  it('库存合并登录进度，每行只显示一次名称和邮箱，隐藏空分类', async () => {
    const stock = [1, 2, 3].map(id => ({ id, order_id: id, product: 'account', label: 'demo' + id + '@example.invalid',
      suggested_name: '名字' + id, state: id === 3 ? 'reserved' : 'used', account_id: id === 3 ? null : id,
      phone_verified: true, currency: 'CNY', cost: 400, phone_cost: 70, total_cost: 470 }))
    const accounts = stock.slice(0, 2).map(s => ({ id: s.id, name: s.suggested_name, email: s.label }))
    const jobs = [
      { id: 10, unit_id: 1, account_id: 1, status: 'done', phase: 'inventory_imported', reason: 'timeout' },
      { id: 11, unit_id: 2, account_id: 2, status: 'done', phase: 'inventory_imported', reason: 'account_deactivated' },
      { id: 12, unit_id: 3, status: 'failed', reason: 'email_verification_required' },
      { id: 13, account_id: 10, proposed_name: '独立授权', status: 'waiting' }
    ]
    vi.spyOn(bookAPI, 'read').mockResolvedValue({ stock, jobs, orders: [], holds: [], cash: [], accounts, receipts: [] } as unknown as Books)
    const w = mount(PurchaseBooks, { props: { section: 'stock' } })
    await flushPromises()
    expect(w.findAll('tbody tr')).toHaveLength(3)
    const first = w.get('tbody tr')
    expect(first.text().match(/名字1/g)).toHaveLength(1)
    expect(first.text().match(/demo1@example.invalid/g)).toHaveLength(1)
    expect(first.text()).toContain('已登录')
    expect(first.text()).toContain('¥4.70')
    expect(first.get('a').attributes('href')).toBe('/usage?view=activity&job=10')
    expect(w.text()).not.toMatch(/关联账号|登录任务|补发|待入库|已作废|已过期/)
    expect(w.text()).toContain('独立授权')
    await first.get('td:nth-child(2) button').trigger('click')
    expect(w.get('[data-testid=review]').text()).toBe('1')
    await first.get('button[aria-expanded]').trigger('click')
    expect(w.text()).toContain('已手动关联')
    expect(w.text()).not.toMatch(/原登录结果|连接超时|上游已停用|已封禁/)
    const filters = w.get('[aria-label="库存状态"]').findAll('button')
    expect(filters.map(b => b.text().replace(/\s/g, ''))).toEqual(['全部3', '已登录2', '需二验1'])
    await filters[2].trigger('click')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.get('tbody tr').text()).toContain('需要邮箱验证码')
    expect(w.get('tbody tr').text()).not.toMatch(/重试|继续|重新授权/)
    w.unmount()
  })

  it('只展示精简的支出明细，按时间范围或商家筛选后重新汇总', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 19, 12))
    const base = { id: 1, product: 'account', quantity: 3, merchant_id: 15, status: 'recorded', paid: 543,
      currency: 'CNY', shop: '甲店', platform: 'manual', merchant_order: 'ORDER-ONE', paid_at: null }
    const payment = { id: 8, order_id: 1, amount: 543, currency: 'CNY', occurred_at: '2026-11-05T09:00:00Z' }
    vi.spyOn(bookAPI, 'read').mockResolvedValue({
      orders: [base, { ...base, id: 2, shop: '乙店', product: 'phone', quantity: 8, paid: 109, merchant_order: 'ORDER-TWO' }],
      cash: [payment, { ...payment, id: 9, order_id: 2, amount: 109, occurred_at: '2026-12-05T09:00:00Z' }],
      jobs: [], receipts: [], accounts: [], stock: [], holds: []
    } as unknown as Books)
    const w = mount(PurchaseBooks, { props: { section: 'orders' } })
    await flushPromises()
    expect(w.findAll('th').map(el => el.text())).toEqual(['购入时间', '商家', '商品', '商家单号', '实付', '库存', '操作'])
    expect(w.findAll('tbody tr')).toHaveLength(2)
    expect(w.text()).toContain('账号 3 个')
    expect(w.text()).toContain('接码 8 份')
    expect(w.text()).toContain('¥6.52')
    expect(w.find('input[type=checkbox], input[type=file]').exists()).toBe(false)
    expect(w.text()).not.toMatch(/报销|凭证|导出|付款方|支付方|项目|经办/)
    await w.get('.date-picker-trigger').trigger('click')
    const dates = w.findAll('input[type=date]')
    await dates[0].setValue('2026-12-01')
    await dates[1].setValue('2026-12-05')
    await w.get('.date-picker-apply').trigger('click')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.text()).not.toContain('账号 3 个')
    expect(w.text()).toContain('¥1.09')
    await w.get('.date-picker-trigger').trigger('click')
    await w.get('.date-picker-actions .date-picker-preset').trigger('click')
    expect(w.findAll('tbody tr')).toHaveLength(2)
    await w.get('input[type=search]').setValue('jiadian')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.text()).toContain('ORDER-ONE')
    await w.get('tbody button').trigger('click')
    expect(replace).toHaveBeenCalledWith({ path: '/admin/procurement', query: { view: 'orders', merchant: 15 } })
    await w.get('tbody td:last-child button').trigger('click')
    expect(w.get<HTMLInputElement>('input[inputmode=decimal]').element.value).toBe('5.43')
    w.unmount()
  })
})
