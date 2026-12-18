import type { Order } from '@/api/purchaseBook'

export function purchaseMonth(time: string) {
  const date = new Date(time)
  return date.getFullYear() + '-' + String(date.getMonth() + 1).padStart(2, '0')
}

export function purchaseSummary(orders: Order[]) {
  const totals = new Map<string, number>()
  const accountTotals = new Map<string, number>()
  const phoneTotals = new Map<string, number>()
  let accounts = 0, phones = 0
  for (const order of orders) {
    if (order.paid == null || order.status === 'cancelled') continue
    if (order.product === 'account') accounts += order.quantity
    if (order.product === 'phone') phones += order.quantity
    const subtotal = order.product === 'account' ? accountTotals : phoneTotals
    subtotal.set(order.currency, (subtotal.get(order.currency) ?? 0) + order.paid)
    totals.set(order.currency, (totals.get(order.currency) ?? 0) + order.paid)
  }
  return { count: orders.length, accounts, phones, totals, accountTotals, phoneTotals }
}
