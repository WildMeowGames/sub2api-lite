import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import { Bar } from 'vue-chartjs'
import type { OpsDashboardOverview, OpsErrorTrendResponse, OpsThroughputTrendResponse } from '@/api/admin/ops'
import OpsPersonalOverview from '../OpsPersonalOverview.vue'

const { listRequestErrors } = vi.hoisted(() => ({ listRequestErrors: vi.fn() }))
vi.mock('@/api/admin/ops', () => ({ opsAPI: { listRequestErrors } }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ locale: ref('en'), t: (key: string) => key })
}))
vi.mock('vue-chartjs', () => ({
  Bar: { name: 'Bar', props: ['data', 'options'], template: '<div />' }
}))

const overview = {
  start_time: '2026-09-10T01:00:00Z', end_time: '2026-09-10T01:03:00Z',
  platform: 'openai', group_id: 7,
  success_count: 9, error_count_total: 3, request_count_total: 12, sla: 98,
  upstream_429_count: 0, upstream_529_count: 0, upstream_error_count_excl_429_529: 0,
  ttft: { avg_ms: 345 }, duration: { avg_ms: 2500 }
} as OpsDashboardOverview

function render(changes: Partial<OpsDashboardOverview> = {}) {
  return mount(OpsPersonalOverview, {
    props: {
      overview: { ...overview, ...changes }, loading: false,
      traffic: {
        bucket: '1m',
        points: [5, 4, 3].map((request_count, i) => ({
          bucket_start: `2026-09-10T01:0${i}:00Z`, request_count
        }))
      } as OpsThroughputTrendResponse,
      errors: {
        bucket: '1m',
        points: [
          { bucket_start: '2026-09-10T09:02:00+08:00', error_count_total: 1 },
          { bucket_start: overview.start_time, error_count_total: 2 }
        ]
      } as OpsErrorTrendResponse
    },
    global: { stubs: { Icon: true } }
  })
}

describe('OpsPersonalOverview', () => {
  beforeEach(() => {
    listRequestErrors.mockReset().mockResolvedValue({ items: [] })
  })

  it('uses all requests for success rate and aligns sparse error buckets by time', async () => {
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('75.00%')
    const bar = wrapper.getComponent(Bar)
    expect(bar.props('data').datasets.map((series: { data: number[] }) => series.data)).toEqual([[3, 4, 2], [2, 0, 1]])
    expect(bar.props('options').scales).toMatchObject({ x: { stacked: true }, y: { stacked: true } })
    const metrics = wrapper.get('section').findAll('button')
    for (const metric of metrics) await metric.trigger('click')
    expect(wrapper.emitted('openRequestDetails')).toEqual([
      [expect.objectContaining({ kind: 'all' })],
      [expect.objectContaining({ kind: 'success', sort: 'ttft_desc' })],
      [expect.objectContaining({ kind: 'success', sort: 'duration_desc' })]
    ])
    wrapper.unmount()
  })

  it('loads the three most recent errors in the snapshot window and opens their details', async () => {
    listRequestErrors.mockResolvedValueOnce({ items: [
      { id: 41, created_at: overview.start_time, requested_model: 'client-model', status_code: 503, message: 'Unavailable' }
    ] })
    const wrapper = render()
    await flushPromises()
    expect(listRequestErrors).toHaveBeenCalledTimes(1)
    expect(listRequestErrors).toHaveBeenCalledWith({
      page: 1, page_size: 3, view: 'all', sort_by: 'created_at', sort_order: 'desc',
      start_time: overview.start_time, end_time: overview.end_time, platform: 'openai', group_id: 7
    })
    const [all, row, upstream] = wrapper.get('[aria-labelledby="ops-recent"]').findAll('button')
    expect(row.text()).toContain('client-model')
    await row.trigger('click')
    await all.trigger('click')
    await upstream.trigger('click')
    expect(wrapper.emitted('openError')).toEqual([[41]])
    expect(wrapper.emitted('openErrorDetails')).toEqual([['request'], ['upstream']])
    wrapper.unmount()
  })

  it('skips the error list when all requests succeed and leaves idle metrics blank', async () => {
    const wrapper = render({ success_count: 12, error_count_total: 0 })
    expect(wrapper.text()).toContain('100.00%')
    expect(wrapper.text()).toContain('admin.ops.personal.noFailures')
    await wrapper.setProps({ overview: { ...overview, request_count_total: 0, success_count: 0, error_count_total: 0 } })
    expect(wrapper.get('strong').text()).toBe('—')
    expect(wrapper.text()).toContain('admin.ops.personal.idle')
    expect(wrapper.findComponent(Bar).exists()).toBe(false)
    expect(listRequestErrors).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('ignores old error results after a time range change', async () => {
    let resolve!: (value: unknown) => void
    listRequestErrors.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const wrapper = render()
    await wrapper.setProps({ overview: { ...overview, success_count: 12, error_count_total: 0 } })
    resolve({ items: [{ id: 99, message: 'stale error' }] })
    await flushPromises()
    expect(wrapper.text()).not.toContain('stale error')
    expect(wrapper.text()).toContain('admin.ops.personal.noFailures')
    wrapper.unmount()
  })
})
