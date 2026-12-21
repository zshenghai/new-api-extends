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

import { describe, expect, it } from 'vitest'

import { buildBaseParams } from '@/features/usage-logs/lib/utils'

import {
  resolveTimeRangePreset,
  type DashboardTimeRangePreset,
} from '../extend-time-range-presets'

describe('local calendar ranges', () => {
  const now = new Date(2026, 11, 20, 15, 30)
  const ranges = [
    ['today', new Date(2026, 11, 20), new Date(2026, 11, 20, 23, 59, 59, 999)],
    [
      'yesterday',
      new Date(2026, 11, 19),
      new Date(2026, 11, 19, 23, 59, 59, 999),
    ],
    [
      'this-week',
      new Date(2026, 11, 14),
      new Date(2026, 11, 20, 23, 59, 59, 999),
    ],
    [
      'last-week',
      new Date(2026, 11, 7),
      new Date(2026, 11, 13, 23, 59, 59, 999),
    ],
    [
      'this-month',
      new Date(2026, 11, 1),
      new Date(2026, 11, 31, 23, 59, 59, 999),
    ],
    [
      'last-month',
      new Date(2026, 10, 1),
      new Date(2026, 10, 30, 23, 59, 59, 999),
    ],
  ] satisfies [DashboardTimeRangePreset, Date, Date][]

  it.each(ranges)(
    'resolves %s from one Sunday query time',
    (preset, start, end) => {
      expect(resolveTimeRangePreset(preset, now)).toEqual({ start, end })
    }
  )

  it('starts the current week at Monday midnight even at the exact boundary', () => {
    const monday = new Date(2026, 11, 21)
    expect(resolveTimeRangePreset('this-week', monday)).toEqual({
      start: monday,
      end: new Date(2026, 11, 27, 23, 59, 59, 999),
    })
    expect(resolveTimeRangePreset('last-week', monday).end.getTime()).toBe(
      monday.getTime() - 1
    )
  })

  it.each([
    [
      new Date(2027, 0, 5),
      new Date(2026, 11, 1),
      new Date(2026, 11, 31, 23, 59, 59, 999),
    ],
    [
      new Date(2024, 2, 5),
      new Date(2024, 1, 1),
      new Date(2024, 1, 29, 23, 59, 59, 999),
    ],
    [
      new Date(2026, 2, 5),
      new Date(2026, 1, 1),
      new Date(2026, 1, 28, 23, 59, 59, 999),
    ],
  ])(
    'uses the entire previous month when querying on %s',
    (queryTime, start, end) => {
      expect(resolveTimeRangePreset('last-month', queryTime)).toEqual({
        start,
        end,
      })
      expect(resolveTimeRangePreset('this-month', start)).toEqual({
        start,
        end,
      })
    }
  )

  it.each([
    [new Date(2026, 2, 9), new Date(2026, 2, 8)],
    [new Date(2026, 10, 2), new Date(2026, 10, 1)],
  ])(
    'uses local calendar midnights surrounding the DST transition before %s',
    (nextMidnight, start) => {
      const expected = {
        start,
        end: new Date(nextMidnight.getTime() - 1),
      }
      expect(resolveTimeRangePreset('yesterday', nextMidnight)).toEqual(
        expected
      )
      expect(resolveTimeRangePreset('today', start)).toEqual(expected)
    }
  )

  it('keeps the rolling last 24 hours separate from local today', () => {
    expect(resolveTimeRangePreset('rolling-1d', now)).toEqual({
      start: new Date(now.getTime() - 86_400_000),
      end: now,
    })
  })

  it('sends the last second or millisecond and excludes the next month boundary', () => {
    const { start, end } = resolveTimeRangePreset('last-month', now)
    const config = {
      page: 1,
      pageSize: 20,
      searchParams: { startTime: start.getTime(), endTime: end.getTime() },
    }
    const nextMonth = new Date(2026, 11, 1).getTime()

    expect(buildBaseParams(config).end_timestamp).toBe(nextMonth / 1000 - 1)
    expect(
      buildBaseParams({ ...config, useMilliseconds: true }).end_timestamp
    ).toBe(nextMonth - 1)
  })
})
