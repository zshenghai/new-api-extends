import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DatePicker } from '@/components/date-picker'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { useStatus } from '@/hooks/use-status'
import {
  beijingDay,
  LOG_TIME_RANGE_PRESETS,
  resolveTimeRangePreset,
  type LogTimeRangePreset,
} from '@/lib/extend-time-range-presets'
import { formatDateStr } from '@/lib/format'

import { dayRange, getReport, type Filter, type Options } from './api'

export function CostFilters(props: {
  owner: number
  jobId?: string
  value: Filter
  onChange: (filter: Filter) => void
  onRun: () => void
  busy: boolean
}) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const filter = props.value
  const options = useQuery({
    queryKey: [
      'cost-reports',
      props.owner,
      'options',
      props.jobId,
      filter.user_id,
    ],
    queryFn: ({ signal }) =>
      getReport<Options>(
        'options',
        { job_id: props.jobId, user_id: filter.user_id },
        signal
      ),
    gcTime: 0,
  })
  const [today] = useState(() => beijingDay(Date.now()))
  const start = filter.start ? beijingDay(filter.start * 1000) : undefined
  const end = filter.end ? beijingDay(filter.end * 1000) : undefined
  const days = status?.log_max_range_days || 365
  let invalid = ''
  if (!start || !end || start > end || end > today) {
    invalid = t('Invalid date range')
  } else if (filter.end - filter.start >= days * 86400) {
    invalid = t('The time range cannot exceed {{days}} days', { days })
  }
  const update = (patch: Partial<Filter>) =>
    props.onChange({ ...filter, ...patch })
  function dates(from?: Date, to?: Date) {
    update(
      dayRange(from ? formatDateStr(from) : '', to ? formatDateStr(to) : '')
    )
  }
  const selectors = [
    { kind: 'channels', field: 'channel_id', label: t('Channel') },
    { kind: 'users', field: 'user_id', label: t('Customer') },
    { kind: 'models', field: 'model', label: t('Billing model') },
    { kind: 'tokens', field: 'token_id', label: t('Token name') },
  ] as const
  return (
    <fieldset
      disabled={props.busy}
      className='flex min-w-0 flex-wrap items-center gap-2'
    >
      <span className='text-muted-foreground text-xs'>UTC+8</span>
      <label>
        <span className='sr-only'>{t('Start date')}</span>
        <DatePicker
          selected={start}
          onSelect={(d) => dates(d, end)}
          maxDate={today}
        />
      </label>
      <label>
        <span className='sr-only'>{t('End date')}</span>
        <DatePicker
          selected={end}
          onSelect={(d) => dates(start, d)}
          maxDate={today}
        />
      </label>
      <NativeSelect
        aria-label={t('Date Range')}
        value=''
        onChange={(e) => {
          const range = resolveTimeRangePreset(
            e.target.value as LogTimeRangePreset,
            today
          )
          dates(range.start, range.end > today ? today : range.end)
        }}
      >
        <NativeSelectOption value='' disabled>
          {t('Date Range')}
        </NativeSelectOption>
        {LOG_TIME_RANGE_PRESETS.map((p) => (
          <NativeSelectOption key={p.value} value={p.value}>
            {t(p.label)}
          </NativeSelectOption>
        ))}
      </NativeSelect>
      {selectors.map(({ kind, field, label }) => {
        if (kind === 'tokens' && !filter.user_id) return null
        const list = options.data?.[kind] ?? []
        return (
          <Combobox
            key={kind === 'tokens' ? `token-${filter.user_id}` : field}
            aria-label={label}
            placeholder={label}
            className='min-w-36 flex-1 sm:max-w-56'
            options={[
              { value: '', label: `${label} · ${t('All')}` },
              ...(kind === 'tokens'
                ? [{ value: '-1', label: t('Unassigned') }]
                : []),
              ...list.map((item) =>
                kind === 'models'
                  ? { value: item.name, label: item.name }
                  : {
                      value: String(item.id),
                      label: `${item.name} · #${item.id}`,
                    }
              ),
            ]}
            value={String(filter[field] || '')}
            onValueChange={(v) => {
              if (field === 'user_id' && filter.user_id !== Number(v)) {
                update({ user_id: Number(v), token_id: 0 })
                return
              }
              update({ [field]: field === 'model' ? (v ?? '') : Number(v) })
            }}
          />
        )
      })}
      <Button disabled={Boolean(invalid) || props.busy} onClick={props.onRun}>
        {t('Search')}
      </Button>
      {invalid && (
        <p role='alert' className='text-destructive text-sm'>
          {invalid}
        </p>
      )}
      {options.isError && (
        <Button variant='outline' onClick={() => void options.refetch()}>
          {t('Retry')}
        </Button>
      )}
    </fieldset>
  )
}
