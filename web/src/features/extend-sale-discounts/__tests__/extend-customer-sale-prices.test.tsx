import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { CustomerSalePrices } from '../extend-customer-sale-prices'
import { SaleDiscountPanel } from '../extend-sale-discount-panel'

const userId = 14
const legacyModel = {
  model: 'kimi-k3.1-pro',
  available: true,
  has_base_price: true,
  legacy_routes: [
    { group: 'kiro', ratio: 0.42 },
    { group: 'self', ratio: 0.55 },
  ],
}

function renderCustomer() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <CustomerSalePrices userId={userId} />
    </QueryClientProvider>
  )
  return userEvent.setup()
}

afterEach(() => vi.restoreAllMocks())

it('scrolls the table independently and resets pagination when filtering customer rules', async () => {
  const models = Array.from({ length: 23 }, (_, i) => ({
    ...legacyModel,
    model: `demo-${i}`,
    has_customer_price: i === 21,
  }))
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { enabled: false, models } },
  })
  const user = renderCustomer()
  const region = await screen.findByRole('region', {
    name: 'Current model multipliers',
  })
  expect(region).toHaveClass('overflow-auto', 'min-h-0')
  expect(within(region).getAllByRole('row')).toHaveLength(21)
  expect(within(region).queryByRole('navigation')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  expect(screen.getByText('demo-22')).toBeVisible()
  await user.selectOptions(
    screen.getByLabelText('Customer special price'),
    'special'
  )
  expect(screen.getByText('demo-21')).toBeVisible()
  expect(screen.queryByText('demo-22')).toBeNull()
  await user.type(screen.getByRole('searchbox'), 'DEMO-0')
  expect(screen.getByText('No models available')).toBeVisible()
  await user.selectOptions(
    screen.getByLabelText('Customer special price'),
    'all'
  )
  expect(screen.getByText('demo-0')).toBeVisible()
  await user.clear(screen.getByRole('searchbox'))
  await user.selectOptions(screen.getByLabelText('Rows per page'), '50')
  expect(screen.getByText('demo-22')).toBeVisible()
})

it('shows only model and current legacy multipliers, then loads history for the selected model', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (path, config) => {
    const params = config?.params as { view?: string } | undefined
    if (params?.view === 'customer_models') {
      return {
        data: {
          success: true,
          data: { enabled: false, models: [legacyModel] },
        },
      }
    }
    if (path === '/api/sale-discounts/history') {
      return {
        data: {
          success: true,
          data: {
            processed_through: 1796620000,
            page: { total: 0, items: [] },
          },
        },
      }
    }
    return {
      data: {
        success: true,
        data: {
          preview: {
            enabled: false,
            at: 1796620000,
            group: 'vip',
            quotes: { [legacyModel.model]: { ratio_scaled: 750000000000 } },
          },
          rules: [],
          groups: ['vip'],
        },
      },
    }
  })
  const user = renderCustomer()
  const model = await screen.findByRole('button', { name: legacyModel.model })
  expect(
    screen.getAllByRole('columnheader').map((cell) => cell.textContent)
  ).toEqual(['Model', 'Current multiplier'])
  expect(
    within(screen.getAllByRole('row')[1]).getByText('0.42 / 0.55')
  ).toBeVisible()
  expect(get).not.toHaveBeenCalledWith(
    '/api/sale-discounts/history',
    expect.anything()
  )

  model.focus()
  await user.keyboard('{Enter}')
  expect(screen.getByRole('button', { name: 'Back' })).toHaveFocus()
  expect(screen.getByText('kiro: 0.42')).toBeVisible()
  expect(screen.getByText('self: 0.55')).toBeVisible()
  expect(await screen.findByText('No history data available')).toBeVisible()
  expect(screen.getByText('Sales multiplier preview')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Edit special price' }))
  expect(screen.getByRole('button', { name: 'Save' })).toBeVisible()
  expect(
    screen.queryByRole('button', { name: 'Include in opening prices' })
  ).not.toBeInTheDocument()
  expect(
    screen.getByRole('heading', { name: 'Effective sales price history' })
  ).toBeVisible()
  expect(get).toHaveBeenCalledWith('/api/sale-discounts/history', {
    params: { user_id: userId, model: legacyModel.model, p: 1, page_size: 10 },
  })
  await user.click(screen.getByRole('button', { name: 'Back' }))
  expect(screen.getByRole('button', { name: legacyModel.model })).toHaveFocus()
})

it('shows an unconfigured discount as the current baseline, and retains retired models for history', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        enabled: true,
        preview: {
          enabled: true,
          at: 1796620000,
          group: 'vip',
          quotes: { retired: { ratio_scaled: 1000000000000 } },
        },
        page: { total: 0, items: [] },
        models: [
          {
            model: 'baseline',
            available: true,
            has_base_price: true,
            ratio_scaled: 1000000000000,
          },
          { model: 'retired', available: false, has_base_price: false },
          {
            model: 'missing-base-price',
            available: true,
            has_base_price: false,
          },
        ],
      },
    },
  })
  const user = renderCustomer()
  const baseline = await screen.findByRole('row', { name: 'baseline 1' })
  expect(baseline).toBeVisible()
  expect(screen.getByRole('row', { name: 'retired Unavailable' })).toBeVisible()
  expect(
    screen.getByRole('row', { name: 'missing-base-price Not configured' })
  ).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'retired' }))
  expect(await screen.findByText('Sales pricing enabled')).toBeVisible()
  expect(screen.getByText('Effective multiplier: Unavailable')).toBeVisible()
  expect(screen.queryByText('1 · Default price')).not.toBeInTheDocument()
})

it('cancels the selected future version without clearing the current price', async () => {
  const user = userEvent.setup()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        preview: {
          enabled: true,
          at: 100,
          group: 'vip',
          quotes: {
            demo: {
              ratio_scaled: 800000000000,
              group_rule_id: 1,
              group_ratio_scaled: 800000000000,
            },
          },
        },
        groups: ['vip'],
        rules: [
          {
            id: 3,
            record_kind: 'group_rule',
            effective_at: 300,
            ratio_scaled: 600000000000,
          },
          {
            id: 2,
            record_kind: 'group_rule',
            effective_at: 200,
            ratio_scaled: 500000000000,
          },
        ],
      },
    },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { id: 4, record_kind: 'group_rule' } },
  })
  render(
    <QueryClientProvider client={client}>
      <SaleDiscountPanel modelName='demo' />
    </QueryClientProvider>
  )
  const actions = await screen.findAllByRole('button', {
    name: 'Cancel scheduled price',
  })
  await user.click(actions[1])
  expect(post).not.toHaveBeenCalled()
  const dialog = await screen.findByRole('alertdialog')
  await user.click(within(dialog).getByRole('button', { name: 'Continue' }))
  expect(post).toHaveBeenCalledWith(
    '/api/sale-discounts',
    expect.objectContaining({
      group: 'vip',
      model: 'demo',
      action: 'clear',
      cancel_id: 2,
      expected_version: 3,
    }),
    undefined
  )
  client.clear()
})
