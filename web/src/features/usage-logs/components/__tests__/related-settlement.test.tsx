import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { buildApiParams } from '../../lib/utils'
import { RelatedSettlement } from '../extend-related-settlement'

test('only admin queries retain report identifiers including unassigned tokens', () => {
  const searchParams = { user_id: 2, token_id: -1, billing_model: 'example' }
  const build = (isAdmin: boolean) =>
    buildApiParams({ searchParams, page: 1, pageSize: 20, isAdmin })
  expect(build(true)).toMatchObject(searchParams)
  for (const key of Object.keys(searchParams)) {
    expect(build(false)).not.toHaveProperty(key)
  }
})

test('loads only the selected task settlement on demand and shows the adjustment', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [{ request: 'trace', at: 1767196800, quota: -20 }],
        actual: 80,
      },
    },
  })
  const client = new QueryClient()
  try {
    render(
      <QueryClientProvider client={client}>
        <RelatedSettlement user={2} task='local' request='trace' />
      </QueryClientProvider>
    )
    expect(get).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button'))
    expect(await screen.findByText(/^−/)).toBeTruthy()
    expect(get).toHaveBeenCalledWith(
      '/api/log/related-settlement',
      expect.objectContaining({
        params: { user_id: 2, task_id: 'local', request_id: 'trace' },
      })
    )
  } finally {
    get.mockRestore()
    client.clear()
  }
})
