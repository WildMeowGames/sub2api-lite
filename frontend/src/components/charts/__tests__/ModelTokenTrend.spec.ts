import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { TrendDataPoint } from '@/types'
import ModelTokenTrend from '../ModelTokenTrend.vue'
import { sumUsage, trendLabels } from '../modelTokenTrend'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ locale: { value: 'en' }, t: (key: string) => key })
}))
vi.mock('vue-chartjs', () => ({
  Bar: { name: 'Bar', props: ['data', 'options'], template: '<canvas />' }
}))

function point(model: string, date: string, tokens: number): TrendDataPoint {
  return {
    date, model, total_tokens: tokens, requests: 1, input_tokens: tokens / 4,
    output_tokens: tokens / 4, cache_read_tokens: tokens / 2, cache_creation_tokens: 0,
    cost: 0.3, actual_cost: 0.2, account_cost: 0.1
  }
}

const range = {
  granularity: 'day' as const,
  startDate: '2026-04-01',
  endDate: '2026-04-03',
  rolling: false,
  generatedAt: '2026-04-03T14:15:00'
}

describe('ModelTokenTrend', () => {
  it('stacks actual per-model usage and leaves gaps where there were no requests', async () => {
    const points = [point('a', '2026-04-01', 60), point('b', '2026-04-01', 20), point('b', '2026-04-03', 20)]
    const view = mount(ModelTokenTrend, { props: { ...range, points } })
    const bar = view.findComponent({ name: 'Bar' })
    const { labels, datasets } = bar.props('data')
    expect(labels).toEqual(['2026-04-01', '2026-04-02', '2026-04-03'])
    expect(datasets[0].data).toEqual([60, 0, 0])
    expect(datasets[1].data).toEqual([20, 0, 20])
    expect(bar.props('options').scales.x.stacked).toBe(true)
    expect(bar.props('options').scales.y.stacked).toBe(true)
    const legend = view.findAll('button[aria-pressed]')
    expect(legend[0].text()).toContain('60.0%')
    expect(legend[1].text()).toContain('40.0%')
    const color = datasets[1].backgroundColor
    await legend[1].trigger('click')
    expect(bar.props('data').datasets).toMatchObject([{ label: 'b', data: [20, 0, 20], backgroundColor: color }])
    expect(view.get('strong').text()).toBe('40')
    await legend[1].trigger('click')
    expect(bar.props('data').datasets).toHaveLength(2)
    expect(view.get('strong').text()).toBe('100')
  })

  it('keeps the personal actual-cost breakdown without exposing the admin cost', async () => {
    const points = [point('a', '2026-04-01', 80), point('b', '2026-04-01', 20)]
    const view = mount(ModelTokenTrend, { props: { ...range, points, showAccountCost: false } })
    const legend = () => view.findAll('[role="group"] button')
    expect(legend()[0].text()).toContain('80.0%')
    expect(view.html()).not.toContain('admin.dashboard.accountCost')
    expect(view.text()).toContain('$0.40')
    await view.findAll('button').find(button => button.text() === 'admin.dashboard.metricActualCost')!.trigger('click')
    expect(legend()[0].text()).toContain('$0.20')
    expect(legend()[0].text()).toContain('50.0%')
    expect(view.getComponent({ name: 'Bar' }).props('data').datasets[0].data).toEqual([80, 0, 0])
  })

  it('labels single-model and total tokens with readable units in the tooltip', () => {
    const points = [point('a', '2026-04-01', 1250000), point('b', '2026-04-01', 500)]
    const view = mount(ModelTokenTrend, { props: { ...range, points } })
    const cb = view.getComponent({ name: 'Bar' }).props('options').plugins.tooltip.callbacks
    expect(view.getComponent({ name: 'Bar' }).props('options').scales.y.ticks.callback(5000)).toBe('5K Token')
    expect(view.get('[role="group"] button').text()).toContain('1.25M Token')
    expect(cb.label({ dataset: { label: 'b' }, raw: 500 })).toContain('500 Token')
    expect(cb.footer([{ dataIndex: 0 }])[0]).toContain('1.25M Token')
    expect(view.get('[aria-live] span').attributes('title')).toContain(' Token')
  })

  it('shows both partial hours of a rolling day, without the rest of yesterday', () => {
    const labels = trendLabels({ ...range, granularity: 'hour', rolling: true, points: [] })
    expect(labels).toHaveLength(25)
    expect(labels[0]).toBe('2026-04-02 14:00')
    expect(labels[24]).toBe('2026-04-03 14:00')
  })

  it('weights cache hits by prompt tokens and handles zero volume', () => {
    const a = point('a', '2026-04-01', 100)
    const b = { ...point('b', '2026-04-01', 20), cache_creation_tokens: 10, cache_read_tokens: 0 }
    expect(sumUsage([a, b]).hitRate).toBeCloseTo(50 / 90)
    expect(sumUsage([]).hitRate).toBe(0)
    const empty = mount(ModelTokenTrend, { props: { ...range, points: [] } })
    expect(empty.text()).toContain('admin.dashboard.noUsageRecords')
    expect(empty.find('canvas').exists()).toBe(false)
  })
})
