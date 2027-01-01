import { useMutation, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTableRowActionMenu,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { ReportTable } from '@/components/extend-report-table'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { useIsSidebarModuleVisible } from '@/hooks/use-sidebar-config'
import { toIntlLocale } from '@/i18n/languages'
import { formatLocalCurrencyAmount } from '@/lib/currency'
import { formatNumber } from '@/lib/format'

import {
  reportRows,
  logSearch,
  rowFilter,
  type Filter,
  type CostRow,
  type Dimension,
  type Report,
} from './api'
import { exportCosts } from './export'

type Page = { page: number; pageSize: 20 | 50 | 100 }
export function Results(
  props: Page & {
    canExport: boolean
    owner: number
    job: Report
    dimension: Dimension
    daily: boolean
    onPage: (next: Page) => void
    onRun: (filter: Filter, dimension: Dimension) => void
  }
) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const canReadLogs = useIsSidebarModuleVisible('/usage-logs/common')
  const { job, dimension, daily, page, pageSize } = props
  const query = useQuery({
    queryKey: [
      'cost-reports',
      props.owner,
      job.id,
      dimension,
      daily,
      page,
      pageSize,
    ],
    queryFn: ({ signal }) =>
      reportRows(job.id, dimension, daily, page, pageSize, signal),
    gcTime: 0,
    retry: false,
  })
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  const download = useMutation({
    mutationFn: (byToken: boolean) => {
      request.current = new AbortController()
      return exportCosts(job, byToken, request.current.signal, t)
    },
  })
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  if (query.isPending) return <LoadingState />
  const { summary, total, items } = query.data
  const labels = {
    channel: t('Channel'),
    user: t('Customer'),
    model: t('Billing model'),
  }
  const amounts = {
    actual: t('Actual spend'),
    cost: t('Estimated purchase cost'),
    profit: t('Estimated gross profit'),
    margin: t('Gross margin'),
  }
  function money(value: string) {
    return formatLocalCurrencyAmount(Number(value), {
      showSymbol: false,
      abbreviate: false,
      digitsSmall: 8,
      digitsLarge: 6,
      locale,
    })
  }
  const metrics = (Object.keys(amounts) as (keyof typeof amounts)[]).map(
    (id) => ({
      id,
      header: amounts[id],
      cell: (row: CostRow) => {
        if (id !== 'margin') return money(row[id])
        return row.margin ? `${formatNumber(Number(row.margin), locale)}%` : '—'
      },
    })
  )
  function subject(row: CostRow) {
    if (dimension === 'channel' && row.channel_id > 0) {
      return `${row.channel_name} · #${row.channel_id}`
    }
    if (dimension === 'user' && row.user_id > 0) {
      return `${row.username} · #${row.user_id}`
    }
    if (dimension === 'model') return row.model
    return ''
  }
  const columns: StaticDataTableColumn<CostRow>[] = []
  if (daily) {
    columns.push({ id: 'date', header: t('Date'), cell: (row) => row.date })
  }
  columns.push(
    {
      id: 'name',
      header: labels[dimension],
      cell: (row) =>
        subject(row) ? (
          <Button
            variant='link'
            className='h-auto max-w-72 px-0 text-start break-all whitespace-normal'
            onClick={() =>
              props.onRun(
                rowFilter(job.filter, row, dimension),
                dimension === 'model' ? 'channel' : 'model'
              )
            }
          >
            {subject(row)}
          </Button>
        ) : (
          t('Unassigned')
        ),
    },
    {
      id: 'count',
      header: t('Call count'),
      cell: (row) => formatNumber(row.count, locale),
    },
    {
      id: 'list',
      header: t('List amount at current prices'),
      cell: (row) => money(row.list),
    },
    ...metrics
  )
  if (canReadLogs) {
    columns.push({
      id: 'actions',
      header: t('Actions'),
      cell: (row) =>
        subject(row) && (
          <DataTableRowActionMenu ariaLabel={t('Open menu')}>
            <DropdownMenuItem
              render={
                <Link
                  to='/usage-logs/$section'
                  params={{ section: 'common' }}
                  search={logSearch(rowFilter(job.filter, row, dimension))}
                />
              }
            >
              {t('View usage logs')}
            </DropdownMenuItem>
          </DataTableRowActionMenu>
        ),
    })
  }
  return (
    <>
      <div className='max-h-[36%] shrink-0 space-y-2 overflow-auto text-sm'>
        <dl className='grid grid-cols-2 gap-2 lg:grid-cols-4'>
          {metrics.map((m) => (
            <div key={m.id} className='bg-muted/40 rounded-lg border p-2'>
              <dt className='text-muted-foreground text-xs'>
                {m.header} {m.id !== 'margin' && `(${job.unit})`}
              </dt>
              <dd className='font-semibold break-all tabular-nums'>
                {m.cell(summary)}
              </dd>
            </div>
          ))}
        </dl>
        <div className='flex flex-wrap items-center gap-2'>
          {props.canExport && !summary.incomplete && (
            <Button
              size='sm'
              variant='outline'
              disabled={download.isPending || !total}
              onClick={() => download.mutate(false)}
            >
              {t('Export CSV')}
            </Button>
          )}
          {props.canExport && !summary.incomplete && job.filter.user_id > 0 && (
            <Button
              size='sm'
              variant='outline'
              disabled={download.isPending || !total}
              onClick={() => download.mutate(true)}
            >
              {t('Export CSV by token')}
            </Button>
          )}
          <span className='text-muted-foreground text-xs'>
            {job.unit} · UTC+8
          </span>
          {canReadLogs && (
            <span className='text-muted-foreground text-xs'>
              {t(
                'Recorded model or date may differ from the billing model or submission date.'
              )}
            </span>
          )}
        </div>
        {!!summary.incomplete && (
          <p role='alert' className='text-destructive'>
            {t(
              'Missing or inconsistent charges for {{records}} tasks. Totals are partial. Export disabled.',
              { records: summary.incomplete }
            )}
          </p>
        )}
        {summary.fallback > 0 && (
          <p role='alert'>
            {t(
              'List prices missing for {{records}} records. Using actual spend may underestimate costs.',
              { records: summary.fallback }
            )}
          </p>
        )}
        {summary.warnings > 0 && (
          <p role='alert'>
            {t('Check attribution for {{records}} records.', {
              records: summary.warnings,
            })}
          </p>
        )}
      </div>
      <ReportTable
        title={t('Cost Reports')}
        items={items}
        total={total}
        columns={columns}
        page={page}
        pageSize={pageSize}
        onPage={props.onPage}
      />
    </>
  )
}
