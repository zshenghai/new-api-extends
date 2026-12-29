import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export type SalePolicy = 'min_ratio' | 'customer_first'
export type SaleRow = {
  id: number
  record_kind: string
  origin_model_name?: string
  action?: string
  policy?: SalePolicy
  ratio_scaled?: number
  old_ratio_scaled?: number
  effective_at: number
  ends_at?: number
  created_at: number
  operator_id?: number
  source_id?: number
  source_kind?: string
  policy_id?: number
  matched_rule_id?: number
  boundary?: 'opening' | 'start' | 'end'
}

type SaleQuote = {
  ratio_scaled: number
  group_ratio_scaled?: number
  customer_ratio_scaled?: number
  group_rule_id?: number
  customer_rule_id?: number
  matched_rule_id?: number
}

export type SalePreview = {
  enabled: boolean
  at: number
  next_boundary?: number
  group: string
  quotes: Record<string, SaleQuote>
  policy: SaleRow
  activation: SaleRow
}

export type SaleCommand = {
  operation_id: string
  expected_version: number
  cancel_id?: number
  user_id?: number
  group?: string
  model?: string
  action?: 'set' | 'clear' | 'enable' | 'disable'
  policy?: SalePolicy
  ratio?: string
  effective_at?: number
  ends_at?: number
}

export type CustomerSaleModel = {
  model: string
  available: boolean
  has_base_price: boolean
  has_customer_price?: boolean
  ratio_scaled?: number
  legacy_routes?: { group: string; ratio: number }[]
}

type Response<T> = { success: boolean; message: string; data: T }

export async function getCustomerSaleModels(userId: number) {
  const { data } = await api.get<
    Response<{ enabled: boolean; models: CustomerSaleModel[] }>
  >('/api/sale-discounts', {
    params: { user_id: userId, view: 'customer_models' },
  })
  return requireServerSuccess(data).data
}

export async function getSalePreview(params: {
  model?: string
  user_id?: number
  group?: string
}) {
  const { data } = await api.get<
    Response<{
      preview: SalePreview
      rules: SaleRow[] | null
      groups: string[]
    }>
  >('/api/sale-discounts', { params })
  return requireServerSuccess(data).data
}

export async function getSalePolicyExample(policy: SalePolicy) {
  const { data } = await api.get<
    Response<{
      model: string
      before: number
      after: number
      customers: number
      higher: number
      lower: number
    } | null>
  >('/api/sale-discounts', { params: { compare_policy: policy } })
  return requireServerSuccess(data).data
}

export async function saveSaleCommand(command: SaleCommand, proof?: string) {
  const { data } = await api.post<Response<SaleRow>>(
    '/api/sale-discounts',
    command,
    proof ? { headers: { 'X-Security-Proof': proof } } : undefined
  )
  return requireServerSuccess(data).data
}

export async function getSaleHistory(
  user: number,
  model: string,
  page: number,
  size: number
) {
  const { data } = await api.get<
    Response<{
      page: { total: number; items: SaleRow[] | null }
      processed_through: number
    }>
  >('/api/sale-discounts/history', {
    params: { user_id: user, model, p: page + 1, page_size: size },
  })
  return requireServerSuccess(data).data
}
