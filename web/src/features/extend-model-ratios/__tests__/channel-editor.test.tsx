import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ChannelEditor } from '../channel-editor'

afterEach(() => vi.restoreAllMocks())
function editor(editable = true) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const onClose = vi.fn()
  const current = { ratio: 0.6, effective_at: 1798646400, ends_at: 0 }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        version: 3,
        ratio: 0.8,
        uniform_ratio: 0.7,
        intervals: [current],
        history: [],
      },
    },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { before: [current], after: [{ ...current, ratio: 0 }] },
    },
  })
  const target = { channel_id: 5, model_name: 'demo' }
  render(
    <QueryClientProvider client={client}>
      <ChannelEditor
        owner={1}
        target={target}
        row={{ ...target, ratio: 0.6, uniform_ratio: 0.9 }}
        editable={editable}
        onClose={onClose}
      />
    </QueryClientProvider>
  )
  return { post, onClose, user: userEvent.setup() }
}

it('previews a zero override as free and submits the same operation and version only after confirmation', async () => {
  const { post, onClose, user } = editor()
  const ratio = await screen.findByRole('textbox', {
    name: 'Purchase multiplier',
  })
  await user.clear(ratio)
  await user.type(ratio, '0')
  await user.click(screen.getByRole('button', { name: 'Preview' }))
  const dialog = await screen.findByRole('alertdialog')
  expect(within(dialog).getByText('0')).toBeVisible()
  expect(post).toHaveBeenCalledOnce()
  const payload = post.mock.calls[0][1]
  expect(payload).toMatchObject({
    channel_id: 5,
    model_name: 'demo',
    expected_version: 3,
    ratio: '0',
    action: 'set',
    preview: true,
    operation_id: expect.any(String),
  })
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
  expect(post.mock.calls[1][1]).toEqual({
    ...(payload as object),
    preview: false,
  })
})
it('rejects excess precision before preview and clears a rule without sending a ratio', async () => {
  const { post, user } = editor()
  const ratio = await screen.findByRole('textbox', {
    name: 'Purchase multiplier',
  })
  await user.clear(ratio)
  await user.type(ratio, '0.1234567890123')
  await user.click(screen.getByRole('button', { name: 'Preview' }))
  expect(await screen.findByRole('alert')).toBeVisible()
  expect(ratio).toHaveAttribute('aria-invalid', 'true')
  expect(post).not.toHaveBeenCalled()
  await user.selectOptions(screen.getByRole('combobox'), 'clear')
  await user.click(screen.getByRole('button', { name: 'Preview' }))
  await screen.findByRole('alertdialog')
  expect(post.mock.calls[0][1]).toMatchObject({
    action: 'clear',
    ratio: undefined,
    preview: true,
  })
})
it('shows history without a form for read-only access', async () => {
  editor(false)
  expect(await screen.findByRole('heading', { name: 'History' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Preview' })).toBeNull()
})

it('uses the fetched price and version together and protects edits', async () => {
  const { post, user } = editor()
  const input = await screen.findByRole('textbox', {
    name: 'Purchase multiplier',
  })
  expect(input).toHaveValue('0.8')
  vi.mocked(api.get).mockResolvedValueOnce({
    data: {
      success: true,
      data: { version: 4, ratio: 0.9, intervals: [], history: [] },
    },
  })
  await user.clear(input)
  await user.type(input, '0.5')
  await user.click(screen.getByRole('button', { name: 'Reload' }))
  const dialog = await screen.findByRole('alertdialog')
  await user.click(within(dialog).getByRole('button', { name: 'Reload' }))
  await waitFor(() =>
    expect(
      screen.getByRole('textbox', { name: 'Purchase multiplier' })
    ).toHaveValue('0.9')
  )
  await user.click(screen.getByRole('button', { name: 'Preview' }))
  await waitFor(() =>
    expect(post.mock.calls[0][1]).toMatchObject({
      ratio: '0.9',
      expected_version: 4,
    })
  )
})
