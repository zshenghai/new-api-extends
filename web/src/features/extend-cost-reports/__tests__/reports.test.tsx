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
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { CostReports } from '..'

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.setUser(null)
  vi.restoreAllMocks()
})

function reports(status: 'done' | 'running' | 'failed', logVisible = true) {
  const auth = useAuthStore.getState().auth
  auth.setUser({
    id: 1,
    username: 'test',
    role: 10,
    permissions: { admin_permissions: { cost_reports: { read: true } } },
  })
  const query = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  query.setQueryData(['status'], {
    SidebarModulesAdmin: JSON.stringify({
      console: { enabled: true, log: logVisible },
    }),
  })
  const root = createRootRoute()
  const admin = createRoute({
    getParentRoute: () => root,
    id: '_authenticated',
  })
  const page = createRoute({
    getParentRoute: () => admin,
    path: 'cost-reports',
    component: CostReports,
    validateSearch: (s: Record<string, unknown>) => s,
  })
  const logs = createRoute({
    getParentRoute: () => admin,
    path: 'usage-logs/$section',
    component: () => null,
  })
  const router = createRouter({
    routeTree: root.addChildren([admin.addChildren([page, logs])]),
    history: createMemoryHistory({
      initialEntries: ['/cost-reports?job=test&dimension=model&page=2'],
    }),
  })
  const job = {
    id: 'test',
    unit: 'CNY',
    status,
    segments: 3,
    cutoff: 1704124799,
    filter: {
      start: 1704038400,
      end: 1704124799,
      user_id: 9,
      token_id: 44,
      model: '',
      channel_id: 0,
    },
  }
  const row = {
    count: 2,
    list: '80',
    actual: '60',
    cost: '40',
    profit: '20',
    margin: '33.333333',
    model: 'demo',
    warnings: 1,
    fallback: 3,
  }
  const get = vi.spyOn(api, 'get').mockImplementation(async (path, config) => {
    if (path.endsWith('/options')) {
      return {
        data: {
          success: true,
          data: {
            models: [],
            channels: [],
            total: 2,
            items: [
              { id: 9, name: 'first' },
              { id: 10, name: 'second' },
            ],
            tokens:
              (config?.params as { user_id: number } | undefined)?.user_id === 9
                ? [{ id: 44, name: 'old' }]
                : [],
          },
        },
      }
    }
    if (path.endsWith('/rows')) {
      return {
        data: {
          success: true,
          data: { items: [row], total: 21, summary: row },
        },
      }
    }
    if (path === '/api/status') {
      return { data: { success: true, data: query.getQueryData(['status']) } }
    }
    return { data: { success: true, data: job } }
  })
  render(
    <QueryClientProvider client={query}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { get, router, user: userEvent.setup() }
}

it('restores a completed job and its page, but hides log navigation when log visibility was revoked', async () => {
  const { get } = reports('done', false)
  expect(await screen.findByRole('button', { name: 'demo' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Open menu' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Export CSV' })).toBeNull()
  expect(screen.getByText('2 / 2')).toBeVisible()
  expect(screen.getAllByRole('alert')).toHaveLength(2)
  expect(get).toHaveBeenCalledWith(
    '/api/cost-reports/test/rows',
    expect.objectContaining({
      params: { dimension: 'model', page: 2, page_size: 20, daily: false },
    })
  )
})

it('keeps the original report page when returning from exact billing-model log navigation', async () => {
  const { router, user } = reports('done')
  await user.click(await screen.findByRole('button', { name: 'Open menu' }))
  await user.click(
    await screen.findByRole('menuitem', { name: 'View usage logs' })
  )
  await waitFor(() =>
    expect(router.state.location.pathname).toBe('/usage-logs/common')
  )
  expect(router.state.location.search).toMatchObject({
    user_id: 9,
    token_id: 44,
    billing_model: 'demo',
    startTime: 1704038400000,
    endTime: 1704124799999,
  })
  router.history.back()
  expect(await screen.findByText('2 / 2')).toBeVisible()
  expect(router.state.location.search).toMatchObject({
    job: 'test',
    dimension: 'model',
    page: 2,
  })
})

it('drops the previous token and hides stale downloads when the customer changes', async () => {
  const { get, user } = reports('done')
  expect(await screen.findByDisplayValue('old · #44')).toBeVisible()
  await user.click(screen.getByRole('combobox', { name: 'Customer' }))
  await user.click(await screen.findByRole('option', { name: 'second · #10' }))
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/cost-reports/options',
      expect.objectContaining({ params: { user_id: 10, job_id: 'test' } })
    )
  )
  expect(screen.queryByDisplayValue('old · #44')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Export CSV' })).toBeNull()
  expect(screen.getByRole('combobox', { name: 'Token name' })).toHaveValue(
    'Token name · All'
  )
})

it.each(['running', 'failed'] as const)(
  'does not request rows or enable download for a %s job',
  async (status) => {
    const { get } = reports(status)
    if (status === 'running') await screen.findByText(/Completed segments/)
    else await screen.findByText('Cost report unavailable')
    expect(get.mock.calls.some(([path]) => path.endsWith('/rows'))).toBe(false)
    expect(screen.queryByRole('button', { name: 'Export CSV' })).toBeNull()
  }
)

it('uses a single whole-day range picker with log shortcuts', async () => {
  const user = userEvent.setup()
  reports('done')
  await user.click(
    await screen.findByRole('button', { name: '2024-01-01 ~ 2024-01-01' })
  )
  expect(screen.getByRole('button', { name: 'Yesterday' })).toBeEnabled()
  const end = screen.getByLabelText('End date')
  expect(end).toHaveAttribute('type', 'date')
  fireEvent.change(end, { target: { value: '2024-01-03' } })
  await user.click(screen.getByRole('button', { name: 'Confirm' }))
  expect(
    await screen.findByRole('button', { name: '2024-01-01 ~ 2024-01-03' })
  ).toBeEnabled()
})
