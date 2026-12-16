import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SalePricingSettings } from '../extend-sale-pricing-settings'

const path = '/api/sale-discounts'
const scope = 'admin.sales_pricing.update'

function renderSettings() {
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/verify/methods') {
      return {
        data: {
          success: true,
          data: {
            scope,
            methods: [{ method: 'password', available: true }],
            oauth_providers: [],
            password_encryption_enabled: false,
          },
        },
      }
    }
    const params = config?.params as { compare_policy?: string } | undefined
    if (params?.compare_policy) {
      return {
        data: {
          success: true,
          data: {
            model: 'demo-model',
            customers: 2,
            higher: 3,
            lower: 0,
            before: 550000000000,
            after: 800000000000,
          },
        },
      }
    }
    return {
      data: {
        success: true,
        data: {
          preview: {
            enabled: true,
            activation: { id: 8 },
            policy: { id: 3, policy: 'min_ratio' },
          },
        },
      },
    }
  })
  const post = vi.spyOn(api, 'post').mockImplementation(async (url) => ({
    data: {
      success: true,
      data:
        url === '/api/verify'
          ? { proof_token: 'one-use-test-proof', method: 'password', scope }
          : { id: 9 },
    },
  }))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SalePricingSettings onClose={vi.fn()} />
    </QueryClientProvider>
  )
  return { post, user: userEvent.setup() }
}

afterEach(() => vi.restoreAllMocks())

it('shows the disable impact and sends the change only after password confirmation', async () => {
  const { post, user } = renderSettings()
  expect(
    await screen.findByText(/New requests return to legacy pricing/)
  ).toBeVisible()
  await user.click(
    screen.getByRole('button', { name: 'Disable sales pricing' })
  )
  const verification = await screen.findByRole('dialog', {
    name: 'Disable sales pricing',
  })
  const password = await within(verification).findByLabelText('Password', {
    selector: 'input',
  })
  expect(post).not.toHaveBeenCalled()
  await user.type(password, 'only-for-verification')
  await user.click(within(verification).getByRole('button', { name: 'Verify' }))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      path,
      {
        action: 'disable',
        operation_id: expect.any(String),
        expected_version: 8,
      },
      { headers: { 'X-Security-Proof': 'one-use-test-proof' } }
    )
  )
  expect(post).toHaveBeenCalledWith(
    '/api/verify',
    expect.objectContaining({
      scope,
      context: { change: 'disable', expected_version: 8 },
      password: 'only-for-verification',
    }),
    expect.anything()
  )
})

it('previews the strategy impact and does not write when identity verification is canceled', async () => {
  const { post, user } = renderSettings()
  await user.click(await screen.findByRole('button', { name: 'Change policy' }))
  const preview = await screen.findByRole('alertdialog', {
    name: 'Change policy',
  })
  expect(
    await within(preview).findByText('demo-model: 0.55 → 0.8')
  ).toBeVisible()
  expect(
    within(preview).getByText(
      'Visible customers affected: 2. Model prices rising: 3. Falling: 0.'
    )
  ).toBeVisible()
  await user.click(within(preview).getByRole('button', { name: 'Continue' }))
  const verification = await screen.findByRole('dialog', {
    name: 'Change policy',
  })
  await user.click(within(verification).getByRole('button', { name: 'Cancel' }))
  expect(post).not.toHaveBeenCalled()
  expect(screen.getByRole('button', { name: 'Change policy' })).toBeEnabled()
})
