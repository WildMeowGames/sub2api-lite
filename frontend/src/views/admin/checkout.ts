import type { Books, Order } from '@/api/purchaseBook'

export function purchaseSet(books: Books, order: number) {
  const first = books.purchase_sets?.[order] ?? order
  return {
    first,
    orders: books.orders.filter(o => (books.purchase_sets?.[o.id] ?? o.id) === first)
  }
}

export function purchaseProgress(orders: Order[]) {
  return (['account', 'phone'] as const).map(product => {
    const active = orders.filter(o => o.product === product && o.status !== 'cancelled')
    const paid = active.filter(o => o.paid_at || o.status === 'recorded')
    return {
      product,
      planned: active.reduce((n, o) => n + o.quantity, 0),
      paid: paid.reduce((n, o) => n + o.quantity, 0),
      delivered: paid.reduce((n, o) => n + o.delivered, 0)
    }
  }).filter(row => row.planned > 0)
}
