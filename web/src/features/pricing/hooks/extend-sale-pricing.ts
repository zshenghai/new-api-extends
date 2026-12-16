import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo } from 'react'

import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { getPricing } from '../api'
import type { PricingData } from '../types'

async function getPersonalPricing(signal: AbortSignal): Promise<PricingData> {
  const { data } = await api.get('/api/pricing', {
    signal,
    params: { view: 'personal' },
    disableDuplicate: true,
  })
  return data
}

export function useSalePricingQuery(enabled: boolean, square: boolean) {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const personal = square && userId !== undefined

  const { data, dataUpdatedAt, isLoading, error, refetch } = useQuery({
    queryKey: ['pricing', personal ? 'personal' : 'catalog', userId ?? null],
    queryFn: async ({ signal }) =>
      requireServerSuccess(
        await (personal ? getPersonalPricing(signal) : getPricing())
      ),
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

  const catalog = useMemo(() => {
    if (personal && error) return undefined
    if (!quote || !data) return data
    const unconfigured = new Set(quote.unconfigured)
    return {
      ...data,
      data: data.data.map((model) => ({
        ...model,
        personal_ratio: Object.hasOwn(quote.ratios, model.model_name)
          ? quote.ratios[model.model_name]
          : undefined,
        sale_unconfigured: unconfigured.has(model.model_name),
      })),
    }
  }, [personal, error, quote, data])
  return { data: catalog, isLoading, error, refetch, personal, quotedAt }
}
