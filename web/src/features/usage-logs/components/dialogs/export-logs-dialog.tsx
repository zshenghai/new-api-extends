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
import { Loader2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'
import dayjs from '@/lib/dayjs'
import { resolveTimeRangePreset } from '@/lib/extend-time-range-presets'
import { handleServerError } from '@/lib/handle-server-error'
import { dateToUnixTimestamp } from '@/lib/time'

import { exportLogs } from '../../api'
import {
  downloadCsv,
  getLogCsvHeader,
  getLogCsvRow,
  toCsvLine,
} from '../../lib/export'
import { buildApiParams } from '../../lib/utils'
import {
  CompactDateTimeRangePicker,
  type LogTimeRangeSelection,
} from '../compact-date-time-range-picker'
import { useAppliedLogSearch } from '../extend-use-applied-log-search'
import { useLogsViewScope } from '../usage-logs-provider'

const DAY_SECONDS = 24 * 60 * 60
const DEFAULT_MAX_RANGE_DAYS = 365

/**
 * Export button for the common logs page. It asks for the time range, then
 * downloads the logs of the current view with the page's other filters as a
 * CSV file. Administrators in the all-users view export every user's logs.
 */
export function ExportLogsDialog() {
  const { t } = useTranslation()
  const searchParams = useAppliedLogSearch()
  const { canManageScope, isAdminView } = useLogsViewScope()
  const { status } = useStatus()
  const [open, setOpen] = useState(false)
  const [range, setRange] = useState<LogTimeRangeSelection>({})
  const [validationTime, setValidationTime] = useState(0)
  const [exportedCount, setExportedCount] = useState<number | null>(null)
  const abortRef = useRef<AbortController | null>(null)

  if (!canManageScope && status?.log_export_enabled === false) return null

  const maxDays = status?.log_max_range_days || DEFAULT_MAX_RANGE_DAYS
  const getRangeError = (
    { start, end }: LogTimeRangeSelection,
    now: number
  ) => {
    if (!start || !end) return null
    if (end < start) return t('End time must be after start time')
    const effectiveEnd = Math.min(dateToUnixTimestamp(end), now)
    if (effectiveEnd - dateToUnixTimestamp(start) > maxDays * DAY_SECONDS) {
      return t('The time range cannot exceed {{days}} days', {
        days: maxDays,
      })
    }
    return null
  }
  const rangeError = getRangeError(range, validationTime)
  const exporting = exportedCount !== null
  const canExport = Boolean(
    range.start && range.end && !rangeError && !exporting
  )

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      setValidationTime(Math.floor(Date.now() / 1000))
      setRange({
        start:
          searchParams.startTime === undefined
            ? undefined
            : new Date(searchParams.startTime),
        end:
          searchParams.endTime === undefined
            ? undefined
            : new Date(searchParams.endTime),
      })
    } else {
      abortRef.current?.abort()
    }
    setOpen(nextOpen)
  }

  const handleExport = async () => {
    const selected = range.preset
      ? { ...resolveTimeRangePreset(range.preset), preset: range.preset }
      : range
    if (!selected.start || !selected.end) return
    const now = Math.floor(Date.now() / 1000)
    if (getRangeError(selected, now)) {
      setValidationTime(now)
      setRange(selected)
      return
    }
    const controller = new AbortController()
    abortRef.current = controller
    const lines = [toCsvLine(getLogCsvHeader(isAdminView, t))]
    setExportedCount(0)
    try {
      const count = await exportLogs(
        {
          ...buildApiParams({
            page: 1,
            pageSize: 1,
            searchParams,
            isAdmin: isAdminView,
          }),
          p: undefined,
          page_size: undefined,
          start_timestamp: dateToUnixTimestamp(selected.start),
          end_timestamp: dateToUnixTimestamp(selected.end),
        },
        isAdminView,
        {
          signal: controller.signal,
          onLog: (log) => {
            lines.push(toCsvLine(getLogCsvRow(log, isAdminView, t)))
            if (lines.length % 500 === 0) setExportedCount(lines.length - 1)
          },
        }
      )
      downloadCsv(
        `usage-logs-${dayjs(selected.start).format('YYYYMMDD')}-${dayjs(selected.end).format('YYYYMMDD')}.csv`,
        lines
      )
      toast.success(t('Exported {{count}} logs', { count }))
      setOpen(false)
    } catch (error) {
      handleServerError(error, t('Failed to export logs'))
    } finally {
      abortRef.current = null
      setExportedCount(null)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={handleOpenChange}
      trigger={
        <Button type='button' variant='outline'>
          {t('Export')}
        </Button>
      }
      title={t('Export logs')}
      description={t(
        'Choose a time range of up to {{days}} days. The other filters on this page also apply.',
        { days: maxDays }
      )}
      contentClassName='sm:max-w-md'
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            onClick={() => handleOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='button'
            onClick={handleExport}
            disabled={!canExport}
            aria-busy={exporting}
          >
            {exporting && <Loader2 className='animate-spin' />}
            {t('Export')}
          </Button>
        </>
      }
    >
      <div className='space-y-2'>
        <CompactDateTimeRangePicker
          start={range.start}
          end={range.end}
          preset={range.preset}
          onChange={(selection) => {
            setValidationTime(Math.floor(Date.now() / 1000))
            setRange(selection)
          }}
        />
        {rangeError && (
          <p role='alert' className='text-destructive text-sm'>
            {rangeError}
          </p>
        )}
        {exporting && (
          <p aria-live='polite' className='text-muted-foreground text-sm'>
            {t('Exported {{count}} logs', { count: exportedCount })}
          </p>
        )}
      </div>
    </Dialog>
  )
}
