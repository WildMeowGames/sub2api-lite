import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import OpsErrorDetailsModal from '../OpsErrorDetailsModal.vue'

const { listRequestErrors, listUpstreamErrors } = vi.hoisted(() => ({
  listRequestErrors: vi.fn().mockResolvedValue({ items: [], total: 40 }),
  listUpstreamErrors: vi.fn().mockResolvedValue({ items: [], total: 0 })
}))
vi.mock('@/api/admin/ops', () => ({ opsAPI: { listRequestErrors, listUpstreamErrors } }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

describe('OpsErrorDetailsModal', () => {
  it('loads once per change and preserves the selected page when returning from an error', async () => {
    const wrapper = mount(OpsErrorDetailsModal, {
      props: { show: false, timeRange: '1h', errorType: 'request', initialView: 'all' },
      global: { stubs: {
        BaseDialog: { template: '<div><slot /></div>' },
        Select: true, OpsErrorLogTable: true
      } }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(listRequestErrors).toHaveBeenCalledTimes(1)
    expect(listRequestErrors).toHaveBeenCalledWith(expect.objectContaining({ page: 1, view: 'all' }))
    const table = wrapper.getComponent({ name: 'OpsErrorLogTable' })
    table.vm.$emit('update:page', 2)
    await flushPromises()
    expect(listRequestErrors).toHaveBeenCalledTimes(2)
    expect(listRequestErrors).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2 }))
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true, resumeState: true })
    await wrapper.setProps({ resumeState: false })
    expect(table.props('page')).toBe(2)
    expect(listRequestErrors).toHaveBeenCalledTimes(2)
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true, errorType: 'upstream', initialView: 'errors' })
    await flushPromises()
    expect(listUpstreamErrors).toHaveBeenCalledTimes(1)
    expect(listUpstreamErrors).toHaveBeenCalledWith(expect.objectContaining({ page: 1, phase: 'upstream', view: 'errors' }))
    wrapper.unmount()
  })
})
