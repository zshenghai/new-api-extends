import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import {
  sideDrawerContentClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
} from '@/components/ui/sheet'
import { formatSaleTime } from '@/features/extend-sale-discounts/extend-format'
import { SaleDiscountPanel } from '@/features/extend-sale-discounts/extend-sale-discount-panel'
import { toIntlLocale } from '@/i18n/languages'

import { ratios, type RatioRow } from './api'
import { ChannelEditor } from './channel-editor'
import { ratioText } from './format'

export function RatioDetails(props: {
  owner: number
  row: RatioRow
  group?: string
  editable: boolean
  self: boolean
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const row = props.row
  const history = useQuery({
    queryKey: ['model-ratios', props.owner, 'self', 'history', row.model_name],
    queryFn: () =>
      ratios<RatioRow[]>('/self/history', { model_name: row.model_name }),
    enabled: props.self,
    gcTime: 0,
  })
  let subject = props.group
  if (row.channel_id) {
    subject = [row.channel_name, `#${row.channel_id}`]
      .filter(Boolean)
      .join(' · ')
  }
  if (row.user_id) {
    subject = [row.username, `#${row.user_id}`].filter(Boolean).join(' · ')
  }
  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
    >
      <SheetContent className={sideDrawerContentClassName('sm:max-w-3xl')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle className='break-all'>
            {row.model_name ||
              (row.channel_id
                ? t('Channel multiplier')
                : t('Add special price'))}
          </SheetTitle>
          <SheetDescription className='break-all'>
            {subject || t('Effective sales price history')}
          </SheetDescription>
        </SheetHeader>
        {props.self && (
          <div className={sideDrawerFormClassName()}>
            {history.isPending && <LoadingState />}
            {history.isError && (
              <ErrorState onRetry={() => void history.refetch()} />
            )}
            {history.isSuccess && (
              <StaticDataTable
                data={history.data ?? []}
                emptyContent={t('No results found')}
                columns={[
                  {
                    id: 'ratio',
                    header: t('Effective multiplier'),
                    cell: (r) => ratioText(r.ratio),
                  },
                  {
                    id: 'start',
                    header: `${t('Effective time')} (UTC+8)`,
                    cell: (r) => formatSaleTime(r.effective_at, locale),
                  },
                  {
                    id: 'end',
                    header: `${t('Expiration Time')} (UTC+8)`,
                    cell: (r) => formatSaleTime(r.ends_at, locale),
                  },
                ]}
              />
            )}
          </div>
        )}
        {!props.self && row.channel_id !== undefined && (
          <ChannelEditor
            owner={props.owner}
            target={{ channel_id: row.channel_id, model_name: row.model_name }}
            row={row}
            editable={props.editable}
            onClose={props.onClose}
          />
        )}
        {!props.self && row.channel_id === undefined && (
          <SaleDiscountPanel
            modelName={row.model_name || undefined}
            userId={row.user_id}
            group={props.group}
            readOnly={!props.editable}
          />
        )}
      </SheetContent>
    </Sheet>
  )
}
