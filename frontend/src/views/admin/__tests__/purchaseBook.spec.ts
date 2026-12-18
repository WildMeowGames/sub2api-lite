import { describe, expect, it, vi } from 'vitest'
import { cashCSV, cashNet, claimAction, expenseState, minor, type Cash } from '@/api/purchaseBook'
vi.mock('@/api/client', () => ({ apiClient: {} }))
describe('个人采购账本', () => {
  it('跨月退款只导出选中月份，同时追溯原付款和原报销单', () => {
    const initial = { id: 10, order_id: 4, currency: 'CNY', amount: 5400, claim_id: 8, files: [],
      transaction_no: 'OLD-PAY', occurred_at: '2026-10-15T12:00:00Z', settled_at: '2026-10-16T12:00:00Z',
      payer: 'personal', voucher: 'ref' } as unknown as Cash
    const refund = { ...initial, id: 12, refund_of: 10, transaction_no: 'REFUND', amount: 225,
      occurred_at: '2026-12-15T12:00:00Z', claim_id: null, settled_at: '' }
    expect(cashNet([initial, refund])).toBe(5175)
    expect(claimAction([refund])).toBe('确认已冲减')
    expect(claimAction([initial, refund])).toBe('确认到账')
    expect(claimAction([initial, { ...refund, amount: 5400 }])).toBe('确认已核销')
    expect(expenseState(refund)).toBe('待冲减')
    expect(expenseState({ ...refund, voucher: '  ' })).toBe('待补凭证')
    expect(expenseState({ ...refund, claim_id: 9 })).toBe('已列单')
    expect(expenseState({ ...refund, claim_id: 9, settled_at: '2026-12-17' })).toBe('已冲减')
    const csv = cashCSV([refund], [initial, refund], { 4: 3 })
    expect(csv).toContain('"10","2026-10-')
    expect(csv).toContain('","8","3",')
    expect(csv).toContain('"-2.25"')
    expect(csv).not.toContain('OLD-PAY')
    expect(csv.split('\r\n')).toHaveLength(2)
  })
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
      refund_of: 1, refund_hold_id: 17, refund_review_id: 23,
      credentials: 'sensitive',
      email: 'hide@example.invalid',
      occurred_at: '2026-01-01T00:00:00Z',
      payer: 'company'
    } as unknown as Cash
    const out = cashCSV([input])
    expect(out).toContain("'=demo")
    expect(out).toContain("'1223456789012345678")
    expect(out).toContain('"2.00"')
    expect(out).toContain('"17","23"')
    expect(out).not.toContain('sensitive')
    expect(out).not.toContain('@')
  })
})
