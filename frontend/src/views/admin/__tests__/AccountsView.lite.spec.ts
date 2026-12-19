import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import AccountsView from '../AccountsView.vue'
import AccountCard from '@/components/account/AccountCard.vue'
import AccountTableFilters from '@/components/admin/account/AccountTableFilters.vue'

const audioApi = vi.hoisted(() => ({ liveConcurrency: vi.fn(), overview: vi.fn(), overviewWithAccessStock: vi.fn(), check: vi.fn(), refreshSettings: vi.fn(), saveRefreshSettings: vi.fn() }))
vi.mock('@/api/admin/accountAudio', () => ({ accountAudio: audioApi }))

const {
  listAccounts,
  listWithEtag,
  getById,
  getBatchTodayStats,
  getBatchUsage,
  updateAccount,
  showError,
  showWarning
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  listWithEtag: vi.fn(),
  getById: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getBatchUsage: vi.fn(),
  updateAccount: vi.fn(),
  showError: vi.fn(),
  showWarning: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      getById,
      listWithEtag,
      getBatchTodayStats,
      getBatchUsage,
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn(),
      update: updateAccount
    },
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showWarning, showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ locale: { value: 'zh' }, t: (key: string) => key }) }
})

const EditAccountModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null }, proxies: Array },
  template: '<div data-test="edit-account">{{ show ? account?.name : "" }}</div>'
})

const AccountTestModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="test-account">{{ show ? account?.name : "" }}</div>'
})

const AccountStatsModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="stats-account">{{ show ? account?.name : "" }}</div>'
})

function mountView() {
  return mount(AccountsView, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        AccountTableActions: { props: ['hideRefresh'], template: `<div><button v-if="!hideRefresh" data-test="manual-refresh" @click="$emit('refresh')">refresh</button><button data-test="open-create" @click="$emit('create')">create</button><slot name="after" /></div>` },
        AccountTableFilters: true,
        AccountBulkActionsBar: true,
        Pagination: true,
        ConfirmDialog: true,
        BaseDialog: { props: ['show'], template: '<section v-if="show" data-test="detail"><slot /></section>' },
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: AccountTestModalStub,
        AccountStatsModal: AccountStatsModalStub,
        TempUnschedStatusModal: true,
        CreateAccountModal: true,
        EditAccountModal: EditAccountModalStub,
        BulkEditAccountModal: true,
        AccountTodayStatsCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: true
      }
    }
  })
}

const listRow = {
  id: 42,
  name: 'compact row',
  platform: 'openai',
  type: 'oauth',
  status: 'active',
  schedulable: true,
  concurrency: 2,
  priority: 1,
  group_ids: [7],
  extra: {},
  credentials: {}
}

const fullAccount = {
  ...listRow,
  groups: [{ id: 7, name: 'codex', platform: 'openai' }],
  account_groups: [{ account_id: 42, group_id: 7 }],
  credentials: { api_key: 'redacted' },
  extra: { detail_only: true }
}

enableAutoUnmount(afterEach)

describe('Lite account cards', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    localStorage.clear()
    audioApi.liveConcurrency.mockReset().mockResolvedValue({ 42: 0 })
    audioApi.refreshSettings.mockReset().mockResolvedValue({ enabled: true, interval_minutes: 2 })
    audioApi.saveRefreshSettings.mockReset().mockImplementation(async (enabled, interval_minutes) => ({ enabled, interval_minutes }))
    audioApi.overview.mockReset().mockResolvedValue({})
    audioApi.overviewWithAccessStock.mockReset().mockImplementation(async filters => ({
      rows: await audioApi.overview(filters), access_stock: []
    }))
    audioApi.check.mockReset().mockResolvedValue({ checked_at: '2026-12-18T10:09:08Z', verdict: 'healthy', automatic: false })
    listAccounts.mockReset().mockResolvedValue({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    listWithEtag.mockReset().mockResolvedValue({ notModified: true, etag: 'compact-etag', data: null })
    getById.mockReset().mockResolvedValue(fullAccount)
    getBatchTodayStats.mockReset().mockResolvedValue({ stats: {} })
    getBatchUsage.mockReset().mockResolvedValue({ usage: { '42': { five_hour: { utilization: 21 }, seven_day: { utilization: 31 } } }, errors: {} })
    showError.mockReset()
    showWarning.mockReset()
  })

  afterEach(() => {
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('keeps daily token totals before the cost and actions visible in both modes', async () => {
    getBatchTodayStats.mockResolvedValue({ stats: { 42: { requests: 12, tokens: 1250321, cost: 3.4 } } })
    const view = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    for (const compact of [false, true]) {
      await view.get('[data-testid="compact-cards"]').setValue(compact)
      const stats = view.get('[data-testid="today-stats"]').findAll('span')
      expect(stats.map(el => el.text())).toEqual(['今日 12 次', '1.3M Token', '$3.40'])
      expect(stats[1].attributes('title')).toBe('1,250,321 Token')
      const actions = view.get('[data-testid="card-actions"]')
      expect(actions.findAll('button').slice(0, 5).map(b => b.text())).toEqual(['详情', '刷新', '测试', '重授权', '统计'])
      expect(actions.find('[title="common.more"]').exists()).toBe(false)
      expect(view.getComponent(AccountCard).text()).not.toContain('admin.accounts.columns.priority')
    }
    await view.get('[title="详情"]').trigger('click')
    expect(view.get('[data-test="detail"]').text()).toContain('admin.accounts.columns.priority')
  })

  it('shows zero tokens even without a charge', async () => {
    const view = mountView()
    await flushPromises()
    expect(view.get('[data-testid="today-stats"]').text()).toContain('0 Token')
  })

  it('highlights only in-flight requests and clears stale counts without fetching quota', async () => {
    listAccounts.mockResolvedValueOnce({ items: [{ ...listRow, last_used_at: new Date().toISOString() },
      { ...listRow, id: 43, current_concurrency: 1 }], total: 2, page: 1, page_size: 20, pages: 1 })
    audioApi.liveConcurrency.mockResolvedValueOnce({ 42: 2, 43: 0 }).mockRejectedValueOnce(new Error('offline'))
    const view = mountView()
    await flushPromises()
    const cards = view.findAllComponents(AccountCard)
    expect(cards[0].text()).not.toContain('请求中')
    expect(cards[1].text()).toContain('请求中')
    await vi.advanceTimersByTimeAsync(2000)
    expect(audioApi.liveConcurrency).toHaveBeenCalledWith([42, 43], expect.any(AbortSignal))
    expect(cards[0].text()).toContain('请求中')
    expect(cards[0].classes()).toContain('border-emerald-500')
    expect(cards[1].text()).not.toContain('请求中')
    await cards[0].get('input').setValue(true)
    expect(cards[0].classes()).toContain('ring-2')
    await vi.advanceTimersByTimeAsync(2000)
    expect(cards[0].text()).not.toContain('请求中')
    expect(cards[0].get('[data-testid="concurrency"]').text()).toContain('—')
    expect(getBatchUsage).toHaveBeenCalledTimes(1)
    expect(audioApi.check).not.toHaveBeenCalled()
    expect(listWithEtag).not.toHaveBeenCalled()
  })

  it('stops polling while hidden, aborts outstanding reads and ignores late responses', async () => {
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    let finish!: (counts: Record<number, number>) => void
    audioApi.liveConcurrency.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const view = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    expect(audioApi.liveConcurrency).toHaveBeenCalledTimes(1)
    hidden.mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(audioApi.liveConcurrency.mock.calls[0][1].aborted).toBe(true)
    await vi.advanceTimersByTimeAsync(2000)
    expect(audioApi.liveConcurrency).toHaveBeenCalledTimes(1)
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    finish({ 42: 1 })
    await flushPromises()
    expect(audioApi.liveConcurrency).toHaveBeenCalledTimes(2)
    expect(view.getComponent(AccountCard).text()).not.toContain('请求中')
  })

  it('loads a lightweight list and refreshes only the requested card', async () => {
    const second = { ...listRow, id: 43, name: 'second' }
    listAccounts.mockResolvedValueOnce({ items: [listRow, second], total: 2, page: 1, page_size: 20, pages: 1 })
    const view = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    expect(listAccounts.mock.calls[0]?.[2]).toMatchObject({ lite: '1' })
    expect(getBatchUsage).toHaveBeenCalledWith([42, 43], false)
    expect(view.findAllComponents(AccountCard)).toHaveLength(2)
    getBatchUsage.mockResolvedValueOnce({ usage: { 42: { five_hour: { utilization: 39 } } } })
    await view.get('[data-testid="compact-cards"]').setValue(true)
    await view.get('[data-testid="query-usage"]').trigger('click')
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchUsage).toHaveBeenLastCalledWith([42], true)
    expect(view.getComponent(AccountCard).text()).toContain('39%')
    expect(getById).not.toHaveBeenCalled()
  })

  it('keeps a manual query separate from other accounts waiting in the same batch', async () => {
    listAccounts.mockResolvedValueOnce({ items: [listRow, { ...listRow, id: 43 }], total: 2, page: 1, page_size: 20, pages: 1 })
    const view = mountView()
    await flushPromises()
    view.getComponent(AccountCard).vm.$emit('query')
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchUsage).toHaveBeenCalledWith([42], true)
    expect(getBatchUsage).toHaveBeenCalledWith([43], false)
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
  })

  it('keeps sorting inside a category and checks all eligible matches including paused accounts across pages', async () => {
    const paused = { category: 'paused', schedulable: false, testable: true }
    audioApi.overview.mockResolvedValue({
      42: paused, 43: { ...paused }, 44: { ...paused, testable: false, five_full: true },
      45: { ...paused, category: 'available', schedulable: true }
    })
    listAccounts.mockResolvedValue({ items: [{ ...listRow, schedulable: false }], total: 3, pages: 3 })
    const view = mountView()
    await flushPromises()
    expect(view.get('[data-testid="category-all"]').text()).toMatch(/全部\s*4/)
    expect(view.text()).not.toContain('全选本页')
    expect(view.text()).not.toContain('红色越短')
    await view.get('[data-testid="category-paused"]').trigger('click')
    await flushPromises()
    await view.get('select[aria-label="排序"]').setValue('priority')
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ status: 'paused', sort_by: 'priority' })
    await view.get('[data-testid="audio-batch"]').trigger('click')
    await flushPromises()
    expect(audioApi.check.mock.calls.map(call => call[0])).toEqual([42, 43])
    expect(view.get('[data-testid="category-paused"]').attributes('aria-pressed')).toBe('true')
    expect(JSON.parse(localStorage.getItem('account-filter-values')!).status).toBe('paused')
  })

  it('moves a confirmed manual result into Degraded and allows a filtered retest', async () => {
    const audio = { checked_at: '2026-12-18T10:09:08Z', verdict: 'degraded', reason: 'audio_unsupported', automatic: false }
    const degraded = { category: 'degraded', schedulable: false, disable_reason: 'degraded', testable: true, audio }
    const paused = { category: 'paused', schedulable: false, testable: true }
    audioApi.overview.mockResolvedValue({ 42: { category: 'available', schedulable: true, testable: true }, 43: paused })
    audioApi.check.mockResolvedValue(audio)
    const view = mountView()
    await flushPromises()
    audioApi.overview.mockResolvedValue({ 42: degraded, 43: paused })
    await view.get('[data-testid="audio-check"] button').trigger('click')
    await flushPromises()
    expect(view.get('[data-testid="category-degraded"]').text()).toMatch(/降智\s*1/)
    expect(view.get('[data-testid="category-paused"]').text()).toMatch(/暂停\s*1/)
    expect(view.get('button[role="switch"]').attributes('aria-checked')).toBe('false')
    expect(view.get('[data-testid="disable-info"]').text()).toContain('降智禁用')
    listAccounts.mockResolvedValue({ items: [{ ...listRow, schedulable: false }], total: 1, pages: 1 })
    await view.get('[data-testid="category-degraded"]').trigger('click')
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ status: 'degraded' })
    await view.get('[data-testid="audio-batch"]').trigger('click')
    await flushPromises()
    expect(audioApi.check.mock.calls.map(call => call[0])).toEqual([42, 42])
  })

  it('keeps the server scheduling state when a degraded result does not pause the account', async () => {
    const row = { category: 'available', schedulable: true, testable: true }
    audioApi.overview.mockResolvedValue({ 42: row })
    audioApi.check.mockResolvedValue({ checked_at: '2026-12-18T10:09:08Z', verdict: 'degraded', reason: 'audio_unsupported', automatic: false })
    const view = mountView()
    await flushPromises()
    await view.get('[data-testid="audio-check"] button').trigger('click')
    await flushPromises()
    expect(view.get('button[role="switch"]').attributes('aria-checked')).toBe('true')
    expect(view.get('[data-testid="category-degraded"]').text()).toMatch(/降智\s*0/)
    expect(view.find('[data-testid="disable-info"]').exists()).toBe(false)
  })

  it('separates exhausted windows from other restrictions and puts unknown accounts last', async () => {
    const quota = { category: 'exhausted_7d', seven_full: true, schedulable: true, testable: false }
    const both = { ...quota, category: 'exhausted_5h', five_full: true }
    audioApi.overview.mockResolvedValue({ 42: quota, 43: both })
    const view = mountView()
    await flushPromises()
    const categories = () => view.findAll('[data-testid^="category-"]').map(b => b.attributes('data-testid'))
    expect(categories()).toEqual(['category-all', 'category-available', 'category-exhausted_5h',
      'category-exhausted_7d', 'category-paused', 'category-degraded', 'category-abnormal', 'category-verification', 'category-deleted', 'category-unconfirmed'])
    expect(view.get('[data-testid="category-exhausted_5h"]').text()).toMatch(/5h 用尽\s*1/)
    expect(view.get('[data-testid="category-exhausted_7d"]').text()).toMatch(/7d 用尽\s*2/)
    expect(view.get('[data-testid="audio-batch"]').text()).toBe('一键降智检测')
    expect(view.getComponent(AccountCard).get('[data-testid="audio-check"]').text()).toContain('降智检测')
    expect(view.getComponent(AccountCard).text()).toContain('7d 用尽')
    audioApi.overview.mockResolvedValue({ 42: quota, 43: both, 44: { category: 'restricted', schedulable: true } })
    await vi.advanceTimersByTimeAsync(10001)
    expect(view.get('[data-testid="category-restricted"]').text()).toMatch(/其他受限\s*1/)
    expect(categories().slice(-7)).toEqual(['category-restricted', 'category-paused', 'category-degraded', 'category-abnormal', 'category-verification', 'category-deleted', 'category-unconfirmed'])
  })

  it('resolves automatic sort on the server before pagination, including restored filters', async () => {
    const view = mountView()
    await flushPromises()
    const sort = view.get('select[aria-label="排序"]')
    expect((sort.element as HTMLSelectElement).value).toBe('auto')
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ sort_by: 'last_used_at', sort_order: 'desc' })
    for (const [category, field, order] of [
      ['exhausted_5h', 'reset_5h', 'asc'], ['available', 'remaining_7d', 'desc'],
      ['paused', 'disabled_at', 'desc'], ['degraded', 'audio_checked_at', 'desc'],
      ['verification', 'access_confirmed_at', 'desc'], ['deleted', 'access_confirmed_at', 'desc'],
      ['exhausted_7d', 'reset_7d', 'asc']
    ]) {
      await view.get('[data-testid="category-' + category + '"]').trigger('click')
      await flushPromises()
      expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ status: category, sort_by: field, sort_order: order })
    }
    await sort.setValue('name')
    await sort.setValue('auto')
    await flushPromises()
    view.unmount()
    mountView()
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ status: 'exhausted_7d', sort_by: 'reset_7d', sort_order: 'asc' })
  })

  it('skips verification and banned accounts in passive and manual usage batches', async () => {
    const row = { category: 'verification', verification: { confirmed_at: '2026-12-19T00:00:00Z' }, refreshable: false }
    audioApi.overview.mockResolvedValue({ 42: row, 43: { ...row, category: 'deleted' } })
    const view = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(50)
    await view.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(getBatchUsage).not.toHaveBeenCalled()
    expect(view.find('[data-testid="manual-reauth"]').exists()).toBe(true)
    for (const category of ['verification', 'deleted']) {
      await view.get('[data-testid="category-' + category + '"]').trigger('click')
      await flushPromises()
      expect(view.find('[data-testid="audio-batch"]').exists()).toBe(false)
      expect(view.find('[data-test="manual-refresh"]').exists()).toBe(false)
    }
  })

  it('offers quota and diagnostic sorts and keeps the selected order across tabs', async () => {
    const view = mountView()
    await flushPromises()
    const sort = view.get('select[aria-label="排序"]')
    expect(sort.findAll('option').map(item => item.attributes('value'))).toEqual([
      'auto', 'remaining_5h', 'remaining_7d', 'reset_5h', 'reset_7d', 'quota_updated',
      'audio_checked_at', 'disabled_at', 'access_confirmed_at', 'restriction_reset', 'updated_at', 'created_at', 'last_used_at', 'priority', 'name'
    ])
    await sort.setValue('remaining_7d')
    await flushPromises()
    await view.get('[data-testid="category-available"]').trigger('click')
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ status: 'available', sort_by: 'remaining_7d', sort_order: 'desc' })
    await sort.setValue('reset_5h')
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ sort_by: 'reset_5h', sort_order: 'asc' })
  })

  it('remembers compact mode and restores the controls when unchecked', async () => {
    const view = mountView()
    await flushPromises()
    expect(view.find('.quota-actions').exists()).toBe(true)
    await view.get('[data-testid="compact-cards"]').setValue(true)
    expect(view.find('.quota-actions').exists()).toBe(false)
    expect(localStorage.getItem('account-cards-compact')).toBe('true')
    view.unmount()
    const reopened = mountView()
    await flushPromises()
    expect(reopened.getComponent(AccountCard).props('compact')).toBe(true)
    await reopened.get('[data-testid="compact-cards"]').setValue(false)
    expect(reopened.find('.quota-actions').exists()).toBe(true)
  })

  it('restores filter preferences without saving searches or selecting accounts on reopen', async () => {
    const view = mountView()
    await flushPromises()
    const filters = { status: 'paused' }
    const controls = view.getComponent(AccountTableFilters)
    await view.get('[data-testid="category-paused"]').trigger('click')
    controls.vm.$emit('change')
    controls.vm.$emit('update:searchQuery', 'one-time query')
    await vi.advanceTimersByTimeAsync(310)
    await view.getComponent(AccountCard).get('input').setValue(true)
    expect(view.getComponent(AccountCard).props('selected')).toBe(true)
    expect(JSON.parse(localStorage.getItem('account-filter-values')!)).toEqual(filters)
    view.unmount()
    const reopened = mountView()
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ ...filters, search: '' })
    expect(reopened.getComponent(AccountCard).props('selected')).toBe(false)
  })

  it('discards removed type, status and training filter preferences', async () => {
    localStorage.setItem('account-filter-values', JSON.stringify({ type: 'oauth', status: 'active', privacy_mode: 'training_on' }))
    const view = mountView()
    await flushPromises()
    expect(listAccounts.mock.lastCall?.[2]).toMatchObject({ status: '' })
    expect(listAccounts.mock.lastCall?.[2]).not.toHaveProperty('privacy_mode')
    expect(audioApi.overview).toHaveBeenCalledWith({ search: '' })
    expect(listAccounts.mock.lastCall?.[2]).not.toHaveProperty('type')
    expect(view.get('[data-testid="category-all"]').attributes('aria-pressed')).toBe('true')
  })

  it('refreshes matching quota across pages even for accounts excluded from audio tests', async () => {
    const row = { category: 'abnormal', schedulable: false, refreshable: true, testable: false }
    audioApi.overview.mockResolvedValue({
      42: row, 43: row, 44: row, 45: row, 46: row, 47: row, 48: row,
      49: { ...row, category: 'paused' }, 50: { ...row, refreshable: false }
    })
    const view = mountView()
    await flushPromises()
    await view.get('[data-testid="category-abnormal"]').trigger('click')
    view.getComponent(AccountTableFilters).vm.$emit('update:searchQuery', 'niu')
    await vi.advanceTimersByTimeAsync(350)
    await view.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(audioApi.overview).toHaveBeenCalledWith({ search: 'niu' })
    expect(getBatchUsage.mock.calls.filter(([, force]) => force)).toEqual([
      [[42, 43, 44, 45, 46, 47], true], [[48], true]
    ])
    expect(audioApi.check).not.toHaveBeenCalled()
  })

  it('saves server refresh settings and polls only local data on a quota change', async () => {
    const view = mountView()
    await flushPromises()
    await view.get('[data-testid="auto-refresh"]').trigger('click')
    await flushPromises()
    await view.get('[data-testid="refresh-minutes-5"]').trigger('click')
    await flushPromises()
    expect(audioApi.saveRefreshSettings).toHaveBeenLastCalledWith(true, 5)
    await view.get('[data-testid="auto-refresh-enabled"]').setValue(false)
    await flushPromises()
    expect(audioApi.saveRefreshSettings).toHaveBeenLastCalledWith(false, 5)
    audioApi.overview.mockResolvedValue({ 42: { category: 'available', schedulable: true, quota_updated: '2026-12-18T01:10:31Z' } })
    await vi.advanceTimersByTimeAsync(10001)
    expect(listWithEtag).toHaveBeenCalledTimes(1)
    expect(getBatchUsage.mock.calls.every(([, force]) => !force)).toBe(true)
    expect(localStorage.getItem('account-auto-refresh')).toBeNull()
  })

  it('opens details without duplicating the quota windows or buttons', async () => {
    const view = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    await view.get('[title="详情"]').trigger('click')
    const detail = view.get('[data-test="detail"]')
    expect(detail.text()).not.toContain('5h')
    expect(detail.text()).not.toContain('7d')
    expect(detail.find('.quota-actions').exists()).toBe(false)
    expect(getById).not.toHaveBeenCalled()
  })

  it.each([
    ['[aria-label="common.edit"]', EditAccountModalStub],
    ['[data-testid="card-stats"]', AccountStatsModalStub]
  ] as const)('loads full data before opening %s', async (selector, modal) => {
    const view = mountView()
    await flushPromises()
    await view.get(selector).trigger('click')
    await flushPromises()
    expect(getById).toHaveBeenCalledWith(42)
    expect(view.getComponent(modal).props('account')).toEqual(fullAccount)
    expect(view.getComponent(modal).props('show')).toBe(true)
  })

  it('keeps the editor closed when details cannot be loaded', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    getById.mockRejectedValueOnce(new Error('offline'))
    const view = mountView()
    await flushPromises()
    await view.get('[aria-label="common.edit"]').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalled()
    expect(view.getComponent(EditAccountModalStub).props('show')).toBe(false)
  })
})
