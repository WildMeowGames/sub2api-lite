import type { Order, Receipt } from '@/api/purchaseBook'

export const paymentLabels: Record<Receipt['payment_state'], string> = {
  unknown: '待核实',
  pending: '待支付',
  paid: '已支付',
  closed: '已关闭',
  refunded: '已退款'
}

export const orderPhase = (o: Order) => (o.status === 'pending' && o.merchant_order ? 'review' : o.status)

export const localTime = (s?: string | null) => {
  const d = s ? new Date(s) : new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

export interface ReceiptFields {
  merchant_order: string
  transaction_no: string
  payment_state: Receipt['payment_state']
  amount: string
  payment_fee: string
  quantity: string
  delivered: string
  method: string
  paid_at: string
}

// Parse only explicitly labelled order metadata in the browser. Never persist
// the clipboard, an entire success page, customer details or delivered goods.
export function readReceipt(text: string): Partial<ReceiptFields> {
  if (text.length > 32000) throw new Error('请只复制一笔订单的付款摘要')
  const fields: Partial<ReceiptFields> = {}
  const add = <K extends keyof ReceiptFields>(key: K, value: ReceiptFields[K]) => {
    if (fields[key] && fields[key] !== value) throw new Error('发现不同的订单信息，请每次只粘贴一笔订单')
    fields[key] = value
  }
  const lines = text
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
  for (let i = 0; i < lines.length; i++) {
    const pair =
      /^(商家订单号|商户订单号|订单号|订单编号|交易号|交易单号|支付流水号|支付交易号|微信支付订单号|支付宝交易号|支付手续费|交易手续费|手续费|支付金额|实付金额|实付|实际支付|支付方式|付款方式|购买数量|商品数量|已发货数量|已交付数量|支付时间|付款时间|支付状态|付款状态|订单状态)(?:[\s:：]+(.*)|$)/.exec(
        lines[i]
      )
    if (!pair) continue
    const key = pair[1],
      value = (pair[2] || lines[i + 1] || '').trim()
    if (/^(商家订单号|商户订单号|订单号|订单编号)$/.test(key)) {
      if (/^[A-Za-z0-9_-]{3,128}$/.test(value)) add('merchant_order', value)
    } else if (/(?:交易号|交易单号|流水号|微信支付订单号)$/.test(key)) {
      if (/^[A-Za-z0-9_-]{3,128}$/.test(value)) add('transaction_no', value)
    } else if (key.endsWith('手续费')) {
      const charge = /^(?:¥|￥|CNY)?\s*(\d{1,10}(?:\.\d{1,6})?)\s*元?$/i.exec(value)
      if (charge) add('payment_fee', charge[1])
    } else if (/金额|实付|实际支付/.test(key)) {
      const amount = /^(?:¥|￥|CNY)?\s*(\d{1,10}(?:\.\d{1,2})?)\s*元?$/i.exec(value)
      if (amount) add('amount', amount[1])
    } else if (key.endsWith('方式')) {
      if (/^微信(支付|扫码)?$/.test(value)) add('method', 'wechat')
      if (/^支付宝(支付|扫码)?$/.test(value)) add('method', 'alipay')
    } else if (key.endsWith('数量')) {
      const qty = /^(\d{1,5})\s*(?:个|份|件)?$/.exec(value)
      if (qty) add(key.startsWith('已') ? 'delivered' : 'quantity', qty[1])
    } else if (key.endsWith('时间')) {
      const match = /^(\d{4}[-/]\d{2}[-/]\d{2})[ T](\d{2}:\d{2})(:\d{2})?$/.exec(value)
      if (match) {
        const time = match[1].replace(/\//g, '-') + 'T' + match[2] + (match[3] || ':00')
        if (Number.isFinite(Date.parse(time)) && localTime(time) === time) add('paid_at', time)
      }
    } else if (key.endsWith('状态')) {
      if (/^(支付成功|付款成功|已支付|已付款|交易成功)$/.test(value)) add('payment_state', 'paid')
      if (/^(未支付|待支付|待付款|尚未付款)$/.test(value)) add('payment_state', 'pending')
      if (/^(交易关闭|订单关闭|已关闭|已取消)$/.test(value)) add('payment_state', 'closed')
      if (/^(已退款|退款成功)$/.test(value)) add('payment_state', 'refunded')
    }
  }
  if (!fields.merchant_order && !fields.transaction_no) throw new Error('未识别到订单号或交易号，请手动填写')
  return fields
}
