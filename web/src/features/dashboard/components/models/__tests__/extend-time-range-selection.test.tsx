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

import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest'

import { ModelsFilter } from '../models-filter-dialog'

const getAnimationsDescriptor = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'getAnimations'
)

beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
})

afterAll(() => {
  if (getAnimationsDescriptor) {
    Object.defineProperty(
      HTMLElement.prototype,
      'getAnimations',
      getAnimationsDescriptor
    )
  } else {
    Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
  }
})

afterEach(() => {
  vi.useRealTimers()
})

it('highlights a named preset and re-resolves it at apply time across midnight', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 11, 20, 23, 45))
  const onFilterChange = vi.fn()
  render(
    <ModelsFilter
      currentFilters={{
        start_timestamp: new Date(2026, 11, 19, 12),
        end_timestamp: new Date(2026, 11, 20, 12),
      }}
      onFilterChange={onFilterChange}
      onReset={() => undefined}
    />
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Filter' }))
  const dialog = within(
    screen.getByRole('dialog', { name: 'Model Analytics Filters' })
  )
  expect(dialog.getByRole('button', { name: 'Last 24 hours' })).toHaveAttribute(
    'aria-pressed',
    'false'
  )

  const today = dialog.getByRole('button', { name: 'Today' })
  today.focus()
  await user.keyboard('{Enter}')
  expect(today).toHaveAttribute('aria-pressed', 'true')

  vi.setSystemTime(new Date(2026, 11, 21, 0, 15))
  await user.click(dialog.getByRole('button', { name: 'Apply Filters' }))
  expect(onFilterChange).toHaveBeenCalledWith({
    timePreset: 'today',
    start_timestamp: new Date(2026, 11, 21),
    end_timestamp: new Date(2026, 11, 21, 23, 59, 59, 999),
    time_granularity: 'hour',
  })
})
