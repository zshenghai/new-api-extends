import { useQuery } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePagination, StaticDataTable } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { toIntlLocale } from '@/i18n/languages'

import { getSaleHistory, type SaleRow } from './extend-api'
import { formatSaleRatio, formatSaleTime } from './extend-format'

export function SaleHistory(props: { user: number; model: string }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 10 })
  const history = useQuery({
    queryKey: [
      'sale-discounts',
      'history',
      props.user,
      props.model,
      pagination,
    ],
    queryFn: () =>
      getSaleHistory(
        props.user,
        props.model,
        pagination.pageIndex,
        pagination.pageSize
      ),
    refetchInterval: 5000,
  })
  const rows = history.data?.page.items ?? []
  const table = useReactTable({
    data: rows,
    columns: [],
    getCoreRowModel: getCoreRowModel(),
    state: { pagination },
    onPaginationChange: setPagination,
    manualPagination: true,
    rowCount: history.data?.page.total ?? 0,
  })
  if (history.isError) {
    return <ErrorState onRetry={() => void history.refetch()} />
  }
  if (history.isPending) return <LoadingState />

  function sourceLabel(row: SaleRow): string {
    if (row.boundary === 'opening') return t('Opening price')
    if (row.boundary === 'end') return t('Expired')
    switch (row.source_kind) {
      case 'user_rule':
        return t('Customer special price')
      case 'group_rule':
        return t('Sales discount')
      case 'membership':
        return t('Group change')
      case 'policy':
        return t('Sales pricing policy')
      default:
        return '—'
    }
  }

  return (
    <div className='space-y-2'>
      <p className='text-muted-foreground text-xs'>
        {t('History processed through')}:{' '}
        {formatSaleTime(history.data.processed_through, locale)} (UTC+8)
      </p>
      <StaticDataTable
        data={rows}
        emptyContent={t('No history data available')}
        getRowKey={(row) => String(row.id)}
        columns={[
          {
            id: 'model',
            header: t('Model'),
            cell: (row) => row.origin_model_name,
          },
          {
            id: 'at',
            header: t('Effective time'),
            cell: (row) => formatSaleTime(row.effective_at, locale),
          },
          {
            id: 'ratio',
            header: t('Ratio'),
            cell: (row) =>
              `${formatSaleRatio(row.old_ratio_scaled)} → ${formatSaleRatio(row.ratio_scaled)}`,
          },
          {
            id: 'source',
            header: t('Source'),
            cell: (row) => `${sourceLabel(row)} #${row.source_id}`,
          },
          {
            id: 'versions',
            header: t('Version'),
            cell: (row) => `${row.matched_rule_id ?? '—'} / ${row.policy_id}`,
          },
          {
            id: 'operator',
            header: t('Operator'),
            cell: (row) => row.operator_id ?? t('System'),
          },
          {
            id: 'recorded',
            header: t('Record time'),
            cell: (row) => formatSaleTime(row.created_at, locale),
          },
        ]}
      />
      <DataTablePagination table={table} compact />
    </div>
  )
}
