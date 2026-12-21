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

import { afterEach, expect, it, vi } from 'vitest'

import { DASHBOARD_CHART_PREFERENCES_STORAGE_KEY } from '../../constants'
import {
  buildDefaultDashboardFilters,
  getSavedChartPreferences,
  saveChartPreferences,
} from '../filters'

afterEach(() => {
  localStorage.removeItem(DASHBOARD_CHART_PREFERENCES_STORAGE_KEY)
  vi.useRealTimers()
})

it.each([
  [1, 'today'],
  [7, 'rolling-7d'],
  [14, 'rolling-14d'],
  [29, 'rolling-29d'],
])('migrates the legacy %i-day preference to %s', (days, preset) => {
  localStorage.setItem(
    DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
    JSON.stringify({
      defaultTimeRangeDays: days,
      defaultTimeGranularity: 'day',
    })
  )
  expect(getSavedChartPreferences()).toMatchObject({
    defaultTimeRange: preset,
    defaultTimeGranularity: 'day',
  })
})

it('defaults to the entire local day when no range preference exists', () => {
  const now = new Date(2026, 11, 20, 15, 30)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(now)
  expect(buildDefaultDashboardFilters()).toMatchObject({
    timePreset: 'today',
    start_timestamp: new Date(2026, 11, 20),
    end_timestamp: new Date(2026, 11, 20, 23, 59, 59, 999),
  })
})

it('restores a newly saved explicit last 24 hours range', () => {
  const now = new Date(2026, 11, 20, 15, 30)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(now)
  saveChartPreferences({
    ...getSavedChartPreferences(),
    defaultTimeRange: 'rolling-1d',
  })

  expect(buildDefaultDashboardFilters()).toMatchObject({
    timePreset: 'rolling-1d',
    start_timestamp: new Date(now.getTime() - 86_400_000),
    end_timestamp: now,
  })
})
