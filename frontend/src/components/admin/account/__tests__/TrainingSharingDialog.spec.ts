import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TrainingSharingDialog from '../TrainingSharingDialog.vue'
import { canSetTraining, trainingChoice, trainingStatusKey } from '@/utils/trainingSharing'
import type { Account } from '@/types'

const mocks = vi.hoisted(() => ({ setPrivacy: vi.fn(), getById: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts: mocks } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function account(extra: Record<string, unknown> = {}) {
  return { id: 7, platform: 'openai', type: 'oauth', name: 'Mock', extra } as Account
}

function show(row: Account) {
  return mount(TrainingSharingDialog, {
    props: { account: row },
    global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } }
  })
}

describe('training sharing', () => {
  beforeEach(() => vi.resetAllMocks())

  it('defaults to allow without writing on open or cancel and honors previous choices', async () => {
    const dialog = show(account())
    expect(dialog.get<HTMLInputElement>('input[value="true"]').element.checked).toBe(true)
    await dialog.get('.btn-secondary').trigger('click')
    expect(mocks.setPrivacy).not.toHaveBeenCalled()
    expect(trainingChoice(account({ privacy_mode: 'training_off' }))).toBe(false)
    expect(trainingChoice(account({ privacy_mode: 'training_set_failed' }))).toBe(false)
    expect(trainingChoice(account({ privacy_mode: 'training_set_failed', training_allowed: true }))).toBe(true)
    expect(trainingStatusKey('training_pending')).toContain('trainingPending')
    expect(canSetTraining({ ...account(), type: 'apikey' })).toBe(false)
    expect(canSetTraining({ ...account(), parent_account_id: 1 })).toBe(false)
  })

  it.each([true, false])('saves %s and updates the correct row only after confirmation', async allowed => {
    const dialog = show(account({ training_allowed: !allowed }))
    const updated = account({ training_allowed: allowed, privacy_mode: allowed ? 'training_on' : 'training_off' })
    mocks.setPrivacy.mockResolvedValue(updated)
    await dialog.get('input[value="' + allowed + '"]').setValue()
    await dialog.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.setPrivacy).toHaveBeenCalledWith(7, allowed)
    expect(dialog.emitted('updated')).toEqual([[updated]])
    expect(dialog.emitted('close')).toHaveLength(1)
    expect(mocks.showSuccess).toHaveBeenCalledOnce()
  })

  it.each(['mismatch', 'reject'])('shows a retryable error on %s and refreshes the saved status', async failure => {
    const dialog = show(account())
    if (failure === 'reject') mocks.setPrivacy.mockRejectedValue(new Error('mock'))
    else mocks.setPrivacy.mockResolvedValue(account({ privacy_mode: 'training_off', training_allowed: false }))
    const failed = account({ privacy_mode: 'training_set_failed', training_allowed: true })
    mocks.getById.mockResolvedValue(failed)
    await dialog.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(dialog.get('[role="alert"]').text()).toContain('privacyFailed')
    expect(dialog.emitted('updated')).toEqual([[failed]])
    expect(dialog.emitted('close')).toBeUndefined()
    expect(mocks.showSuccess).not.toHaveBeenCalled()
  })
})
