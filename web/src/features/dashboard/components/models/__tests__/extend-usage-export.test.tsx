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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { it, expect, vi, afterEach } from 'vitest'

import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { UsageExportDialog } from '../extend-usage-export-dialog'

afterEach(() => vi.restoreAllMocks())

function renderDialog(enabled = true, days = 365) {
  const client = new QueryClient()
  client.setQueryData(STATUS_QUERY_KEY, {
    log_export_enabled: enabled,
    log_max_range_days: days,
  })
  render(
    <QueryClientProvider client={client}>
      <UsageExportDialog
        filters={{
          start_timestamp: new Date('2026-01-01T16:00:00Z'),
          end_timestamp: new Date('2026-01-03T15:59:59Z'),
        }}
      />
    </QueryClientProvider>
  )
}

it('hides usage export when the site disables customer log downloads', () => {
  renderDialog(false)
  expect(screen.queryByRole('button', { name: 'Export usage' })).toBeNull()
})

it('inherits Beijing dates, supports keyboard grouping, and keeps an empty export open', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { unit: 'USD', rows: [] } },
  })
  const user = userEvent.setup()
  renderDialog()
  const button = screen.getByRole('button', { name: 'Export usage' })
  button.focus()
  await user.keyboard('{Enter}')
  const dialog = await screen.findByRole('dialog', { name: 'Export usage' })
  expect(dialog).toHaveTextContent('2026-01-02')
  expect(dialog).toHaveTextContent('2026-01-03')
  const radios = screen.getAllByRole('radio')
  expect(radios).toHaveLength(4)
  expect(radios[0]).toBeChecked()
  radios[0].focus()
  await user.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}')
  expect(radios[3]).toBeChecked()
  await user.click(screen.getByRole('button', { name: 'Confirm export' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('No data')
  expect(get).toHaveBeenCalledWith(
    '/api/log/self/export',
    expect.objectContaining({
      params: {
        start_timestamp: 1767283200,
        end_timestamp: 1767455999,
        usage_dimension: 'date_token_model',
      },
    })
  )
  await user.keyboard('{Escape}')
  await waitFor(() => expect(button).toHaveFocus())
})

it('rejects a date preset over the configured range', async () => {
  const user = userEvent.setup()
  renderDialog(true, 7)
  await user.click(screen.getByRole('button', { name: 'Export usage' }))
  await user.click(await screen.findByRole('button', { name: 'Last 30 days' }))
  expect(screen.getByRole('button', { name: 'Confirm export' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Last 7 days' }))
  expect(screen.getByRole('button', { name: 'Confirm export' })).toBeEnabled()
})

it.each([
  ['By date', '', ''],
  ['Date + model', '"Model",', '"A",'],
  ['Date + token', '"Token name",', `"' =A1",`],
  ['Date + token + model', '"Token name","Model",', `"' =A1","A",`],
])(
  'exports %s with usage and exact amounts but no quota columns',
  async (name, columns, values) => {
    const user = userEvent.setup()
    const fileUrl = vi.fn((_file: Blob) => 'blob:usage')
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      value: fileUrl,
    })
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      value: vi.fn(),
    })
    try {
      vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(
        () => {}
      )
      vi.spyOn(api, 'get').mockResolvedValue({
        data: {
          success: true,
          data: {
            unit: 'CNY',
            rows: [
              {
                date: '2026-01-02',
                token: ' =A1',
                model: 'A',
                count: 1,
                input: 2,
                output: 4,
                cache_read: null,
                cache_write: null,
                quantity: '6',
                billing_unit: 'tokens',
                ratio: columns.includes('Model') ? '0.8' : 'mixed',
                valid_from: columns.includes('Model')
                  ? '2025-12-29 12:00:00'
                  : undefined,
                list_amount: '0.021',
                charge: '1',
                refund: '3',
                net: '-2',
                charge_amount: '0.0000001',
                refund_amount: '0.0000003',
                net_amount: '-0.0000002',
              },
            ],
          },
        },
      })
      renderDialog()
      await user.click(screen.getByRole('button', { name: 'Export usage' }))
      await user.click(await screen.findByRole('radio', { name }))
      await user.click(screen.getByRole('button', { name: 'Confirm export' }))
      await waitFor(() => expect(fileUrl).toHaveBeenCalledOnce())
      const file = fileUrl.mock.calls[0][0]
      expect(new Uint8Array(await file.arrayBuffer()).slice(0, 3)).toEqual(
        new Uint8Array([239, 187, 191])
      )
      const [header, row] = (await file.text()).split('\r\n')
      expect(header).toBe(
        `"Date",${columns}"Billed requests","Input Tokens","Output Tokens","Total tokens","Cache Read (Tokens)","Cache Write (Tokens)","Billed quantity","Billing unit","Historical multiplier","Effective from (Beijing time)","Effective until (exclusive, Beijing time)","List amount at current prices (CNY)","Charges (CNY)","Refund (CNY)","Net spend (CNY)"`
      )
      expect(row).toBe(
        `"2026-01-02",${values}"1","2","4","6","","","6","Token",${columns.includes('Model') ? '"0.8","2025-12-29 12:00:00"' : '"Multiple rates",""'},"","0.021","0.0000001","0.0000003","-0.0000002"`
      )
    } finally {
      Reflect.deleteProperty(URL, 'createObjectURL')
      Reflect.deleteProperty(URL, 'revokeObjectURL')
    }
  }
)
