import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export type RatioRow = {
  available?: boolean
  has_base_price?: boolean
  legacy_routes?: { group: string; ratio: number }[]
  model_name: string
  user_id?: number
  username?: string
  group?: string
  group_ratio?: number
  user_ratio?: number
  channel_id?: number
  channel_name?: string
  uniform_ratio?: number
  model_ratio?: number
  ratio?: number
  effective_at?: number
  ends_at?: number
}
export type RatioPage = {
  items: RatioRow[]
  total: number
  uniform_ratio?: number
  enabled: boolean
}
export type Option = { id: number; name: string }
export type Interval = { ratio: number; effective_at: number; ends_at: number }
export type Target = { channel_id: number; model_name: string }
export type CostCommand = Target & {
  action: 'set' | 'clear' | 'correct' | 'delete'
  ratio?: string
  effective_at: number
  ends_at: number
  remark: string
  expected_version: number
  operation_id: string
}
export type Change = { before: Interval[]; after: Interval[] }
export type ChannelHistory = {
  ratio: number
  uniform_ratio: number
  version: number
  intervals: Interval[]
  history: (Change & {
    operation_id: string
    operator_id: number
    created_at: number
    action: CostCommand['action']
    remark: string
  })[]
}
type Response<T> = { success: boolean; message: string; data: T }

export async function ratios<T>(path: string, params: object) {
  const response = await api.get<Response<T>>(`/api/model-ratios${path}`, {
    params,
  })
  return requireServerSuccess(response.data).data
}

export async function changeCost(command: CostCommand, preview: boolean) {
  const response = await api.post<Response<Change>>(
    '/api/model-ratios/channel',
    { ...command, preview }
  )
  return requireServerSuccess(response.data).data
}
