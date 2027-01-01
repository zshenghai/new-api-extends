import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  render,
  screen,
  within,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { ModelRatios } from '..'

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.setUser(null)
  vi.restoreAllMocks()
})

function ratios(entry: string, admin = false) {
  useAuthStore.getState().auth.setUser({
    id: 9,
    username: 'test',
    role: admin ? 10 : 1,
    permissions: {
      admin_permissions: admin
        ? { purchase_ratios: { read: true }, model_ratios: { read: true } }
        : {},
    },
  })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const page = createRoute({
    getParentRoute: () => auth,
    path: 'model-ratios',
    component: ModelRatios,
    validateSearch: (s: Record<string, unknown>) => s,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([page])]),
    history: createMemoryHistory({ initialEntries: [entry] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return userEvent.setup()
}

it('ignores injected owner and channel parameters and hides preview ratios on the customer page', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [{ model_name: 'demo', ratio: 0.123 }],
        enabled: false,
        total: 1,
      },
    },
  })
  ratios('/model-ratios?view=channel&channel_id=81&user_id=16')
  const region = await screen.findByRole('region', { name: 'Model Ratios' })
  expect(region).toHaveClass('overflow-auto', 'min-h-0')
  expect(within(region).getByText('demo')).toBeVisible()
  expect(screen.queryByText('0.123')).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Channel' })).toBeNull()
  expect(get).toHaveBeenCalledOnce()
  expect(get).toHaveBeenCalledWith('/api/model-ratios/self', {
    params: { p: 1, page_size: 20, keyword: undefined },
  })
})

it('preserves server pagination while viewing a channel, then resets it on scope change without granting write access', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (path, config) => {
    const q = config?.params as { p: number; scope: string }
    if (path.endsWith('options')) {
      return {
        data: {
          success: true,
          data: { items: [{ name: 'test', id: 2 }], total: 1 },
        },
      }
    }
    return {
      data: {
        success: true,
        data: {
          items:
            q.scope === 'history'
              ? []
              : [
                  {
                    model_name: `model-${q.p}`,
                    channel_id: 2,
                    ratio: 0,
                    uniform_ratio: 0.4,
                  },
                ],
          total: q.scope === 'history' ? 0 : 21,
          uniform_ratio: 0.4,
        },
      },
    }
  })
  const user = ratios('/model-ratios?view=channel&channel_id=2', true)
  expect(await screen.findByText('model-1')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  expect(screen.getByRole('tab', { name: 'By channel' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  expect(await screen.findByText('model-2')).toBeVisible()
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Models' }),
    'history'
  )
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith('/api/model-ratios', {
      params: expect.objectContaining({
        view: 'channel',
        channel_id: 2,
        p: 1,
        scope: 'history',
      }),
    })
  )
  expect(await screen.findByText('No results found')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeDisabled()
})

it.each([false, true])(
  'distinguishes preview, active and missing prices when enabled=%s',
  async (enabled) => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          enabled,
          total: 3,
          items: [
            {
              model_name: 'priced',
              ratio: 0.68,
              legacy_routes: [
                { group: 'a', ratio: 0.84 },
                { group: 'b', ratio: 0.68 },
              ],
            },
            { model_name: 'offline', available: false },
            { model_name: 'unpriced', available: true, has_base_price: false },
          ],
        },
      },
    })
    ratios('/model-ratios?view=user&user_id=16', true)
    expect(await screen.findByText('Unavailable')).toBeVisible()
    expect(screen.getByText('Not configured')).toBeVisible()
    expect(screen.getByText('0.68')).toBeVisible()
    expect(Boolean(screen.queryByText('a · 0.84'))).toBe(!enabled)
    expect(Boolean(screen.queryByText('b · 0.68'))).toBe(!enabled)
  }
)
