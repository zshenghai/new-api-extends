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
import { Download } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DatePicker } from '@/components/date-picker'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { getDefaultDays } from '@/features/dashboard/lib'
import { exportUsage } from '@/features/dashboard/lib/extend-usage-export'
import type { DashboardFilters } from '@/features/dashboard/types'
import { useStatus } from '@/hooks/use-status'
import { resolveTimeRangePreset } from '@/lib/extend-time-range-presets'
import { formatDateStr } from '@/lib/format'
import { getServerErrorMessage } from '@/lib/server-error-message'
import { computeTimeRange } from '@/lib/time'

// The calendar uses local Date objects for Beijing day labels.
function beijingDay(ms: number) {
  const date = new Date(ms + 8 * 3600000)
  return new Date(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate())
}

export function UsageExportDialog({ filters }: { filters: DashboardFilters }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const [open, setOpen] = useState(false)
  const [range, setRange] = useState<{ start?: Date; end?: Date }>({})
  const [today, setToday] = useState(() => beijingDay(Date.now()))
  const [dimension, setDimension] = useState('date')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  if (status?.log_export_enabled !== true) return null
  const start = range.start ? formatDateStr(range.start) : ''
  const end = range.end ? formatDateStr(range.end) : ''
  const days = status.log_max_range_days || 365
  let invalid = ''
  if (!start || !end || start > end) invalid = t('Invalid date range')
  else if (Date.parse(end) - Date.parse(start) >= days * 86400000) {
    invalid = t('The time range cannot exceed {{days}} days', { days })
  }
  function changeOpen(next: boolean) {
    request.current?.abort()
    request.current = null
    setBusy(false)
    setOpen(next)
    if (!next) return
    const now = Date.now()
    const selected = computeTimeRange(
      getDefaultDays(filters.time_granularity),
      filters.start_timestamp,
      filters.end_timestamp
    )
    setToday(beijingDay(now))
    setRange({
      start: beijingDay(selected.start_timestamp * 1000),
      end: beijingDay(Math.min(now, selected.end_timestamp * 1000)),
    })
    setDimension('date')
    setError('')
  }
  async function download() {
    if (request.current || invalid) return
    const controller = new AbortController()
    request.current = controller
    setBusy(true)
    try {
      const saved = await exportUsage(
        start,
        end,
        dimension,
        controller.signal,
        t
      )
      if (controller.signal.aborted) return
      if (saved) setOpen(false)
      else setError(t('No data'))
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(getServerErrorMessage(err, t('Failed to export logs')))
      }
    } finally {
      if (!controller.signal.aborted) {
        request.current = null
        setBusy(false)
      }
    }
  }
  const options = [
    ['date', t('By date')],
    ['date_model', t('Date + model')],
    ['date_token', t('Date + token')],
    ['date_token_model', t('Date + token + model')],
  ]
  const presets = [
    ['this-month', t('Current month')],
    ['last-month', t('Last month')],
    ['log-7d', t('Last 7 days')],
    ['log-30d', t('Last 30 days')],
  ] as const
  const message = invalid || error

  return (
    <Dialog
      open={open}
      onOpenChange={changeOpen}
      title={t('Export usage')}
      trigger={
        <Button variant='outline' size='sm'>
          <Download aria-hidden='true' data-icon='inline-start' />
          {t('Export usage')}
        </Button>
      }
      contentClassName='sm:max-w-[440px]'
      footerClassName='flex-row justify-end sm:py-4'
      footer={
        <>
          <Button variant='outline' onClick={() => changeOpen(false)}>
            {t('Cancel')}
          </Button>
          <Button disabled={busy || !!invalid} onClick={download}>
            {t('Confirm export')}
          </Button>
        </>
      }
    >
      <fieldset disabled={busy} className='grid min-w-0 gap-5'>
        <div className='grid gap-2'>
          <span className='text-sm font-medium'>{t('Date Range')}</span>
          <div className='grid grid-cols-[1fr_auto_1fr] items-center gap-2 [&_button]:w-full [&_button]:px-2'>
            <label>
              <span className='sr-only'>{t('Start date')}</span>
              <DatePicker
                maxDate={today}
                selected={range.start}
                onSelect={(date) => {
                  setError('')
                  setRange({
                    start: date,
                    end: range.end,
                  })
                }}
              />
            </label>
            <span aria-hidden='true' className='text-muted-foreground'>
              –
            </span>
            <label>
              <span className='sr-only'>{t('End date')}</span>
              <DatePicker
                maxDate={today}
                selected={range.end}
                onSelect={(date) => {
                  setError('')
                  setRange({
                    start: range.start,
                    end: date,
                  })
                }}
              />
            </label>
          </div>
          <div className='grid grid-cols-4 gap-1.5'>
            {presets.map(([value, label]) => (
              <Button
                size='sm'
                className='h-auto min-h-7 px-1 text-xs whitespace-normal'
                key={value}
                variant='outline'
                onClick={() => {
                  setError('')
                  const dates = resolveTimeRangePreset(value, today)
                  setRange({
                    start: dates.start,
                    end: dates.end > today ? today : dates.end,
                  })
                }}
              >
                {label}
              </Button>
            ))}
          </div>
        </div>
        <div className='grid gap-2'>
          <span id='usage-dimension' className='text-sm font-medium'>
            {t('Group by')}
          </span>
          <RadioGroup
            aria-labelledby='usage-dimension'
            value={dimension}
            onValueChange={(value) => {
              if (typeof value === 'string') {
                setDimension(value)
                setError('')
              }
            }}
            className='gap-0'
          >
            {options.map(([value, label]) => (
              <Label
                key={value}
                className='flex min-h-8 cursor-pointer items-center gap-2 font-normal'
              >
                <RadioGroupItem value={value} />
                {label}
              </Label>
            ))}
          </RadioGroup>
          {message && (
            <span role='alert' className='text-destructive text-sm'>
              {message}
            </span>
          )}
        </div>
      </fieldset>
    </Dialog>
  )
}
