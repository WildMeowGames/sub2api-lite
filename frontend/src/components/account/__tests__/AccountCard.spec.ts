import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountCard from '../AccountCard.vue'
import type { AccountListItem, AccountUsageInfo } from '@/types'

vi.mock('@/api/admin/accounts', () => ({ update: vi.fn(), refreshOpenAIQuota: vi.fn(), resetOpenAIQuota: vi.fn() }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value, formatCompactNumber: String }))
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
  it('holds account actions until the first access check completes', async () => {
    const card = mountCard()
    await card.setProps({ accessPending: true })
    expect(card.find('[role=switch], [data-testid=query-usage], [title="common.edit"]').exists()).toBe(false)
    expect(card.get('[data-testid="card-actions"]').text()).not.toMatch(/恢复|测试|重授权|刷新/)
    await card.setProps({ accessPending: false })
    expect(card.find('[data-testid=query-usage]').exists()).toBe(true)
  })

  it('保留封禁时最后读数，过了重置时间也不清零，不显示操作开关', async () => {
    const card = mountCard()
    const confirmed = '2026-01-10T01:02:03Z'
    await card.setProps({ overview: {
      category: 'deleted', testable: false, refreshable: false, schedulable: false, five_full: false, seven_full: false,
      deletion: { confirmed_at: confirmed, source: 'renew', five_used: 0, seven_used: 93, seven_reset: '2026-01-11T00:00:00Z' }
    }, now: Date.parse('2026-02-01T12:00:00Z') })
    for (const compact of [true, false]) {
      await card.setProps({ compact })
      expect(card.text()).toContain('已封禁')
      const snap = card.get('[data-testid="access-snapshot"]')
      expect(snap.text()).toContain(confirmed)
      expect(snap.text()).toContain('5h 已用0%')
      expect(snap.text()).toContain('7d 已用93%')
      expect(card.find('[role=switch], [data-testid=query-usage], .quota-recovery').exists()).toBe(false)
    }
  })

  it('需二验保留首次验证类型、时间和最后额度，缺失值不会显示为零', async () => {
    const card = mountCard()
    const at = '2026-12-18T12:34:56Z'
    await card.setProps({ overview: {
      category: 'verification', testable: false, refreshable: false, schedulable: false, five_full: false, seven_full: false,
      verification: { confirmed_at: at, source: 'renew', reason: 'email_verification_required', five_used: 11 }
    } })
    for (const compact of [true, false]) {
      await card.setProps({ compact })
      expect(card.text()).toContain('需二验')
      expect(card.text()).toContain('邮箱验证')
      expect(card.text()).toContain(at)
      expect(card.text()).toContain('5h 已用11%')
      expect(card.text()).toContain('7d 已用暂无数据')
      expect(card.find('[data-testid=query-usage]').exists()).toBe(false)
      expect(card.find('[role=switch]').exists()).toBe(false)
      expect(card.text()).not.toContain('admin.accounts.training')
      const actions = card.get('[data-testid="card-actions"]')
      expect(actions.text()).not.toMatch(/恢复|测试|刷新/)
      await actions.get('[data-testid="manual-reauth"]').trigger('click')
      expect(card.emitted('reauth')).toBeTruthy()
    }
  })

  it('shows actual automatic concurrency and only shows a limit for fixed mode', async () => {
    const card = mountCard()
    const account = { ...card.props('account'), current_concurrency: 6, concurrency: 10 }
    await card.setProps({ account })
    expect(card.get('[data-testid="concurrency"]').text()).toContain('请求中6')
    expect(card.classes()).toContain('border-emerald-500')
    expect(card.text()).not.toContain('6/10')
    await card.setProps({ account: { ...account, extra: { concurrency_mode: 'fixed' } } })
    expect(card.get('[data-testid="concurrency"]').text()).toContain('请求中6/10')
    await card.setProps({ liveCount: 0, selected: true })
    expect(card.get('[data-testid="concurrency"]').text()).toContain('固定0/10')
    expect(card.classes()).not.toContain('border-emerald-500')
    expect(card.classes()).toContain('ring-2')
    await card.setProps({ liveCount: null })
    expect(card.text()).not.toContain('请求中')
    expect(card.get('[data-testid="concurrency"]').text()).toContain('—/10')
  })

  it('shows an authentication error and identifies the old quota without marking audio degraded', async () => {
    const card = mountCard()
    await card.setProps({
      account: { ...card.props('account'), status: 'error', error_message: 'HTTP 401' },
      usage: { ...card.props('usage'), error_code: 'unauthenticated' } as AccountUsageInfo,
      overview: {
        category: 'abnormal', testable: false, schedulable: false, five_full: false, seven_full: false,
        audio: { checked_at: '2026-12-18T04:00:00Z', verdict: 'inconclusive', http_status: 401, reason: 'upstream', automatic: false }
      }
    })
    expect(card.text()).toContain('异常 401')
    expect(card.get('[role="alert"]').text()).toContain('401 认证失败，显示上次额度')
    expect(card.get('[data-testid="audio-check"]').text()).toContain('401 认证失败')
    await card.setProps({ compact: true })
    expect(card.text()).toContain('异常 401')
    expect(card.text()).not.toContain('降智禁用')
  })

  it('keeps unknown usage distinct from a zero reading', () => {
    const card = mountCard()
    expect(card.text()).toContain('30%')
    expect(card.text()).toContain('—')
    expect(card.text()).not.toContain('undefined%')
  })

  it('keeps quota controls and shows refresh and statistics in the action row', async () => {
    const card = mountCard()
    expect(card.get('time').attributes('datetime')).toBe('2026-12-17T10:41:56Z')
    expect(card.find('[data-testid="account-priority-cell"]').exists()).toBe(false)
    expect(card.get('.quota-actions').findAll('button')).toHaveLength(3)
    expect(card.get('[data-testid="card-actions"] [data-testid="query-usage"]').text()).toBe('刷新')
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
    expect(card.find('.quota-actions, time, [data-testid="account-priority-cell"]').exists()).toBe(false)
    expect(card.get('[data-testid="card-stats"]').text()).toBe('统计')
    expect(card.get('[data-testid="query-usage"]').text()).toBe('刷新')
    expect(card.text()).toContain('5h')
    expect(card.text()).toContain('7d')
    expect(card.text()).toContain('详情')
    await card.setProps({ compact: false })
    expect(card.find('.quota-actions').exists()).toBe(true)
  })

  it('shows only usage before exhaustion and warns from 80% without rounding up to full', async () => {
    const card = mountCard()
    const resets_at = '2026-12-17T13:00:00Z'
    const now = Date.parse(resets_at) - 60 * 60_000
    await card.setProps({ now, usage: {
      five_hour: { utilization: 79.9, resets_at }, seven_day: { utilization: 80, resets_at }
    } as AccountUsageInfo })
    const fills = card.findAll('.quota-used')
    expect(fills[0].classes()).toContain('bg-[#12b981]')
    expect(fills[1].classes()).toContain('bg-[#f2a51b]')
    expect(card.find('.quota-recovery').exists()).toBe(false)
    await card.setProps({ usage: { five_hour: { utilization: 99.9, resets_at } } as AccountUsageInfo })
    expect(card.text()).toContain('99%')
    expect(card.get('.quota-used').attributes('style')).toContain('width: 99.9%')
    expect(card.find('.quota-recovery').exists()).toBe(false)
  })

  it('fills only the exhausted window as reset approaches, including in compact mode', async () => {
    const card = mountCard()
    const five = '2026-12-17T14:30:00Z'
    const seven = '2026-12-19T06:00:00Z'
    const now = Date.parse('2026-12-17T12:00:00Z')
    await card.setProps({ now, usage: {
      five_hour: { utilization: 100, resets_at: five }, seven_day: { utilization: 73, resets_at: seven }
    } as AccountUsageInfo })
    const widths = () => card.findAll('.quota-track').map(track => [
      (track.get('.quota-used').element as HTMLElement).style.width,
      track.element.querySelector<HTMLElement>('.quota-recovery')?.style.width
    ])
    expect(widths()).toEqual([['100%', '50%'], ['73%', undefined]])
    expect(card.get('.quota-used').classes()).toContain('bg-[#ee6464]')
    expect(card.get('.quota-recovery').classes()).toContain('bg-[#29bb92]')
    expect(card.findAll('time').map(el => el.text())).toEqual(['2h 30m', '1d 18h'])
    expect(card.findAll('time').map(el => el.attributes('datetime'))).toEqual([five, seven])
    await card.setProps({ compact: true, now: now + 30 * 60_000 })
    expect(widths()[0]).toEqual(['100%', '60%'])
    expect(card.find('time').exists()).toBe(false)
    expect(card.text()).not.toContain('距重置')
    expect(card.findAll('[title*="重置时间"]').map(el => el.attributes('title'))).toEqual([
      expect.stringContaining(five), expect.stringContaining(seven)
    ])
    await card.get('.quota-recovery').trigger('click')
    expect(card.emitted('details')).toHaveLength(1)
    await card.setProps({ compact: false })
    expect(card.findAll('time').map(el => el.text())).toEqual(['2h 0m', '1d 17h'])
  })

  it('calculates each recovery using its configured window and falls back to 5h and 7d', async () => {
    const card = mountCard()
    const now = Date.parse('2026-12-17T12:00:00Z')
    await card.setProps({ now, usage: {
      five_hour: { utilization: 100, resets_at: '2026-12-17T13:00:00Z' },
      seven_day: { utilization: 100, resets_at: '2026-12-19T06:00:00Z' }
    } as AccountUsageInfo })
    const widths = () => card.findAll('.quota-recovery').map(fill => (fill.element as HTMLElement).style.width)
    expect(widths()).toEqual(['80%', '75%'])
    const account = card.props('account')
    await card.setProps({ account: { ...account, extra: { codex_5h_window_minutes: 120, codex_7d_window_minutes: 3360 } } })
    expect(widths()).toEqual(['50%', '25%'])
    await card.setProps({ account: { ...account, extra: { codex_5h_window_minutes: 0, codex_7d_window_minutes: -1 } } })
    expect(widths()).toEqual(['80%', '75%'])
  })

  it('counts down to zero without changing the last usage reading or inventing a reset time', async () => {
    const card = mountCard()
    const at = '2026-12-17T13:00:00Z'
    const end = Date.parse(at)
    await card.setProps({ now: end - 2 * 60_000, usage: {
      five_hour: { utilization: 100, resets_at: at }, seven_day: { utilization: 0, resets_at: 'invalid' }
    } as AccountUsageInfo })
    expect(card.findAll('.quota-recovery')).toHaveLength(1)
    expect(card.get('time').text()).toBe('2m')
    await card.setProps({ now: end - 15_000 })
    expect(card.get('time').text()).toBe('<1m')
    await card.setProps({ now: end + 15_000 })
    expect(card.get('time').text()).toBe('待更新')
    expect(card.find('.quota-recovery').exists()).toBe(false)
    expect(card.text()).toContain('100%')
  })

  it('omits recovery for unknown usage and missing resets and clamps both fills to the track', async () => {
    const card = mountCard()
    const now = Date.parse('2026-12-17T12:00:00Z')
    await card.setProps({ now, usage: {
      five_hour: { utilization: 100, utilization_unknown: true, resets_at: '2026-12-17T17:10:00Z' },
      seven_day: { utilization: 101, resets_at: null }
    } as AccountUsageInfo })
    expect(card.findAll('.quota-used')).toHaveLength(1)
    expect(card.find('.quota-recovery').exists()).toBe(false)
    expect(card.get('.quota-used').attributes('style')).toContain('width: 100%')
    expect(card.get('time').text()).toBe('5h 10m')
    expect(card.text()).toContain('101%')
    await card.setProps({ usage: {
      five_hour: { utilization: 100, resets_at: '2026-12-17T17:10:00Z' },
      seven_day: { utilization: 100, resets_at: 'invalid' }
    } as AccountUsageInfo })
    expect(card.findAll('.quota-recovery')).toHaveLength(1)
    expect(card.get('.quota-recovery').attributes('style')).toContain('width: 0%')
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
    expect(card.find('[data-testid="query-usage"], [data-testid="account-priority-cell"]').exists()).toBe(false)
    expect(card.text()).toContain('复制')
    expect(card.text()).not.toContain('重授权')
  })

  it('keeps test and disable times on both layouts and permits retesting paused accounts', async () => {
    const card = mountCard()
    const overview = {
      category: 'paused' as const, five_full: false, seven_full: false, schedulable: false,
      testable: true, disabled_at: '2026-12-17T10:00:00Z', disable_reason: 'manual' as const,
      audio: { checked_at: '2026-12-17T11:00:00Z', verdict: 'healthy' as const, automatic: false, reason: 'audio_accepted' }
    }
    await card.setProps({ overview })
    expect(card.get('[data-testid="disable-info"]').text()).toContain('主动禁用')
    expect(card.get('[data-testid="audio-check"] time').attributes('datetime')).toBe(overview.audio.checked_at)
    await card.setProps({ compact: true, overview: { ...overview, disable_reason: 'degraded', audio: { ...overview.audio, verdict: 'degraded' } } })
    expect(card.get('[data-testid="disable-info"]').text()).toContain('降智禁用')
    expect(card.get('[data-testid="disable-info"] time').attributes('datetime')).toBe(overview.disabled_at)
    expect(card.get('[data-testid="audio-check"]').text()).toContain('降智')
    expect(card.findAll('time')).toHaveLength(2)
    await card.get('[data-testid="audio-check"] button').trigger('click')
    expect(card.emitted('audio')).toHaveLength(1)
    await card.setProps({ overview: { ...overview, testable: false } })
    expect(card.get('[data-testid="audio-check"] button').attributes('disabled')).toBeDefined()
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
