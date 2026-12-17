import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountCard from '../AccountCard.vue'
import type { AccountListItem, AccountUsageInfo } from '@/types'

vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: { value: 'zh' }, t: (key: string) => key }) }))

function mountCard() {
  return mount(AccountCard, {
    props: {
      account: { id: 42, name: 'Demo', type: 'oauth', status: 'active', schedulable: false } as AccountListItem,
      selected: false, pending: false, now: Date.now(), usageLoading: false,
      usage: { five_hour: { utilization: 30 }, seven_day: { utilization_unknown: true } } as AccountUsageInfo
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
