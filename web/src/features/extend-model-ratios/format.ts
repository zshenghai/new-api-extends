import { formatSaleRatio } from '@/features/extend-sale-discounts/extend-format'

export function ratioText(value?: number | null) {
  return value == null ? '—' : formatSaleRatio(Math.round(value * 1e12))
}
