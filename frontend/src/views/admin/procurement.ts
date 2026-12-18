import type { ProcurementOffer } from '@/api/workspace'
import { nameMatcher } from '@/utils/nameSearch'
import { sanitizeUrl } from '@/utils/url'

export function availability(offer: ProcurementOffer) {
  if (offer.stockCount === 0 || offer.status === 'out_of_stock' || offer.effectiveStatus === 'sold_out') {
    return 'outOfStock'
  }
  if (offer.effectiveStatus ? offer.effectiveStatus === 'available' : offer.status === 'in_stock') {
    return 'inStock'
  }
  return 'unknown'
}

function compareOffers(a: ProcurementOffer, b: ProcurementOffer) {
  const priority = { inStock: 0, unknown: 1, outOfStock: 2 }
  return priority[availability(a)] - priority[availability(b)]
    || (a.price ?? Infinity) - (b.price ?? Infinity)
}

interface Merchant {
  id: string
  name: string
  url: string
  offers: ProcurementOffer[]
}

export function groupMerchants(offers: ProcurementOffer[], search = '') {
  const matches = nameMatcher(search)
  const groups = new Map<string, Merchant>()
  for (const offer of offers) {
    const name = offer.sourceStoreName.trim() || offer.sourceName.trim() || offer.sourceId
    if (!matches(name)) continue

    // Titles and display names can be identical across independent shops.
    const id = offer.sourceId || 'offer:' + offer.id
    let merchant = groups.get(id)
    if (!merchant) {
      merchant = { id, name, url: sanitizeUrl(offer.shopUrl), offers: [] }
      groups.set(id, merchant)
    }
    merchant.offers.push({ ...offer, url: sanitizeUrl(offer.url) })
  }
  for (const merchant of groups.values()) merchant.offers.sort(compareOffers)
  return [...groups.values()].sort((a, b) => compareOffers(a.offers[0], b.offers[0]))
}

export function formatQuote(price: number | null | undefined, currency = 'CNY') {
  if (price == null) return '—'
  return (currency === 'CNY' ? '¥' : currency + ' ') + price.toFixed(2)
}
