import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import OperationLog from '../OperationLog.vue'
import { summary, type OperationEntry } from '../operationLog'
const get = vi.hoisted(() => vi.fn())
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
  it('按整单金额和真实次数显示查询日志', () => {
    expect(summary({ ...row, reason: '', info: { attempt: 2, quoted_total: 2009 } })).toContain('应付 ¥20.09 · 第 2 次')
  })
})
