/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { TFunction } from 'i18next'

import { downloadCsv, toCsvLine } from '@/features/usage-logs/lib/export'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

type UsageRow = {
  date: string
  model?: string
  token?: string
  count: number
  input: number | null
  output: number | null
  cache_read: number | null
  cache_write: number | null
  quantity: string | null
  billing_unit:
    | 'tokens'
    | 'image'
    | 'seconds'
    | 'characters'
    | 'units'
    | 'request'
    | ''
  list_amount?: string
  ratio?: string
  valid_from?: string
  valid_to?: string
  charge_amount: string
  refund_amount: string
  net_amount: string
}

export async function exportUsage(
  start: string,
  end: string,
  dimension: string,
  signal: AbortSignal,
  t: TFunction
) {
  const response = await api.get<{
    success: boolean
    data: { unit: string; rows: UsageRow[] }
  }>('/api/log/self/export', {
    params: {
      usage_dimension: dimension,
      start_timestamp: Date.parse(`${start}T00:00:00+08:00`) / 1000,
      end_timestamp: Date.parse(`${end}T23:59:59+08:00`) / 1000,
    },
    signal,
    disableDuplicate: true,
    skipErrorHandler: true,
  })
  const { unit, rows } = requireServerSuccess(response.data).data
  if (signal.aborted || !rows.length) return false
  const model = dimension.includes('model')
  const token = dimension.includes('token')
  const header = [
    t('Date'),
    ...(token ? [t('Token name')] : []),
    ...(model ? [t('Model')] : []),
    t('Billed requests'),
    t('Input Tokens'),
    t('Output Tokens'),
    t('Total tokens'),
    `${t('Cache Read')} (Tokens)`,
    `${t('Cache Write')} (Tokens)`,
    t('Billed quantity'),
    t('Billing unit'),
    t('Historical multiplier'),
    t('Effective from (Beijing time)'),
    t('Effective until (exclusive, Beijing time)'),
    ...[
      t('List amount at current prices'),
      t('Charges'),
      t('Refund'),
      t('Net spend'),
    ].map((label) => `${label} (${unit})`),
  ]
  const labels = {
    '': '',
    tokens: 'Token',
    image: t('Image (unit)'),
    seconds: t('Second (unit)'),
    characters: t('Character (unit)'),
    units: t('Resource unit'),
    request: t('Request (unit)'),
  }
  const lines = [toCsvLine(header)]
  for (const row of rows) {
    const total =
      row.input === null || row.output === null ? null : row.input + row.output
    lines.push(
      toCsvLine(
        [
          row.date,
          ...(token ? [row.token] : []),
          ...(model ? [row.model] : []),
          row.count,
          row.input,
          row.output,
          total,
          row.cache_read,
          row.cache_write,
          row.quantity,
          labels[row.billing_unit],
          row.ratio === 'mixed' ? t('Multiple rates') : row.ratio,
          row.valid_from,
          row.valid_to,
          row.list_amount,
          row.charge_amount,
          row.refund_amount,
          row.net_amount,
        ].map((cell) => String(cell ?? ''))
      )
    )
  }
  downloadCsv(`${['usage', dimension, start, end].join('-')}.csv`, lines)
  return true
}
