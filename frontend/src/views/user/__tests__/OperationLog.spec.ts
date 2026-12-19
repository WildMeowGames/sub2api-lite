import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import OperationLog from '../OperationLog.vue'
import { diagnosticRow, displayValue, summary, type OperationEntry } from '../operationLog'
const get = vi.hoisted(() => vi.fn())
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
const row: OperationEntry = {
  id: -134, occurred_at: '2026-12-18T09:15:33.000301Z', trace_id: 'tx-421', scope: 'account',
  step: 'check', outcome: 'attention', reason: 'audio_unsupported', account_id: 3,
  info: { source: 'automatic_check', before: 'healthy', after: 'degraded', http_status: 400 }
}
describe('操作日志', () => {
  beforeEach(() => { get.mockReset() })
  it('可从异常定位到同一操作的所有步骤', async () => {
    get.mockResolvedValue({ data: [row] })
    const w = mount(OperationLog)
    await flushPromises()
    expect(w.text()).toContain('正常 → 降智')
    await w.get('select[aria-label="操作结果"]').setValue('problems')
    await flushPromises()
    expect(get.mock.calls[1][1].params.outcome).toBe('problems')
    await w.get('button[title*="查看完整过程"]').trigger('click')
    await flushPromises()
    expect(get.mock.calls[2][1].params.trace).toBe('tx-421')
    expect(get.mock.calls[2][1].params.outcome).toBeUndefined()
    w.unmount()
  })
  it('同一微秒中的记录可连续翻页，保留负号与时间精度', async () => {
    get.mockResolvedValueOnce({ data: Array.from({ length: 51 }, (_, i) => ({ ...row, id: -i - 1 })) })
      .mockResolvedValueOnce({ data: [{ ...row, id: -51 }] })
    const w = mount(OperationLog)
    await flushPromises()
    expect(w.findAll('tbody tr')).toHaveLength(50)
    await w.findAll('button').find(b => b.text() === '加载更早记录')!.trigger('click')
    await flushPromises()
    expect(get.mock.calls[1][1].params).toMatchObject({ before: row.occurred_at, before_id: -50 })
    expect(w.findAll('tbody tr')).toHaveLength(51)
    w.unmount()
  })
  it('历史采购区分付款时间和下单时间', () => {
    expect(summary({ ...row, step: 'import_order', reason: '', info: { time_source: 'created_at' } })).toBe('按下单时间记账')
    expect(displayValue('time_source', 'paid_at')).toBe('付款时间')
  })
  it('按整单金额和真实次数显示查询日志', () => {
    expect(summary({ ...row, reason: '', info: { attempt: 2, quoted_total: 2009 } })).toContain('应付 ¥20.09 · 第 2 次')
  })
  it('同名的收货等待状态不会显示为待本人授权', () => {
    const event = { ...row, reason: '', step: 'delivery_check', info: { before: 'waiting', after: 'applied', delivery_target: 6, quantity: 2 } }
    expect(summary(event)).toBe('待核对付款 → 已核对入库 · 累计收货 6 份 · 新增 2 份')
  })
  it('授权错误显示定位码，字段仅显示类型名称', () => {
    expect(displayValue('missing', ['account_id', 'refresh_token'])).toBe('账号标识、续期令牌')
    expect(summary({ ...row, reason: 'request_failed', info: { error_code: 'OPENAI_OAUTH_SESSION_NOT_FOUND' } })).toContain('OPENAI_OAUTH_SESSION_NOT_FOUND')
  })
  it('扣费和是否实际收到分别显示', () => {
    expect(summary({ ...row, step: 'phone_review', reason: 'timeout',
      info: { billing: 'used', delivery_result: 'missing' } })).toBe('已扣费 · 未收到 · 等待超时')
  })
  it('识别跳过的授权任务', () => {
    expect(displayValue('job_status', 'skipped')).toBe('已跳过')
  })
  it('仅在展开时显示本机关联资料，导出的历史事件不混入当前资料', async () => {
    const local = { merchant_order: 'DEMO-ORDER', email: 'demo@example.invalid' }
    get.mockResolvedValue({ data: [{ ...row, local }] })
    const w = mount(OperationLog)
    await flushPromises()
    expect(w.text()).not.toContain('DEMO-ORDER')
    await w.get('tbody button[aria-expanded]').trigger('click')
    expect(w.text()).toContain('DEMO-ORDER')
    expect(diagnosticRow({ ...row, local })).toEqual(row)
    w.unmount()
  })
})
