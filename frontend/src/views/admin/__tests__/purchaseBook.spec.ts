import { describe, expect, it, vi } from 'vitest'
import { cashCSV, minor, type Cash } from '@/api/purchaseBook'
vi.mock('@/api/client', () => ({ apiClient: {} }))
describe('个人采购账本', () => {
  it('金额按分保存', () => {
    expect(minor('0.29')).toBe(29)
    expect(minor('68')).toBe(6800)
    expect(minor('0.1')).toBe(10)
    for (const text of ['', '-1', '1.005', 'NaN', '1e9']) expect(() => minor(text)).toThrow()
  })
  it('按字段导出，保留原单，阻断表格公式', () => {
    const input = {
      id: 3,
      transaction_no: '1223456789012345678',
      shop: '=demo',
      files: [],
      amount: 200,
      refund_of: 1,
      credentials: 'sensitive',
      email: 'hide@example.invalid',
      occurred_at: '2026-01-01T00:00:00Z',
      payer: 'company'
    } as unknown as Cash
    const out = cashCSV([input])
    expect(out).toContain("'=demo")
    expect(out).toContain("'1223456789012345678")
    expect(out).toContain('"2.00"')
    expect(out).not.toContain('sensitive')
    expect(out).not.toContain('@')
  })
})
