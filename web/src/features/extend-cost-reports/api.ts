import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export type Dimension = 'channel' | 'user' | 'model'
export type Filter = {
  start: number
  end: number
  channel_id: number
  user_id: number
  model: string
  token_id: number
}
export type Report = {
  id: string
  filter: Filter
  unit: string
  segments: number
  status: 'running' | 'done' | 'failed'
  cutoff: number
}
export type CostRow = {
  date: string
  channel_id: number
  channel_name: string
  user_id: number
  username: string
  model: string
  token_id: number
  token_name: string
  ratio: string
  billing_unit: string
  effective_at: number
  ends_at: number
  count: number
  fallback: number
  warnings: number
  input: number | null
  output: number | null
  cache_read: number | null
  cache_write: number | null
  quantity: string | null
  list: string
  actual: string
  cost: string
  profit: string
  margin: string
}
export type Options = Record<
  'channels' | 'users' | 'models' | 'tokens',
  { id: number; name: string }[]
>
type Response<T> = { success: boolean; message: string; data: T }
const path = '/api/cost-reports'

export async function getReport<T>(
  resource: string,
  params?: object,
  signal?: AbortSignal
) {
  const response = await api.get<Response<T>>(`${path}/${resource}`, {
    params,
    signal,
    disableDuplicate: true,
  })
  return requireServerSuccess(response.data).data
}
export async function createReport(filter: Filter, retry?: string) {
  const response = await api.post<Response<Report>>(
    retry ? `${path}/${retry}/retry` : path,
    retry ? undefined : filter
  )
  return requireServerSuccess(response.data).data
}
export function reportRows(
  id: string,
  dimension: Dimension | 'csv' | 'token_csv',
  daily: boolean,
  page: number,
  pageSize: number,
  signal: AbortSignal
) {
  return getReport<{ items: CostRow[]; total: number; summary: CostRow }>(
    `${id}/rows`,
    { dimension, daily, page, page_size: pageSize },
    signal
  )
}

export function dayRange(start: string, end: string) {
  return {
    start: Date.parse(`${start}T00:00:00+08:00`) / 1000,
    end: Date.parse(`${end}T23:59:59+08:00`) / 1000,
  }
}

export function rowFilter(filter: Filter, row: CostRow, dimension: Dimension) {
  const next = { ...filter }
  if (row.date) Object.assign(next, dayRange(row.date, row.date))
  if (dimension === 'channel') next.channel_id = row.channel_id
  if (dimension === 'user') next.user_id = row.user_id
  if (dimension === 'model') next.model = row.model
  return next
}

export function logSearch(filter: Filter) {
  return {
    startTime: filter.start * 1000,
    endTime: filter.end * 1000 + 999,
    channel: filter.channel_id ? String(filter.channel_id) : undefined,
    user_id: filter.user_id || undefined,
    token_id: filter.token_id || undefined,
    billing_model: filter.model || undefined,
  }
}
