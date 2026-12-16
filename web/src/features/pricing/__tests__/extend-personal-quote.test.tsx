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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, cleanup } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { ModelCard } from '../components/model-card'
import { ModelDetailsContent } from '../components/model-details'
import { ModelPriceCell } from '../components/model-price-cell'
import type { PricingModel } from '../types'

vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
const clients: QueryClient[] = []
afterEach(() => {
  cleanup()
  clients.forEach((client) => client.clear())
  clients.length = 0
  vi.restoreAllMocks()
})
it('uses the personal multiplier instead of the selected route for a 100-per-request model', () => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { data: { groups: [] } } })
  useSystemConfigStore
    .getState()
    .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const personal: PricingModel = {
    id: 2,
    model_name: 'sample-fixed',
    quota_type: 1,
    model_price: 100,
    model_ratio: 0,
    completion_ratio: 0,
    enable_groups: ['default', 'vip'],
    group_ratio: { default: 1, vip: 0.7 },
    personal_ratio: 0.68,
  }
  render(
    <QueryClientProvider client={client}>
      <ModelCard model={personal} onClick={vi.fn()} selectedGroup='default' />
      <ModelPriceCell model={personal} options={{ selectedGroup: 'vip' }} />
      <ModelDetailsContent
        model={personal}
        groupRatio={personal.group_ratio ?? {}}
        usableGroup={{
          default: { desc: '', ratio: 1 },
          vip: { desc: '', ratio: 0.7 },
        }}
        endpointMap={{}}
        autoGroups={[]}
        priceRate={1}
        usdExchangeRate={1}
        tokenUnit='M'
      />
    </QueryClientProvider>
  )
  expect(screen.getAllByText('My multiplier: 0.68×')).toHaveLength(3)
  expect(screen.getAllByText(/^\$?68(?:\.0+)?$/).length).toBeGreaterThanOrEqual(
    3
  )
  expect(screen.queryByText(/^\$?(?:70|100)(?:\.0+)?$/)).not.toBeInTheDocument()
})
