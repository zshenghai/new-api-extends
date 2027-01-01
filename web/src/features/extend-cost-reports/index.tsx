import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Navigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ForbiddenError } from '@/features/errors/forbidden'
import { hasPermission } from '@/lib/admin-permissions'
import { beijingDay } from '@/lib/extend-time-range-presets'
import { formatDateStr } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  getReport,
  createReport,
  dayRange,
  type Report,
  type Dimension,
  type Filter,
} from './api'
import { CostFilters } from './filters'
import { Results } from './results'

const route = getRouteApi('/_authenticated/cost-reports')

export function CostReports() {
  const user = useAuthStore((s) => s.auth.user)
  const search = route.useSearch()
  if (
    !user ||
    user.role < ROLE.ADMIN ||
    !hasPermission(user, 'cost_reports', 'read')
  ) {
    return <ForbiddenError />
  }
  return (
    <ReportView
      canExport={hasPermission(user, 'cost_reports', 'export')}
      key={`${user.id}:${search.job}`}
      owner={user.id}
    />
  )
}

function ReportView({
  owner,
  canExport,
}: {
  owner: number
  canExport: boolean
}) {
  const { t } = useTranslation()
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const client = useQueryClient()
  const dimension = search.dimension ?? 'channel'
  const key = ['cost-reports', owner, 'job']
  const info = useQuery({
    queryKey: [...key, search.job ?? 'latest'],
    queryFn: ({ signal }) =>
      getReport<Report | null>(search.job ?? 'latest', undefined, signal),
    refetchInterval: (query) =>
      query.state.data?.status === 'running' ? 2000 : false,
    gcTime: 0,
    retry: false,
  })
  const [draft, setDraft] = useState<Filter>()
  const [defaults] = useState(() => {
    const today = formatDateStr(beijingDay(Date.now()))
    return {
      ...dayRange(today, today),
      model: '',
      user_id: 0,
      channel_id: 0,
      token_id: 0,
    }
  })
  const job = info.data
  const filter = draft ?? job?.filter ?? defaults
  const create = useMutation({
    mutationFn: ({
      filter,
      retry,
    }: {
      filter: Filter
      dimension: Dimension
      retry?: string
    }) => createReport(filter, retry),
    onSuccess: (created, args) => {
      client.setQueryData([...key, created.id], created)
      void navigate({
        search: {
          ...search,
          job: created.id,
          dimension: args.dimension,
          page: 1,
        },
      })
    },
  })
  if (!search.job && job) {
    return (
      <Navigate
        to='/cost-reports'
        replace
        search={{ ...search, job: job.id }}
      />
    )
  }
  const run = (filter: Filter, dimension: Dimension) =>
    create.mutate({ filter, dimension })
  const update = (patch: typeof search) =>
    void navigate({ search: { ...search, page: 1, ...patch } })
  return (
    <SectionPageLayout fixedContent stackActionsOnMobile>
      <SectionPageLayout.Title>{t('Cost Reports')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Tabs
          value={dimension}
          onValueChange={(value) => update({ dimension: value as Dimension })}
        >
          <TabsList className='flex-wrap group-data-horizontal/tabs:h-auto'>
            <TabsTrigger value='channel'>{t('By channel')}</TabsTrigger>
            <TabsTrigger value='user'>{t('By customer')}</TabsTrigger>
            <TabsTrigger value='model'>{t('By model')}</TabsTrigger>
          </TabsList>
        </Tabs>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-3'>
          <div className='max-h-[42%] shrink-0 space-y-3 overflow-auto'>
            <CostFilters
              owner={owner}
              jobId={job?.status === 'done' ? job.id : undefined}
              value={filter}
              onChange={setDraft}
              busy={create.isPending || info.isPending}
              onRun={() => run(filter, dimension)}
            />
            <div className='flex flex-wrap items-center gap-2'>
              <Tabs
                value={search.daily ? 'daily' : 'summary'}
                onValueChange={(v) => update({ daily: v === 'daily' })}
              >
                <TabsList>
                  <TabsTrigger value='summary'>{t('Summary')}</TabsTrigger>
                  <TabsTrigger value='daily'>{t('By date')}</TabsTrigger>
                </TabsList>
              </Tabs>
              {draft && job && (
                <Button variant='outline' onClick={() => setDraft(undefined)}>
                  {t('Reset')}
                </Button>
              )}
              {job && !draft && (
                <span className='text-muted-foreground text-xs'>
                  {t('Cutoff')} ·{' '}
                  {new Date((job.cutoff + 28800) * 1000)
                    .toISOString()
                    .slice(0, 19)
                    .replace('T', ' ')}{' '}
                  (UTC+8)
                </span>
              )}
            </div>
          </div>
          {create.isPending || info.isPending ? <LoadingState /> : null}
          {info.isError && !draft && (
            <ErrorState onRetry={() => void info.refetch()} />
          )}
          {!info.isError && !draft && job && !create.isPending && (
            <>
              {job.status === 'failed' && (
                <ErrorState
                  description={t('Cost report unavailable')}
                  onRetry={() =>
                    create.mutate({ filter, dimension, retry: job.id })
                  }
                />
              )}
              {job.status === 'running' && (
                <p role='status'>
                  {t('Running')} · {t('Completed segments')} {job.segments}
                </p>
              )}
              {job.status === 'done' && (
                <Results
                  canExport={canExport}
                  owner={owner}
                  job={job}
                  dimension={dimension}
                  daily={search.daily ?? false}
                  page={search.page ?? 1}
                  pageSize={search.pageSize ?? 20}
                  onRun={run}
                  onPage={update}
                />
              )}
            </>
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
