import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ProcurementTrend from '../ProcurementTrend.vue'

const api = vi.hoisted(() => ({ trend: vi.fn() }))
vi.mock('@/api/workspace', () => ({ workspaceAPI: api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-chartjs', () => ({ Line: { name: 'TrendLine', props: ['data', 'options'], template: '<div />' } }))

vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))

describe('PriceAI trend', () => {
  const props = { product: 'chatgpt-plus' as const, observedAt: '2026-12-17T10:41:56Z' }
  const feed = {
    sampledAt: props.observedAt,
    dates: Array.from({ length: 8 }, (_, i) => '2026-12-' + (10 + i)),
    lowest: [2, null, null, null, 3.91, 3.91, 3.6, 3.69],
    average: [3, null, null, null, 4.014, 4.026, 3.768, 3.698]
  }
  beforeEach(() => {
    localStorage.clear()
    api.trend.mockReset().mockResolvedValue(feed)
  })
  const render = () => mount(ProcurementTrend, { props, global: { stubs: { Icon: true } } })
  it('keeps source dates, missing samples and the exact PriceAI series', async () => {
    const wrapper = render()
    await flushPromises()
    const chart = () => wrapper.getComponent({ name: 'TrendLine' }).props('data')
    expect(api.trend).toHaveBeenCalledWith('chatgpt-plus')
    expect(chart().labels).toEqual(feed.dates.slice(-7).map(d => d.slice(5)))
    expect(chart().datasets[0].data).toEqual(feed.lowest.slice(-7))
    expect(chart().datasets[1].data).toEqual(feed.average.slice(-7))
    expect(chart().datasets[0].spanGaps).toBe(false)
    await wrapper.findAll('button')[1].trigger('click')
    expect(chart().datasets[1].data).toEqual(feed.average)
    await wrapper.findAll('button')[2].trigger('click')
    expect(wrapper.get('tbody tr').text()).toContain('¥3.698')
    expect(wrapper.findAll('tbody tr')).toHaveLength(8)
    expect(api.trend).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })
  it('never displays the previous product when a different feed fails', async () => {
    const wrapper = render()
    await flushPromises()
    api.trend.mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.setProps({ product: 'openai-phone-verification' })
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('3.698')
    expect(wrapper.findComponent({ name: 'TrendLine' }).exists()).toBe(false)
    wrapper.unmount()
  })
})
