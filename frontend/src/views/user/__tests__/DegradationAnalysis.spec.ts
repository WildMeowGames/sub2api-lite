import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import DegradationAnalysis from '../DegradationAnalysis.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/components/account/AccountReview.vue', () => ({
  default: { props: ['account', 'event'], template: '<span data-test="event">{{event}}</span>' }
}))
const row = { id: 33, account_id: 6, name: '样本账号', shop: '甲店', merchant_id: 8,
  prior_verdict: 'healthy', observed_at: '2026-12-17T06:15:11Z', verdict: 'healthy', coverage: 'paired',
  peak: 4, starts: 5, five_rate: 1.8, seven_rate: null, interval_minutes: '2', model: 'test', age_hours: 23 }
const first = { data: { rows: [row], uncertain: 4, truncated: true } }

describe('降智与正常时段对照', () => {
  beforeEach(() => {
    get.mockReset()
    get.mockResolvedValueOnce({ data: { accounts: [], orders: [] } }).mockResolvedValueOnce(first)
  })
  afterEach(() => window.history.replaceState({}, '', '/'))
  it('商家入口带入来源，打开正常样本时使用所选检测编号', async () => {
    window.history.replaceState({}, '', '/degradation?merchant=8')
    const w = mount(DegradationAnalysis)
    await flushPromises()
    expect(get.mock.calls[1][1].params.merchant).toBe(8)
    await w.get('tbody button').trigger('click')
    expect(w.get('[data-test="event"]').text()).toBe('33')
    w.unmount()
  })
  it('加载更早记录时合并分组，保留全时段无法确认数量', async () => {
    get.mockResolvedValueOnce({ data: { rows: [{ ...row, id: 31, verdict: 'degraded' }], uncertain: null, truncated: false } })
    const w = mount(DegradationAnalysis)
    await flushPromises()
    const more = w.findAll('button').find(b => b.text().includes('加载更早'))!
    await more.trigger('click')
    await flushPromises()
    expect(get.mock.calls[2][1].params.before).toBe(33)
    expect(w.findAll('tbody tr')).toHaveLength(2)
    expect(w.text()).toContain('1 / 2 · 50.0%')
    expect(w.text()).toContain('无法确认4')
    expect(w.text()).not.toContain('加载更早')
    w.unmount()
  })
  it('更早一页断网时保留当前明细，筛选已变化时禁止两批条件混入', async () => {
    get.mockRejectedValueOnce(new Error('断网'))
    const w = mount(DegradationAnalysis)
    await flushPromises()
    const more = w.findAll('button').find(b => b.text().includes('加载更早'))!
    await more.trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('断网')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    await w.get('select').setValue('-1')
    expect(more.attributes('disabled')).toBeDefined()
    w.unmount()
  })
})
