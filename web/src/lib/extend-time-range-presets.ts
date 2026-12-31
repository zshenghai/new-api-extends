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
import { getRollingDateRange } from './time'

// The calendar uses local Date objects for Beijing day labels.
export function beijingDay(ms: number) {
  const date = new Date(ms + 8 * 3600000)
  return new Date(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate())
}

const CALENDAR_TIME_RANGE_PRESETS = [
  { value: 'today', label: 'Today' },
  { value: 'yesterday', label: 'Yesterday' },
  { value: 'this-week', label: 'This week' },
  { value: 'last-week', label: 'Last week' },
  { value: 'this-month', label: 'Current month' },
  { value: 'last-month', label: 'Last month' },
] as const

export const DASHBOARD_ROLLING_RANGES = [
  { value: 'rolling-1d', label: 'Last 24 hours', days: 1 },
  { value: 'rolling-7d', label: 'Last 7 days', days: 7 },
  { value: 'rolling-14d', label: 'Last 14 days', days: 14 },
  { value: 'rolling-29d', label: 'Last 29 days', days: 29 },
] as const

export const DASHBOARD_TIME_RANGE_PRESETS = [
  ...CALENDAR_TIME_RANGE_PRESETS,
  ...DASHBOARD_ROLLING_RANGES,
] as const

export const LOG_TIME_RANGE_PRESETS = [
  ...CALENDAR_TIME_RANGE_PRESETS,
  { value: 'log-7d', label: 'Last 7 days' },
  { value: 'log-30d', label: 'Last 30 days' },
] as const

export type DashboardTimeRangePreset =
  (typeof DASHBOARD_TIME_RANGE_PRESETS)[number]['value']
export type LogTimeRangePreset =
  (typeof LOG_TIME_RANGE_PRESETS)[number]['value']

export function resolveTimeRangePreset(
  preset: DashboardTimeRangePreset | LogTimeRangePreset,
  now = new Date()
): { start: Date; end: Date } {
  const year = now.getFullYear()
  const month = now.getMonth()
  const date = now.getDate()
  const monday = date - ((now.getDay() + 6) % 7)
  const midnight = (day: number) => new Date(year, month, day)
  const before = (boundary: Date) => new Date(boundary.getTime() - 1)

  switch (preset) {
    case 'today':
      return { start: midnight(date), end: before(midnight(date + 1)) }
    case 'yesterday':
      return { start: midnight(date - 1), end: before(midnight(date)) }
    case 'this-week':
      return { start: midnight(monday), end: before(midnight(monday + 7)) }
    case 'last-week':
      return { start: midnight(monday - 7), end: before(midnight(monday)) }
    case 'this-month':
      return { start: midnight(1), end: before(new Date(year, month + 1, 1)) }
    case 'last-month':
      return { start: new Date(year, month - 1, 1), end: before(midnight(1)) }
    // Preserve the log picker's existing day-aligned rolling ranges.
    case 'log-7d':
      return { start: midnight(date - 6), end: before(midnight(date + 1)) }
    case 'log-30d':
      return { start: midnight(date - 29), end: before(midnight(date + 1)) }
    case 'rolling-1d':
      return getRollingDateRange(1, now)
    case 'rolling-7d':
      return getRollingDateRange(7, now)
    case 'rolling-14d':
      return getRollingDateRange(14, now)
    case 'rolling-29d':
      return getRollingDateRange(29, now)
  }
}
