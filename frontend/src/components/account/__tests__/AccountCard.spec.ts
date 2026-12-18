import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountCard from '../AccountCard.vue'
import type { AccountListItem, AccountUsageInfo } from '@/types'

vi.mock('@/api/admin/accounts', () => ({ update: vi.fn(), refreshOpenAIQuota: vi.fn(), resetOpenAIQuota: vi.fn() }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: { value: 'zh' }, t: (key: string) => key }) }))

function mountCard() {
  return mount(AccountCard, {
    props: {
      account: { id: 42, name: 'Demo', platform: 'openai', type: 'oauth', priority: 7, status: 'active', schedulable: false } as AccountListItem,
      selected: false, pending: false, now: Date.now(), usageLoading: false,
      usage: { updated_at: '2026-12-17T10:41:56Z', five_hour: { utilization: 30 }, seven_day: { utilization_unknown: true } } as AccountUsageInfo
    },
    global: { stubs: { Icon: true } }
  })
}

describe('personal account card', () => {
  it('shows actual automatic concurrency and only shows a limit for fixed mode', async () => {
    const card = mountCard()
    const account = { ...card.props('account'), current_concurrency: 6, concurrency: 10 }
    await card.setProps({ account })
    expect(card.text()).toContain('自动并发 6')
    expect(card.text()).not.toContain('6/10')
    await card.setProps({ account: { ...account, extra: { concurrency_mode: 'fixed' } } })
    expect(card.text()).toContain('固定 6/10')
  })

  it('keeps unknown usage distinct from a zero reading', () => {
    const card = mountCard()
    expect(card.text()).toContain('30%')
    expect(card.text()).toContain('—')
    expect(card.text()).not.toContain('undefined%')
  })

  it('shows the four quota actions, actual sampling time, priority and statistics on a full card', async () => {
    const card = mountCard()
    expect(card.get('time').attributes('datetime')).toBe('2026-12-17T10:41:56Z')
    expect(card.get('[data-testid="account-priority-value"]').text()).toBe('7')
    expect(card.get('.quota-actions').findAll('button')).toHaveLength(4)
    expect(card.find('[data-testid="referral-open"]').exists()).toBe(false)
    await card.get('[data-testid="query-usage"]').trigger('click')
    await card.get('[data-testid="card-stats"]').trigger('click')
    expect(card.emitted('query')).toHaveLength(1)
    expect(card.emitted('stats')).toHaveLength(1)
    expect(card.emitted('details')).toBeUndefined()
    await card.setProps({ usageLoading: true })
    expect(card.get('[data-testid="query-usage"]').attributes('disabled')).toBeDefined()
  })

  it('keeps the existing meters and basic actions in compact mode', async () => {
    const card = mountCard()
    await card.setProps({ compact: true })
    expect(card.find('.quota-actions, time, [data-testid="account-priority-cell"], [data-testid="card-stats"]').exists()).toBe(false)
    expect(card.text()).toContain('5h')
    expect(card.text()).toContain('7d')
    expect(card.text()).toContain('详情')
    await card.setProps({ compact: false })
    expect(card.find('.quota-actions').exists()).toBe(true)
  })

  it('overlays usage and time on one track per window and hides times in compact mode', async () => {
    const card = mountCard()
    const five = '2026-12-17T14:30:00Z'
    const seven = '2026-12-19T06:00:00Z'
    const now = Date.parse('2026-12-17T12:00:00Z')
    await card.setProps({ now, usage: {
      five_hour: { utilization: 32, resets_at: five }, seven_day: { utilization: 73, resets_at: seven }
    } as AccountUsageInfo })
    const widths = () => card.findAll('.quota-track').map(track => [
      (track.get('.quota-used').element as HTMLElement).style.width,
      (track.get('.quota-remaining').element as HTMLElement).style.width
    ])
    expect(widths()).toEqual([['32%', '50%'], ['73%', '25%']])
    expect(card.findAll('time').map(el => el.text())).toEqual(['2小时30分', '1天18小时'])
    expect(card.findAll('time').map(el => el.attributes('datetime'))).toEqual([five, seven])
    await card.setProps({ compact: true, now: now + 30 * 60_000 })
    expect(widths()[0]).toEqual(['32%', '40%'])
    expect(card.find('time').exists()).toBe(false)
    expect(card.text()).not.toContain('距重置')
    expect(card.findAll('[title*="重置时间"]').map(el => el.attributes('title'))).toEqual([
      expect.stringContaining(five), expect.stringContaining(seven)
    ])
    await card.get('.quota-remaining').trigger('click')
    expect(card.emitted('details')).toHaveLength(1)
    await card.setProps({ compact: false })
    expect(card.findAll('time').map(el => el.text())).toEqual(['2小时0分', '1天17小时'])
  })

  it('counts down to zero without changing the last usage reading or inventing a reset time', async () => {
    const card = mountCard()
    const at = '2026-12-17T13:00:00Z'
    const end = Date.parse(at)
    await card.setProps({ now: end - 2 * 60_000, usage: {
      five_hour: { utilization: 100, resets_at: at }, seven_day: { utilization: 0, resets_at: 'invalid' }
    } as AccountUsageInfo })
    expect(card.findAll('.quota-remaining')).toHaveLength(1)
    expect(card.get('time').text()).toBe('2分钟')
    await card.setProps({ now: end - 15_000 })
    expect(card.get('time').text()).toBe('<1分钟')
    await card.setProps({ now: end + 15_000 })
    expect(card.get('time').text()).toBe('待更新')
    expect(card.get('.quota-remaining').attributes('style')).toContain('width: 0%')
    expect(card.text()).toContain('100%')
  })

  it('keeps time independent from unknown usage and clamps both fills to the track', async () => {
    const card = mountCard()
    const now = Date.parse('2026-12-17T12:00:00Z')
    await card.setProps({ now, usage: {
      five_hour: { utilization_unknown: true, resets_at: '2026-12-17T17:10:00Z' },
      seven_day: { utilization: 101, resets_at: null }
    } as AccountUsageInfo })
    expect(card.findAll('.quota-fill')).toHaveLength(2)
    expect(card.get('.quota-remaining').attributes('style')).toContain('width: 100%')
    expect(card.get('.quota-used').attributes('style')).toContain('width: 100%')
    expect(card.get('time').text()).toBe('5小时10分')
    expect(card.text()).toContain('101%')
  })

  it('keeps manual sampling available without data and omits OAuth actions for keys', async () => {
    const card = mountCard()
    await card.setProps({ usage: null, usageError: 'Failed' })
    expect(card.find('time').exists()).toBe(false)
    expect(card.get('[role="alert"]').text()).toContain('quotaRefreshFailedUnknown')
    await card.get('[data-testid="query-usage"]').trigger('click')
    expect(card.emitted('query')).toHaveLength(1)
    await card.setProps({ account: { ...card.props('account'), type: 'apikey' } })
    expect(card.find('.quota-actions').exists()).toBe(false)
    expect(card.find('[data-testid="account-priority-cell"]').exists()).toBe(true)
  })

  it('separates selecting an account from resuming it', async () => {
    const card = mountCard()
    expect(card.text()).toContain('已暂停')
    await card.get('input').setValue(true)
    expect(card.emitted('select')).toHaveLength(1)
    expect(card.emitted('schedule')).toBeUndefined()
    await card.get('[role="switch"]').trigger('click')
    expect(card.emitted('schedule')).toHaveLength(1)
  })
})
