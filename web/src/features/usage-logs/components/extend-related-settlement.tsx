import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { formatSaleTime } from '@/features/extend-sale-discounts/extend-format'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatLogQuota } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

type Settlement = {
  items: { request: string; at: number; quota: number }[]
  actual: number
}

export function RelatedSettlement(props: {
  user: number
  task: string
  request: string
}) {
  const { t, i18n } = useTranslation()
  const query = useQuery({
    queryKey: [
      'usage-logs',
      'related-settlement',
      props.user,
      props.task,
      props.request,
    ],
    enabled: false,
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      const response = await api.get<{
        success: boolean
        message?: string
        data: Settlement
      }>('/api/log/related-settlement', {
        signal,
        params: {
          user_id: props.user,
          task_id: props.task,
          request_id: props.request,
        },
      })
      return requireServerSuccess(response.data).data
    },
  })
  return (
    <section className='space-y-2 text-sm'>
      <Button
        type='button'
        variant='outline'
        size='sm'
        disabled={query.isFetching}
        onClick={() => void query.refetch()}
      >
        {t('View related settlement')}
      </Button>
      {query.isError ? (
        <p role='alert'>{t('Cost report unavailable')}</p>
      ) : (
        query.data && (
          <div aria-live='polite'>
            {query.data.items.map((row) => (
              <div className='flex justify-between gap-2' key={row.request}>
                <span>
                  {formatSaleTime(row.at, toIntlLocale(i18n.language))}
                </span>
                <span>
                  {row.quota < 0 ? '−' : '+'}
                  {formatLogQuota(Math.abs(row.quota))}
                </span>
              </div>
            ))}
            <strong>
              {t('Related settlement')} · {formatLogQuota(query.data.actual)}
            </strong>
          </div>
        )
      )}
    </section>
  )
}
