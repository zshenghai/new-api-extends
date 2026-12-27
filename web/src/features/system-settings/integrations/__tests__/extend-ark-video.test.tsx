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
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ArkVideoSettingsSection } from '../extend-ark-video'

function Fixture() {
  const [actions, setActions] = useState<HTMLDivElement | null>(null)
  return (
    <SettingsPageProvider actionsContainer={actions}>
      <div ref={setActions} />
      <ArkVideoSettingsSection
        defaultValues={{
          url: '',
          secret: '',
          resolve: false,
          task_header: false,
        }}
      />
    </SettingsPageProvider>
  )
}
function setup() {
  const request = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Fixture />
    </QueryClientProvider>
  )
  return { request, user: userEvent.setup() }
}
afterEach(() => vi.restoreAllMocks())
describe('Ark video', () => {
  it('changes the task header without sending the blank key or enabling asset resolution', async () => {
    const { request, user } = setup()
    await user.click(
      screen.getByRole('switch', { name: 'Return the upstream task ID' })
    )
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('/api/option/', {
        key: 'ark_video.task_header',
        value: true,
      })
    )
    expect(request).toHaveBeenCalledTimes(1)
  })
  it('requires the full resolver URL before enabling private HTTP resolution', async () => {
    const { request, user } = setup()
    const field = screen.getByLabelText('Asset resolver URL')
    const save = screen.getByRole('button', { name: 'Save Changes' })
    await user.click(
      screen.getByRole('switch', { name: 'Resolve media assets' })
    )
    await user.type(field, 'http://127.0.0.1:8080')
    await user.click(save)
    expect(
      await screen.findByText(
        'Provide a valid URL starting with http:// or https://'
      )
    ).toBeVisible()
    expect(request).not.toHaveBeenCalled()
    await user.type(field, '/internal/assets/resolve')
    await user.click(save)
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2))
    expect(request).toHaveBeenNthCalledWith(1, '/api/option/', {
      key: 'ark_video.url',
      value: 'http://127.0.0.1:8080/internal/assets/resolve',
    })
    expect(request).toHaveBeenNthCalledWith(2, '/api/option/', {
      key: 'ark_video.resolve',
      value: true,
    })
  })
  it('rejects invalid keys and clears a replacement after saving', async () => {
    const { request, user } = setup()
    const field = screen.getByLabelText('Asset service key')
    expect(field).toHaveAttribute('type', 'password')
    await user.type(field, 'invalid')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    expect(
      await screen.findByText('Use a Base64-encoded 32-byte key.')
    ).toBeVisible()
    expect(request).not.toHaveBeenCalled()
    await user.clear(field)
    await user.type(field, btoa('x'.repeat(32)))
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(field).toHaveValue(''))
    expect(request).toHaveBeenCalledTimes(1)
  })
})
