import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'

import DateRangePicker from '../DateRangePicker.vue'

const messages: Record<string, string> = {
  'dates.today': 'Today',
  'dates.yesterday': 'Yesterday',
  'dates.last24Hours': 'Last 24 Hours',
  'dates.last7Days': 'Last 7 Days',
  'dates.last14Days': 'Last 14 Days',
  'dates.last30Days': 'Last 30 Days',
  'dates.thisMonth': 'This Month',
  'dates.lastMonth': 'Last Month',
  'dates.startDate': 'Start Date',
  'dates.endDate': 'End Date',
  'dates.apply': 'Apply',
  'dates.selectDateRange': 'Select date range'
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => messages[key] ?? key,
    locale: ref('en')
  })
}))

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

describe('DateRangePicker', () => {
  it('uses last 24 hours as the default recognized preset', () => {
    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)

    const wrapper = mount(DateRangePicker, {
      props: {
        startDate: formatLocalDate(yesterday),
        endDate: formatLocalDate(now)
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.text()).toContain('Last 24 Hours')
  })

  it('emits range updates with last24Hours preset when applied', async () => {
    const now = new Date()
    const today = formatLocalDate(now)

    const wrapper = mount(DateRangePicker, {
      props: {
        startDate: today,
        endDate: today
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    await wrapper.find('.date-picker-trigger').trigger('click')
    const presetButton = wrapper.findAll('.date-picker-preset').find((node) =>
      node.text().includes('Last 24 Hours')
    )
    expect(presetButton).toBeDefined()

    await presetButton!.trigger('click')
    await wrapper.find('.date-picker-apply').trigger('click')

    const nowAfterClick = new Date()
    const yesterdayAfterClick = new Date(nowAfterClick.getTime() - 24 * 60 * 60 * 1000)
    const expectedStart = formatLocalDate(yesterdayAfterClick)
    const expectedEnd = formatLocalDate(nowAfterClick)

    expect(wrapper.emitted('update:startDate')?.[0]).toEqual([expectedStart])
    expect(wrapper.emitted('update:endDate')?.[0]).toEqual([expectedEnd])
    expect(wrapper.emitted('change')?.[0]).toEqual([
      {
        startDate: expectedStart,
        endDate: expectedEnd,
        preset: 'last24Hours'
      }
    ])
  })
  it('offers only the server-supported windows for live metrics', async () => {
    const wrapper = mount(DateRangePicker, {
      props: { startDate: '', endDate: '', preset: '1m', quickOnly: true, quick: ['1m', '5m'] }
    })
    await wrapper.get('.date-picker-trigger').trigger('click')
    expect(wrapper.find('input').exists()).toBe(false)
    const buttons = wrapper.findAll('.date-picker-preset')
    expect(buttons.map(b => b.text())).toEqual(['dates.lastMinute', 'dates.last5Minutes'])
    await buttons[1].trigger('click')
    await wrapper.get('.date-picker-apply').trigger('click')
    expect(wrapper.emitted('change')?.[0][0]).toMatchObject({ preset: '5m' })
    wrapper.unmount()
  })

  it('does not submit the enclosing form or apply a reversed or oversized range', async () => {
    const wrapper = mount(DateRangePicker, {
      props: { startDate: '2025-10-01', endDate: '2025-10-31', preset: null, maxDays: 31 }
    })
    await wrapper.get('.date-picker-trigger').trigger('click')
    expect(wrapper.findAll('button').every(b => b.attributes('type') === 'button')).toBe(true)
    const apply = wrapper.get('.date-picker-apply')
    const end = wrapper.findAll('input')[1]
    expect(apply.attributes('disabled')).toBeUndefined()
    for (const value of ['2025-09-30', '2025-11-01', '']) {
      await end.setValue(value)
      expect(apply.attributes('disabled')).toBeDefined()
    }
    wrapper.unmount()
  })
})
