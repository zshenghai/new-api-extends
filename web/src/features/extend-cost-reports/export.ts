import type { TFunction } from 'i18next'

import { downloadCsv, toCsvLine } from '@/features/usage-logs/lib/export'

import { reportRows, type Report } from './api'

function beijingTime(seconds: number) {
  return seconds
    ? new Date((seconds + 28800) * 1000)
        .toISOString()
        .slice(0, 19)
        .replace('T', ' ')
    : ''
}

export async function exportCosts(
  job: Report,
  byToken: boolean,
  signal: AbortSignal,
  t: TFunction
) {
  const dimension = byToken ? 'token_csv' : 'csv'
  const amount = (name: string) => `${name} (${job.unit})`
  const header = [
    t('Date'),
    t('Channel ID'),
    t('Channel name'),
    t('Customer ID'),
    t('Customer name'),
    ...(byToken ? [t('Token ID'), t('Token name')] : []),
    t('Billing model'),
    t('Call count'),
    t('Input Tokens'),
    t('Output Tokens'),
    `${t('Cache Read')} (Tokens)`,
    `${t('Cache Write')} (Tokens)`,
    t('Billed quantity'),
    t('Billing unit'),
    amount(t('List amount at current prices')),
    amount(t('Actual spend')),
    t('Purchase multiplier'),
    t('Effective from (Beijing time)'),
    t('Effective until (exclusive, Beijing time)'),
    amount(t('Estimated purchase cost')),
    amount(t('Estimated gross profit')),
    `${t('Gross margin')} (%)`,
    t('Fallback records'),
  ]
  const labels: Record<string, string> = {
    tokens: 'Token',
    image: t('Image (unit)'),
    seconds: t('Second (unit)'),
    characters: t('Character (unit)'),
    units: t('Resource unit'),
    request: t('Request (unit)'),
  }
  const parts: Blob[] = []
  let received = 0
  let total: number | undefined
  const size = 1000
  for (let page = 1; ; page++) {
    const result = await reportRows(job.id, dimension, true, page, size, signal)
    if (signal.aborted) return
    total ??= result.total
    if (
      result.total !== total ||
      result.items.length !== Math.min(total - received, size)
    ) {
      throw new Error(t('Cost report unavailable'))
    }
    const lines = page === 1 ? [toCsvLine(header)] : []
    for (const row of result.items) {
      const token =
        row.token_id > 0
          ? [row.token_id, row.token_name]
          : ['', t('Unassigned')]
      lines.push(
        toCsvLine(
          [
            row.date,
            row.channel_id || '',
            row.channel_name,
            row.user_id || '',
            row.username,
            ...(byToken ? token : []),
            row.model,
            row.count,
            row.input,
            row.output,
            row.cache_read,
            row.cache_write,
            row.quantity,
            labels[row.billing_unit] ?? row.billing_unit,
            row.list,
            row.actual,
            row.ratio,
            beijingTime(row.effective_at),
            beijingTime(row.ends_at),
            row.cost,
            row.profit,
            row.margin,
            row.fallback,
          ].map((value) => String(value ?? ''))
        )
      )
    }
    parts.push(new Blob([lines.join('')]))
    received += result.items.length
    if (received === total) break
  }
  if (total > 0) {
    downloadCsv(`cost-${dimension}-${job.id}.csv`, parts)
  }
}
