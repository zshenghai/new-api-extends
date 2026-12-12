export function formatSaleRatio(value?: number): string {
  if (value === undefined) return '—'
  // Keep the exact stored decimal, including ratios below 1e-6.
  return (value / 1e12).toFixed(12).replace(/\.?0+$/, '')
}

export function formatSaleTime(
  value: number | undefined,
  locale: string | undefined
): string {
  if (!value) return '—'
  return new Date(value * 1000).toLocaleString(locale, {
    timeZone: 'Asia/Shanghai',
  })
}

export function saleTimestamp(value: string): number {
  return value ? Date.parse(`${value}+08:00`) / 1000 : 0
}
