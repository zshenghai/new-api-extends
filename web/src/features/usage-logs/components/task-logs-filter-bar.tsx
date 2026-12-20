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
import { useQueryClient, useIsFetching } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { Table } from '@tanstack/react-table'
import { useState, useMemo, useCallback } from 'react'
import { useTranslation } from 'react-i18next'

import { resolveTimeRangePreset } from '@/lib/extend-time-range-presets'

import { buildSearchParams } from '../lib/filter'
import type { DrawingLogFilters, LogCategory, TaskLogFilters } from '../types'
import { CompactDateTimeRangePicker } from './compact-date-time-range-picker'
import { useAppliedLogSearch } from './extend-use-applied-log-search'
import {
  LogsFilterField,
  LogsFilterInput,
  LogsFilterToolbar,
} from './logs-filter-toolbar'
import { useLogsViewScope } from './usage-logs-provider'

type TaskLikeLogCategory = Extract<LogCategory, 'drawing' | 'task'>
type TaskLogsFilters = DrawingLogFilters | TaskLogFilters

interface TaskLogsFilterBarProps<TData> {
  table: Table<TData>
  logCategory: TaskLikeLogCategory
}

function getFilterValue(
  filters: TaskLogsFilters,
  logCategory: TaskLikeLogCategory
): string {
  if (logCategory === 'drawing') {
    return (filters as DrawingLogFilters).mjId || ''
  }
  return (filters as TaskLogFilters).taskId || ''
}

function setFilterValue(
  filters: TaskLogsFilters,
  logCategory: TaskLikeLogCategory,
  value: string
): TaskLogsFilters {
  if (logCategory === 'drawing') {
    return { ...filters, mjId: value }
  }
  return { ...filters, taskId: value }
}

export function TaskLogsFilterBar<TData>(props: TaskLogsFilterBarProps<TData>) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const searchParams = useAppliedLogSearch()
  const { isAdminView: isAdmin } = useLogsViewScope()
  const fetchingLogs = useIsFetching({ queryKey: ['logs'] })

  const appliedFilters = useMemo<TaskLogsFilters>(() => {
    const baseFilters = {
      startTime:
        searchParams.startTime === undefined
          ? undefined
          : new Date(searchParams.startTime),
      endTime:
        searchParams.endTime === undefined
          ? undefined
          : new Date(searchParams.endTime),
      timePreset: searchParams.timePreset,
      ...(searchParams.channel
        ? { channel: String(searchParams.channel) }
        : {}),
    }
    return setFilterValue(
      baseFilters,
      props.logCategory,
      searchParams.filter ?? ''
    )
  }, [
    props.logCategory,
    searchParams.startTime,
    searchParams.endTime,
    searchParams.timePreset,
    searchParams.channel,
    searchParams.filter,
  ])
  const [draft, setDraft] = useState({
    source: appliedFilters,
    filters: appliedFilters,
  })
  const filters =
    draft.source === appliedFilters ? draft.filters : appliedFilters

  const handleChange = useCallback(
    (field: keyof TaskLogsFilters, value: Date | string | undefined) => {
      setDraft({
        source: appliedFilters,
        filters: { ...filters, [field]: value },
      })
    },
    [appliedFilters, filters]
  )

  const handleApply = useCallback(() => {
    const filterParams = buildSearchParams(filters, props.logCategory)
    navigate({
      to: '/usage-logs/$section',
      params: { section: props.logCategory },
      search: {
        ...filterParams,
        page: 1,
        pageSize: searchParams.pageSize,
      },
    })
    queryClient.invalidateQueries({ queryKey: ['logs'] })
  }, [filters, navigate, props.logCategory, queryClient, searchParams.pageSize])

  const handleReset = useCallback(() => {
    const { start, end } = resolveTimeRangePreset('today')
    setDraft({
      source: appliedFilters,
      filters: { startTime: start, endTime: end, timePreset: 'today' },
    })

    navigate({
      to: '/usage-logs/$section',
      params: { section: props.logCategory },
      search: {
        page: 1,
        startTime: start.getTime(),
        endTime: end.getTime(),
        timePreset: 'today',
      },
    })
    queryClient.invalidateQueries({ queryKey: ['logs'] })
  }, [appliedFilters, navigate, props.logCategory, queryClient])

  const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      if (e.key === 'Enter') handleApply()
    },
    [handleApply]
  )

  const handleFilterChange = useCallback(
    (value: string) => {
      setDraft({
        source: appliedFilters,
        filters: setFilterValue(filters, props.logCategory, value),
      })
    },
    [appliedFilters, filters, props.logCategory]
  )

  const filterValue = getFilterValue(filters, props.logCategory)
  const placeholder =
    props.logCategory === 'drawing'
      ? t('Filter by MjProxy task ID')
      : t('Filter by task ID')
  const hasAdditionalFilters = !!filterValue || !!filters.channel
  const dateRangeFilter = (
    <LogsFilterField wide>
      <CompactDateTimeRangePicker
        start={filters.startTime}
        end={filters.endTime}
        preset={filters.timePreset}
        onChange={({ start, end, preset }) => {
          setDraft({
            source: appliedFilters,
            filters: {
              ...filters,
              startTime: start,
              endTime: end,
              timePreset: preset,
            },
          })
        }}
      />
    </LogsFilterField>
  )
  const taskIdFilter = (
    <LogsFilterField>
      <LogsFilterInput
        aria-label={t('Task ID')}
        placeholder={placeholder}
        value={filterValue}
        onChange={(e) => handleFilterChange(e.target.value)}
        onKeyDown={handleKeyDown}
      />
    </LogsFilterField>
  )
  const channelFilter = isAdmin ? (
    <LogsFilterField>
      <LogsFilterInput
        placeholder={t('Channel ID')}
        value={filters.channel || ''}
        onChange={(e) => handleChange('channel', e.target.value)}
        onKeyDown={handleKeyDown}
      />
    </LogsFilterField>
  ) : null

  return (
    <LogsFilterToolbar
      table={props.table}
      primaryFilters={
        <>
          {dateRangeFilter}
          {taskIdFilter}
          {channelFilter}
        </>
      }
      mobilePinnedFilters={dateRangeFilter}
      mobileFilters={
        <>
          {taskIdFilter}
          {channelFilter}
        </>
      }
      mobileFilterCount={[filterValue, filters.channel].filter(Boolean).length}
      hasActiveFilters={hasAdditionalFilters || filters.timePreset !== 'today'}
      onSearch={handleApply}
      searchLoading={fetchingLogs > 0}
      onReset={handleReset}
    />
  )
}
