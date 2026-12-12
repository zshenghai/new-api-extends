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
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo } from 'react'

import { useStatus } from '@/hooks/use-status'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { getPricing } from '../api'

export function usePricingData(enabled = true, square = false) {
  const { status } = useStatus()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const personal = square && userId !== undefined

  const { data, dataUpdatedAt, isLoading, error, refetch } = useQuery({
    queryKey: ['pricing', personal ? 'personal' : 'catalog', userId ?? null],
    queryFn: async ({ signal }) =>
      requireServerSuccess(await getPricing(personal, signal)),
    staleTime: personal ? 0 : 5 * 60 * 1000,
    gcTime: personal ? 0 : undefined,
    refetchOnWindowFocus: personal ? 'always' : true,
    enabled,
  })
  const quote =
    personal && data?.personal_quote?.user_id === userId
      ? data?.personal_quote
      : undefined
  const nextBoundary = quote?.next_boundary
  const quotedAt = quote?.at
  useEffect(() => {
    if (!nextBoundary || !quotedAt) return
    const delay = (nextBoundary - quotedAt) * 1000 + dataUpdatedAt - Date.now()
    const timer = window.setTimeout(
      () => void refetch(),
      Math.min(Math.max(delay, 0), 2_147_483_647)
    )
    return () => window.clearTimeout(timer)
  }, [nextBoundary, quotedAt, dataUpdatedAt, refetch])

  // Ensure rates never reach zero to prevent division errors
  const priceRate = useMemo(
    () => Math.max((status?.price as number) ?? 1, 0.001),
    [status?.price]
  )
  const usdExchangeRate = useMemo(
    () => Math.max((status?.usd_exchange_rate as number) ?? priceRate, 0.001),
    [status?.usd_exchange_rate, priceRate]
  )

  const models = useMemo(() => {
    if (!data?.data || !data?.vendors) return []

    const vendorMap = new Map(data.vendors.map((v) => [v.id, v]))
    const unconfigured = new Set(quote?.unconfigured)

    return data.data.map((model) => {
      const vendor = model.vendor_id
        ? vendorMap.get(model.vendor_id)
        : undefined
      return {
        ...model,
        key: model.model_name,
        vendor_name: vendor?.name,
        vendor_icon: vendor?.icon,
        vendor_description: vendor?.description,
        group_ratio: data.group_ratio,
        personal_ratio:
          quote && Object.hasOwn(quote.ratios, model.model_name)
            ? quote.ratios[model.model_name]
            : undefined,
        sale_unconfigured: unconfigured.has(model.model_name),
      }
    })
  }, [data, quote])

  return {
    models,
    vendors: data?.vendors ?? [],
    groupRatio: data?.group_ratio ?? {},
    usableGroup: data?.usable_group ?? {},
    endpointMap: data?.supported_endpoint ?? {},
    autoGroups: data?.auto_groups ?? [],
    modelOrder: data?.model_order,
    quotedAt,
    isLoading,
    error,
    refetch,
    priceRate,
    usdExchangeRate,
  }
}
