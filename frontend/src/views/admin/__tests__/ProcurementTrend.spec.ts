import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ProcurementTrend from '../ProcurementTrend.vue'

const api = vi.hoisted(() => ({ priceHistory: vi.fn(), market: vi.fn() }))
vi.mock('@/api/workspace', () => ({ workspaceAPI: api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-chartjs', () => ({ Line: { name: 'TrendLine', props: ['data', 'options'], template: '<div />' } }))

describe('inventory history', () => {
  beforeEach(() => localStorage.clear())
  const at = (i: number) => new Date(1700000000000 + i * 300000).toISOString()
  const props = { product: 'chatgpt-plus' as const, observedAt: at(2) }
  it('plots unchanged prices with stock changes and gaps, including zero', async () => {
    api.priceHistory.mockResolvedValue([9, null, 0].map((stock, i) => ({
      at: at(i), price: 3.5, currency: 'CNY', stock, available: stock !== 0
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
      at: at(i), low: 3, median: 5, stock, stock_samples: i, shops: 2, samples: 3, up: 0, down: 0, flat: 0
    })))
    const wrapper = mount(ProcurementTrend, { props, global: { stubs: { Icon: true } } })
    await flushPromises()
    expect(wrapper.getComponent({ name: 'TrendLine' }).props('data').datasets[2].data[1].y).toBe(52)
    await wrapper.findAll('button').find(b => b.text() === 'procurement.table')!.trigger('click')
    expect(wrapper.findAll('tbody tr').map(row => row.findAll('td')[4].text())).toEqual(['52', '—'])
    wrapper.unmount()
  })
})
