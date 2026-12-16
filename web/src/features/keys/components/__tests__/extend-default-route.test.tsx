import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { ApiKeysMutateDrawer } from '../api-keys-mutate-drawer'
import { ApiKeysProvider } from '../api-keys-provider'

afterEach(() => vi.restoreAllMocks())

test('uses the default route for each new key while sales pricing is enabled', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const responses: Record<string, unknown> = {
      '/api/status': { default_use_auto_group: true },
      '/api/user/models': ['default-model'],
      '/api/user/self/groups': {
        default: { desc: 'Standard', ratio: 1 },
        vip: { desc: 'VIP', ratio: 0.8 },
      },
      '/api/token/auto-groups': {
        groups: ['vip', 'default'],
        max_count: 3,
        fixed_default_route: true,
      },
    }
    return { data: { success: true, data: responses[url] } }
  })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={client}>
      <ApiKeysProvider>
        <ApiKeysMutateDrawer open onOpenChange={() => undefined} />
      </ApiKeysProvider>
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith('/api/user/models', {
      params: { group: 'default' },
    })
  )
  expect(screen.queryByText('Auto group order')).not.toBeInTheDocument()
  expect(screen.queryByText('Cross-group retry')).not.toBeInTheDocument()
  fireEvent.input(screen.getByLabelText('Name'), {
    target: { value: 'default-batch' },
  })
  fireEvent.input(screen.getByLabelText('Quantity'), {
    target: { value: '2' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  for (const [, payload] of post.mock.calls) {
    expect(payload).toMatchObject({
      group: 'default',
      cross_group_retry: false,
      auto_groups: [],
    })
  }
  client.clear()
})
