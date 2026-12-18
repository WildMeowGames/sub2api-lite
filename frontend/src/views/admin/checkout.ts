import type { Books, Order } from '@/api/purchaseBook'

export function purchaseSet(books: Books, order: number) {
  const first = books.purchase_sets?.[order] ?? order
  return {
    first,
    orders: books.orders.filter(o => (books.purchase_sets?.[o.id] ?? o.id) === first)
  }
}

export const deliveryTarget = (o: Order) => o.quantity - (o.cancelled_delivery ?? 0)

export function purchaseProgress(orders: Order[]) {
  return (['account', 'phone'] as const).map(product => {
    const active = orders.filter(o => o.product === product && !['refunded', 'cancelled'].includes(o.status))
    const paid = active.filter(o => o.paid_at)
    const returned = paid.reduce((n, o) => n + (o.cancelled_delivery ?? 0), 0)
    return {
      product,
      planned: active.reduce((n, o) => n + o.quantity, 0),
      paid: paid.reduce((n, o) => n + o.quantity, 0),
      ...(returned ? { returned } : {}),
      delivered: paid.reduce((n, o) => n + o.delivered, 0)
    }
  }).filter(row => row.planned > 0)
}
