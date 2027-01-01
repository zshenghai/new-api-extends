import { t } from 'i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import {
  dayRange,
  logSearch,
  rowFilter,
  type CostRow,
  type Report,
} from '../api'
import { exportCosts } from '../export'

const job: Report = {
  id: 'sample',
  status: 'done',
  segments: 1,
  cutoff: 1798732800,
  unit: 'CNY',
  filter: {
    ...dayRange('2026-12-01', '2026-12-31'),
    channel_id: 0,
    user_id: 9,
    token_id: -1,
    model: 'text',
  },
}
const row: CostRow = {
  date: '2026-12-31',
  channel_id: 4,
  channel_name: ' =2+2',
  user_id: 9,
  username: 'A"B',
  model: 'text',
  token_id: 0,
  token_name: 'ignored',
  count: 1,
  input: 100,
  output: 7,
  cache_read: 11,
  cache_write: 0,
  quantity: '107',
  billing_unit: 'tokens',
  list: '100',
  actual: '20',
  ratio: '0.3',
  effective_at: 1798646400,
  ends_at: 0,
  cost: '30',
  profit: '-10',
  margin: '-50',
  fallback: 0,
  warnings: 0,
}

const fileUrl = vi.fn((_file: Blob) => 'blob:report')
beforeEach(() => {
  Object.defineProperty(URL, 'createObjectURL', {
    configurable: true,
    value: fileUrl,
  })
  Object.defineProperty(URL, 'revokeObjectURL', {
    configurable: true,
    value: vi.fn(),
  })
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
})
afterEach(() => {
  fileUrl.mockClear()
  vi.restoreAllMocks()
  Reflect.deleteProperty(URL, 'createObjectURL')
  Reflect.deleteProperty(URL, 'revokeObjectURL')
})

it('intersects a channel day with the customer, unassigned token and billing model in the log URL', () => {
  expect(logSearch(rowFilter(job.filter, row, 'channel'))).toEqual({
    startTime: 1798646400000,
    endTime: 1798732799999,
    channel: '4',
    user_id: 9,
    token_id: -1,
    billing_model: 'text',
  })
})
it('exports 22 fields from all pages with the job currency, BOM, escaped names and signed losses', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { total: 1001, items: Array(1000).fill(row) },
      },
    })
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { total: 1001, items: [{ ...row, model: 'last' }] },
      },
    })
  await exportCosts(job, false, new AbortController().signal, t)
  expect(get).toHaveBeenLastCalledWith(
    '/api/cost-reports/sample/rows',
    expect.objectContaining({
      params: { dimension: 'csv', daily: true, page: 2, page_size: 1000 },
    })
  )
  const file = fileUrl.mock.calls[0][0]
  expect(new Uint8Array(await file.arrayBuffer()).slice(0, 3)).toEqual(
    new Uint8Array([239, 187, 191])
  )
  const lines = (await file.text()).trimEnd().split('\r\n')
  expect(lines).toHaveLength(1002)
  expect(lines[0].split('","')).toHaveLength(22)
  expect(lines[0]).toContain('"Estimated purchase cost (CNY)"')
  expect(lines[1]).toBe(
    `"2026-12-31","4","' =2+2","9","A""B","text","1","100","7","11","0","107","Token","100","20","0.3","2026-12-31 00:00:00","","30","-10","-50","0"`
  )
  expect(lines.at(-1)).toContain('"last"')
})
it('keeps historical token names and IDs separate from the unassigned bucket in a 24-column CSV', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        total: 3,
        items: [
          row,
          { ...row, token_id: 11, token_name: 'old' },
          { ...row, token_id: 11, token_name: 'new' },
        ],
      },
    },
  })
  await exportCosts(job, true, new AbortController().signal, t)
  const lines = (await fileUrl.mock.calls[0][0].text()).split('\r\n')
  expect(lines[0].split('","')).toHaveLength(24)
  expect(lines[1]).toContain('"","Unassigned","text"')
  expect(lines[2]).toContain('"11","old","text"')
  expect(lines[3]).toContain('"11","new","text"')
})
it('does not save a partial download when a page is truncated', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { total: 2, items: [row] } },
  })
  await expect(
    exportCosts(job, false, new AbortController().signal, t)
  ).rejects.toThrow('Cost report unavailable')
  expect(fileUrl).not.toHaveBeenCalled()
})

it.each([true, false])(
  'checks complete multi-page export and cancellation %s',
  async (byToken) => {
    const abort = new AbortController()
    const get = vi.spyOn(api, 'get').mockImplementation(async (_, config) => {
      const page = (config?.params as { page?: number } | undefined)?.page ?? 1
      const items = Array.from({ length: page === 13 ? 13 : 1000 }, (_, i) => ({
        ...row,
        model: `m${(page - 1) * 1000 + i}`,
      }))
      if (page === 2 && get.mock.calls.length === 2) abort.abort()
      return { data: { success: true, data: { total: 12013, items } } }
    })
    await exportCosts(job, byToken, abort.signal, t)
    expect(fileUrl).not.toHaveBeenCalled()
    await exportCosts(job, byToken, new AbortController().signal, t)
    const lines = (await fileUrl.mock.calls[0][0].text())
      .trimEnd()
      .split('\r\n')
    expect(lines).toHaveLength(12014)
    expect(
      lines
        .slice(1)
        .every(
          (line, i) =>
            line.includes(`"m${i}"`) &&
            line.split('","').length === (byToken ? 24 : 22)
        )
    ).toBe(true)
  }
)
