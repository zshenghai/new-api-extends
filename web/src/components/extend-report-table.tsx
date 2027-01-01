import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  StaticDataTable,
  type StaticDataTableColumn,
  useDataTable,
} from '@/components/data-table'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'

type Page = { page: number; pageSize: 20 | 50 | 100 }

export function ReportTable<T>(props: {
  title: string
  items: T[] | null
  total: number
  columns: StaticDataTableColumn<T>[]
  page: number
  pageSize: Page['pageSize']
  onPage: (next: Page) => void
}) {
  const { t } = useTranslation()
  const pagination = { pageIndex: props.page - 1, pageSize: props.pageSize }
  const { table } = useDataTable({
    data: props.items ?? [],
    columns: [],
    pagination,
    totalCount: props.total,
    manualPagination: true,
    onPaginationChange: (update) => {
      const next = typeof update === 'function' ? update(pagination) : update
      props.onPage({ page: next.pageIndex + 1, pageSize: props.pageSize })
    },
    columnVisibilityStorageKey: false,
    columnSizingStorageKey: false,
  })
  return (
    <>
      <StaticDataTable
        key={props.page}
        className='min-h-0 flex-1 overflow-auto overscroll-contain'
        containerProps={{
          role: 'region',
          'aria-label': props.title,
          tabIndex: 0,
        }}
        tableProps={{ withContainer: false }}
        columns={props.columns}
        data={props.items ?? []}
        emptyContent={t('No results found')}
      />
      <div className='flex shrink-0 items-center gap-3'>
        <NativeSelect
          aria-label={t('Rows per page')}
          value={props.pageSize}
          onChange={(e) =>
            props.onPage({
              page: 1,
              pageSize: Number(e.target.value) as Page['pageSize'],
            })
          }
        >
          {[20, 50, 100].map((size) => (
            <NativeSelectOption key={size} value={size}>
              {size}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <DataTablePagination compact table={table} />
      </div>
    </>
  )
}
