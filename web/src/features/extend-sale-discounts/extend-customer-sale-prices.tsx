import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  StaticDataTable,
  useDataTable,
} from '@/components/data-table'
import {
  sideDrawerContentClassName,
  sideDrawerHeaderClassName,
  sideDrawerFormClassName,
} from '@/components/drawer-layout'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import type { User } from '@/features/users/types'

import { getCustomerSaleModels, type CustomerSaleModel } from './extend-api'
import { formatSaleRatio } from './extend-format'
import { SaleDiscountPanel } from './extend-sale-discount-panel'

export function CustomerSalePrices(props: { userId: number }) {
  const { t } = useTranslation()
  const [selection, setSelection] = useState<string>()
  const [editing, setEditing] = useState(false)
  const backButton = useRef<HTMLButtonElement>(null)
  const returnTo = useRef<HTMLButtonElement>(null)
  const [returnModel, setReturnModel] = useState<string>()
  useEffect(() => {
    if (selection !== undefined) {
      backButton.current?.focus()
    } else {
      returnTo.current?.focus()
    }
  }, [selection])
  const prices = useQuery({
    queryKey: ['sale-discounts', 'customer-models', props.userId],
    queryFn: () => getCustomerSaleModels(props.userId),
    refetchInterval: 10000,
  })

  const [search, setSearch] = useState('')
  const [specialOnly, setSpecialOnly] = useState(false)
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 20 })
  const query = search.trim().toLowerCase()
  const models = (prices.data?.models ?? []).filter(
    (row) =>
      (!specialOnly || row.has_customer_price) &&
      row.model.toLowerCase().includes(query)
  )
  const { pageIndex, pageSize } = pagination
  const { table } = useDataTable({
    data: models,
    columns: [],
    pagination,
    onPaginationChange: setPagination,
    autoResetPageIndex: false,
    columnVisibilityStorageKey: false,
    columnSizingStorageKey: false,
    ensurePageInRange: (count) => {
      if (prices.isSuccess && pageIndex > Math.max(0, count - 1)) {
        setPagination({ pageIndex: Math.max(0, count - 1), pageSize })
      }
    },
  })

  function multiplier(row: CustomerSaleModel) {
    if (!row.available) return t('Unavailable')
    if (!row.has_base_price) return t('Not configured')
    if (!row.legacy_routes) return formatSaleRatio(row.ratio_scaled)
    return [...new Set(row.legacy_routes.map((route) => route.ratio))].join(
      ' / '
    )
  }

  if (selection !== undefined) {
    const row = prices.data?.models.find((item) => item.model === selection)
    return (
      <>
        <header className='space-y-2 px-4 pb-2'>
          <div className='flex flex-wrap gap-2'>
            <Button
              ref={backButton}
              variant='outline'
              onClick={() => {
                setReturnModel(selection)
                setSelection(undefined)
                setEditing(false)
              }}
            >
              {t('Back')}
            </Button>
            {selection && !editing && (
              <Button variant='outline' onClick={() => setEditing(true)}>
                {t('Edit special price')}
              </Button>
            )}
          </div>
          {row && (
            <>
              <h3 className='font-medium break-all'>{row.model}</h3>
              <p className='text-sm'>
                {t('Effective multiplier')}: {multiplier(row)}
              </p>
              {row.has_base_price &&
                row.legacy_routes?.map((route) => (
                  <p
                    key={route.group}
                    className='text-muted-foreground text-sm'
                  >
                    {route.group}: {String(route.ratio)}
                  </p>
                ))}
            </>
          )}
        </header>
        <SaleDiscountPanel
          key={selection}
          modelName={selection || undefined}
          userId={props.userId}
          readOnly={Boolean(selection) && !editing}
          hideEffectiveMultiplier={row != null && !row.has_base_price}
        />
      </>
    )
  }

  return (
    <div className={sideDrawerFormClassName('gap-3 overflow-hidden')}>
      <div className='flex shrink-0 flex-wrap items-center justify-between gap-2'>
        <p className='text-muted-foreground text-sm'>
          {prices.data?.enabled === false
            ? t('Legacy prices apply. Multipliers may differ by route.')
            : t('Current model multipliers')}
        </p>
        <Button
          ref={returnModel === '' ? returnTo : undefined}
          variant='outline'
          onClick={() => setSelection('')}
        >
          {t('Add special price')}
        </Button>
      </div>
      <div className='flex shrink-0 flex-wrap items-center gap-2'>
        <Input
          type='search'
          className='min-w-32 flex-1'
          aria-label={t('Search models')}
          placeholder={t('Search model name...')}
          value={search}
          onChange={(event) => {
            setSearch(event.target.value)
            table.setPageIndex(0)
          }}
        />
        <NativeSelect
          aria-label={t('Customer special price')}
          value={specialOnly ? 'special' : 'all'}
          onChange={(event) => {
            setSpecialOnly(event.target.value === 'special')
            table.setPageIndex(0)
          }}
        >
          <NativeSelectOption value='all'>{t('All models')}</NativeSelectOption>
          <NativeSelectOption value='special'>
            {t('With customer special prices')}
          </NativeSelectOption>
        </NativeSelect>
      </div>
      {prices.isPending && <LoadingState />}
      {prices.isError && <ErrorState onRetry={() => void prices.refetch()} />}
      {prices.isSuccess && (
        <StaticDataTable
          key={JSON.stringify([query, specialOnly, pageIndex, pageSize])}
          className='min-h-0 flex-1 overflow-auto overscroll-contain'
          containerProps={{
            role: 'region',
            'aria-label': t('Current model multipliers'),
            tabIndex: 0,
          }}
          tableProps={{ withContainer: false }}
          data={table.getRowModel().rows.map((row) => row.original)}
          getRowKey={(row) => row.model}
          emptyContent={t('No models available')}
          columns={[
            {
              id: 'model',
              header: t('Model'),
              cell: (row) => (
                <Button
                  ref={returnModel === row.model ? returnTo : undefined}
                  variant='link'
                  className='h-auto px-0 text-start break-all whitespace-normal'
                  onClick={() => setSelection(row.model)}
                >
                  {row.model}
                </Button>
              ),
            },
            { id: 'ratio', header: t('Current multiplier'), cell: multiplier },
          ]}
        />
      )}
      {prices.isSuccess && (
        <div className='flex shrink-0 items-center gap-3'>
          <NativeSelect
            aria-label={t('Rows per page')}
            value={pageSize}
            onChange={(event) =>
              setPagination({
                pageIndex: 0,
                pageSize: Number(event.target.value),
              })
            }
          >
            {[20, 50, 100].map((size) => (
              <NativeSelectOption key={size} value={size}>
                {size}
              </NativeSelectOption>
            ))}
          </NativeSelect>
          <DataTablePagination table={table} compact />
        </div>
      )}
    </div>
  )
}

export function CustomerSaleDrawer({
  open,
  onOpenChange,
  user,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: User
}) {
  const { t } = useTranslation()
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className={sideDrawerContentClassName('sm:max-w-3xl')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>{t('Customer special price')}</SheetTitle>
          <SheetDescription>{user.username}</SheetDescription>
        </SheetHeader>
        {open && <CustomerSalePrices key={user.id} userId={user.id} />}
      </SheetContent>
    </Sheet>
  )
}
