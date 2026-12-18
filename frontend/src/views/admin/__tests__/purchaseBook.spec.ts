import { describe, expect, it, vi } from 'vitest'
import { cashCSV, cashNet, expenseState, minor, type Cash } from '@/api/purchaseBook'
vi.mock('@/api/client', () => ({ apiClient: {} }))
describe('个人采购账本', () => {
  it('按选中流水导出实付、采购批次和报销进度', () => {
    const initial = { id: 10, order_id: 4, currency: 'CNY', amount: 5400, claim_id: 8, files: [],
      transaction_no: 'OLD-PAY', occurred_at: '2026-10-15T12:00:00Z', settled_at: '2026-10-16T12:00:00Z',
      payer: 'personal', voucher: 'ref' } as unknown as Cash
    const other = { ...initial, id: 12, transaction_no: 'NEW-PAY', amount: 225, claim_id: null, settled_at: '' }
    expect(cashNet([initial, other])).toBe(5625)
    expect(expenseState(initial)).toBe('已报销')
    expect(expenseState(other)).toBe('待报销')
    expect(expenseState({ ...other, voucher: '  ' })).toBe('待补凭证')
    expect(expenseState({ ...other, claim_id: 9 })).toBe('已列单')
    const csv = cashCSV([other], { 4: 3 })
    expect(csv).toContain('"NEW-PAY","3"')
    expect(csv).toContain('"2.25"')
    expect(csv).not.toContain('OLD-PAY')
    expect(csv).not.toContain('退款')
    expect(csv.split('\r\n')).toHaveLength(2)
  })
  it('金额按分保存', () => {
    expect(minor('0.29')).toBe(29)
    expect(minor('68')).toBe(6800)
    expect(minor('0.1')).toBe(10)
    for (const text of ['', '-1', '1.005', 'NaN', '1e9']) expect(() => minor(text)).toThrow()
  })
  it('按字段导出并阻断表格公式', () => {
    const input = {
      id: 3,
      transaction_no: '1223456789012345678',
      shop: '=demo',
      files: [],
      amount: 200,
      credentials: 'sensitive',
      email: 'hide@example.invalid',
      occurred_at: '2026-01-01T00:00:00Z',
      payer: 'company'
    } as unknown as Cash
    const out = cashCSV([input])
    expect(out).toContain("'=demo")
    expect(out).toContain("'1223456789012345678")
    expect(out).toContain('"2.00"')
    expect(out).not.toContain('原付款')
    expect(out).not.toContain('sensitive')
    expect(out).not.toContain('@')
  })
})
