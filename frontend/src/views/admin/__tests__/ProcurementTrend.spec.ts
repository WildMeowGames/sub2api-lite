import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { dateRange, rangeBounds } from '@/utils/dateRange'
import ProcurementTrend from '../ProcurementTrend.vue'

const api = vi.hoisted(() => ({ priceHistory: vi.fn(), market: vi.fn() }))
vi.mock('@/api/workspace', () => ({ workspaceAPI: api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-chartjs', () => ({ Line: { name: 'TrendLine', props: ['data', 'options'], template: '<div />' } }))

describe('inventory history', () => {
  beforeEach(() => localStorage.clear())
  const at = (i: number) => new Date(1700000000000 + i * 300000).toISOString()
  const props = { product: 'chatgpt-plus' as const, observedAt: at(2), intervalMinutes: 10 }
  it('plots unchanged prices with stock changes and gaps, including zero', async () => {
    api.priceHistory.mockResolvedValue([9, null, 0].map((stock, i) => ({
      at: at(i), interval_minutes: 10, price: 3.5, currency: 'CNY', stock, available: stock !== 0
    })))
    const wrapper = mount(ProcurementTrend, { props: { ...props, link: 'https://example.org/1' } })
    await flushPromises()
    const datasets = wrapper.getComponent({ name: 'TrendLine' }).props('data').datasets
    expect(datasets.map((d: { yAxisID: string }) => d.yAxisID)).toEqual(['y', 'stock'])
    expect(datasets[1].data.map((p: { y: number | null }) => p.y)).toEqual([9, null, 0])
    expect(datasets[1].spanGaps).toBe(false)
    expect(wrapper.text()).toContain('procurement.inventory 0')
    wrapper.unmount()
  })
  it('shows reported totals in the market overview and table', async () => {
    api.market.mockResolvedValue([null, 52].map((stock, i) => ({
      at: at(i), interval_minutes: 10, low: 3, median: 5, stock, stock_samples: i, shops: 2, samples: 3, up: 0, down: 0, flat: 0
    })))
    const wrapper = mount(ProcurementTrend, { props, global: { stubs: { Icon: true } } })
    await flushPromises()
    expect(wrapper.getComponent({ name: 'TrendLine' }).props('data').datasets[2].data[1].y).toBe(52)
    await wrapper.findAll('button').find(b => b.text() === 'procurement.table')!.trigger('click')
    expect(wrapper.findAll('tbody tr').map(row => row.findAll('td')[4].text())).toEqual(['52', '—'])
    wrapper.unmount()
  })
  it('uses the original sampling intervals after changes and remembers the range', async () => {
    api.priceHistory.mockResolvedValue([0, 2, 6].map(i => ({
      at: at(i), interval_minutes: 10, price: 3.5, stock: 1, currency: 'CNY', available: true
    })))
    const item = { ...props, intervalMinutes: 1, link: 'https://example.org/other' }
    const wrapper = mount(ProcurementTrend, { props: item })
    await flushPromises()
    expect(api.priceHistory).toHaveBeenLastCalledWith(props.product, rangeBounds(dateRange('7days')), item.link)
    const chart = wrapper.getComponent({ name: 'TrendLine' })
    const tick = chart.props('options').scales.x.ticks.callback
    const ticks = [0, 20_000].map(value => ({ value }))
    expect(tick(0, 0, ticks)).not.toBe(tick(20_000, 1, ticks))
    const dataset = chart.props('data').datasets[0]
    const stroke = (i: number) => dataset.segment.borderColor({
      p0: { parsed: dataset.data[i] }, p1: { parsed: dataset.data[i + 1] },
      p0DataIndex: i, p1DataIndex: i + 1
    })
    expect(stroke(0)).toBe(dataset.borderColor)
    expect(stroke(1)).toBe('transparent')
    await wrapper.get('.date-picker-trigger').trigger('click')
    await wrapper.findAll('.date-picker-preset').find(b => b.text() === 'dates.last6Hours')!.trigger('click')
    await wrapper.get('.date-picker-apply').trigger('click')
    await flushPromises()
    wrapper.unmount()
    const again = mount(ProcurementTrend, { props: item })
    await flushPromises()
    const { from, to } = api.priceHistory.mock.lastCall![1]
    expect(Date.parse(to) - Date.parse(from)).toBe(6 * 3600_000)
    expect(again.get('.date-picker-trigger').text()).toContain('dates.last6Hours')
    again.unmount()
  })
})
