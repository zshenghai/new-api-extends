import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { StaticDataTableColumn } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { ReportTable } from '@/components/extend-report-table'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ForbiddenError } from '@/features/errors/forbidden'
import { formatSaleTime } from '@/features/extend-sale-discounts/extend-format'
import { toIntlLocale } from '@/i18n/languages'
import { hasPermission } from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { ratios, type RatioPage, type RatioRow } from './api'
import { ratioText } from './format'
import { RatioDetails } from './ratio-details'
import { RatioTarget } from './ratio-target'

const route = getRouteApi('/_authenticated/model-ratios')

export function ModelRatios() {
  const user = useAuthStore((s) => s.auth.user)
  const sales = hasPermission(user, 'model_ratios', 'read')
  const purchase = hasPermission(user, 'purchase_ratios', 'read')
  const requested = route.useSearch().view
  const channel = requested ? requested.startsWith('channel') : !sales
  if (!user || (user.role >= ROLE.ADMIN && !(channel ? purchase : sales))) {
    return <ForbiddenError />
  }
  return (
    <RatioList
      both={sales && purchase}
      channel={channel}
      key={`${user.id}:${user.role}:${channel}`}
      owner={user.id}
      self={user.role < ROLE.ADMIN}
      editable={
        user.role >= ROLE.ADMIN &&
        hasPermission(
          user,
          channel ? 'purchase_ratios' : 'model_ratios',
          'write'
        )
      }
    />
  )
}

function RatioList(props: {
  owner: number
  both: boolean
  channel: boolean
  self: boolean
  editable: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const [selected, select] = useState<RatioRow>()
  const view = props.self
    ? 'self'
    : (search.view ?? (props.channel ? 'channel' : 'user'))
  const channel = view === 'channel' || view === 'channels'
  const reverse = view === 'users' || view === 'channels'
  const group = view === 'group'
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 20
  const labels = {
    user: t('By customer'),
    users: t('By model'),
    group: t('By group'),
    channel: t('By channel'),
    channels: t('By model'),
  }
  const targets = {
    user: { kind: 'users', label: t('Customer'), value: search.user_id },
    group: {
      kind: 'groups',
      label: t('Group'),
      value: search.group ?? 'default',
    },
    channel: {
      kind: 'channels',
      label: t('Channel'),
      value: search.channel_id,
    },
    users: {
      kind: 'models',
      label: t('Model'),
      value: search.model_name,
    },
    channels: {
      kind: 'models',
      label: t('Model'),
      value: search.model_name,
    },
  } as const
  const target = view === 'self' ? undefined : targets[view]
  const common = { keyword: search.keyword, p: page, page_size: pageSize }
  const params = props.self
    ? common
    : {
        ...common,
        view,
        user_id: view === 'user' ? search.user_id : undefined,
        group: group ? (search.group ?? 'default') : undefined,
        channel_id: view === 'channel' ? search.channel_id : undefined,
        model_name: reverse ? search.model_name : undefined,
        scope: view === 'channel' ? (search.scope ?? 'current') : undefined,
        filter: view === 'user' ? (search.filter ?? 'all') : undefined,
      }
  const query = useQuery({
    queryKey: ['model-ratios', props.owner, view, params],
    queryFn: () => ratios<RatioPage>(props.self ? '/self' : '', params),
    enabled: props.self || Boolean(target?.value),
    refetchInterval: 30000,
    gcTime: 0,
  })
  const update = (patch: typeof search, replace = false) =>
    void navigate({ search: { ...search, page: 1, ...patch }, replace })
  const changeView = (next: typeof search.view) =>
    void navigate({
      search: {
        view: next,
        pageSize,
        model_name:
          reverse && (next === 'users' || next === 'channels')
            ? search.model_name
            : undefined,
      },
    })
  const preview = !channel && !query.data?.enabled
  const columns: StaticDataTableColumn<RatioRow>[] = []
  if (view === 'users') {
    columns.push(
      {
        id: 'user',
        header: t('Customer'),
        cell: (r) => `${r.username} · #${r.user_id}`,
      },
      { id: 'group', header: t('Group'), cell: (r) => r.group }
    )
  }
  if (view === 'channels') {
    columns.push(
      {
        id: 'channel',
        header: t('Channel'),
        cell: (r) => `${r.channel_name} · #${r.channel_id}`,
      },
      {
        id: 'uniform',
        header: t('Channel multiplier'),
        cell: (r) => ratioText(r.uniform_ratio),
      }
    )
  }
  if (!reverse) {
    columns.push({ id: 'model', header: t('Model'), cell: (r) => r.model_name })
  }
  if (channel) {
    columns.push({
      id: 'model_ratio',
      header: t('Model override'),
      cell: (r) => ratioText(r.model_ratio),
    })
  }
  if (view === 'user' || view === 'users') {
    if (preview) {
      columns.push({
        id: 'current',
        header: t('Current multiplier'),
        cell: (r) => {
          if (r.available === false) return t('Unavailable')
          if (r.has_base_price === false) return t('Not configured')
          return (
            r.legacy_routes?.map((route) => (
              <div key={route.group}>
                {route.group} · {ratioText(route.ratio)}
              </div>
            )) ?? '—'
          )
        },
      })
    }
    columns.push(
      {
        id: 'group_ratio',
        header: t('Group discount'),
        cell: (r) => ratioText(r.group_ratio),
      },
      {
        id: 'user_ratio',
        header: t('Customer special price'),
        cell: (r) => ratioText(r.user_ratio),
      }
    )
  }
  columns.push(
    {
      id: 'ratio',
      header:
        preview && !props.self
          ? t('Sales multiplier preview')
          : t('Effective multiplier'),
      cell: (r) => {
        if (!preview && r.available === false) return t('Unavailable')
        if (!preview && r.has_base_price === false) return t('Not configured')
        return ratioText(preview && props.self ? undefined : r.ratio)
      },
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
    {
      id: 'actions',
      header: t('Actions'),
      cell: (r) => (
        <Button variant='outline' size='sm' onClick={() => select(r)}>
          {props.editable && !props.self ? t('Edit') : t('History')}
        </Button>
      ),
    }
  )
  return (
    <SectionPageLayout fixedContent stackActionsOnMobile>
      <SectionPageLayout.Title>{t('Model Ratios')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        {!props.self && props.both && (
          <Tabs
            value={channel ? 'channels' : 'customers'}
            onValueChange={(v) =>
              changeView(v === 'channels' ? 'channel' : 'user')
            }
          >
            <TabsList>
              <TabsTrigger value='customers'>{t('Customer')}</TabsTrigger>
              <TabsTrigger value='channels'>{t('Channel')}</TabsTrigger>
            </TabsList>
          </Tabs>
        )}
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-3'>
          <div className='flex max-h-[45%] shrink-0 flex-wrap items-center gap-2 overflow-auto'>
            {target && (
              <>
                <Tabs
                  value={view}
                  onValueChange={(v) => changeView(v as typeof search.view)}
                >
                  <TabsList className='max-w-full flex-wrap group-data-horizontal/tabs:h-auto'>
                    {Object.entries(labels)
                      .filter(([id]) => id.startsWith('channel') === channel)
                      .map(([id, label]) => (
                        <TabsTrigger key={id} value={id}>
                          {label}
                        </TabsTrigger>
                      ))}
                  </TabsList>
                </Tabs>
                <RatioTarget
                  key={view}
                  owner={props.owner}
                  {...target}
                  onChange={(item) =>
                    update({
                      user_id: view === 'user' ? item.id : undefined,
                      channel_id: view === 'channel' ? item.id : undefined,
                      group: group ? item.name : undefined,
                      model_name: reverse ? item.name : undefined,
                    })
                  }
                />
              </>
            )}
            <Input
              type='search'
              className='min-w-36 flex-1 sm:max-w-xs'
              aria-label={t('Search')}
              placeholder={t('Search...')}
              value={search.keyword ?? ''}
              onChange={(e) => update({ keyword: e.target.value }, true)}
            />
            {view === 'user' && (
              <NativeSelect
                aria-label={t('Customer special price')}
                value={search.filter ?? 'all'}
                onChange={(e) =>
                  update({ filter: e.target.value as typeof search.filter })
                }
              >
                <NativeSelectOption value='all'>
                  {t('All models')}
                </NativeSelectOption>
                <NativeSelectOption value='set'>
                  {t('With customer special prices')}
                </NativeSelectOption>
                <NativeSelectOption value='unset'>
                  {t('Without customer special prices')}
                </NativeSelectOption>
              </NativeSelect>
            )}
            {view === 'channel' && (
              <NativeSelect
                aria-label={t('Models')}
                value={search.scope ?? 'current'}
                onChange={(e) =>
                  update({ scope: e.target.value as typeof search.scope })
                }
              >
                <NativeSelectOption value='current'>
                  {t('Current models')}
                </NativeSelectOption>
                <NativeSelectOption value='history'>
                  {t('Previously used models')}
                </NativeSelectOption>
                <NativeSelectOption value='all'>
                  {t('All models')}
                </NativeSelectOption>
              </NativeSelect>
            )}
            {view === 'channel' && query.isSuccess && (
              <Button
                variant='outline'
                onClick={() =>
                  select({
                    channel_id: search.channel_id,
                    model_name: '',
                    ratio: query.data.uniform_ratio ?? 1,
                    uniform_ratio: query.data.uniform_ratio ?? 1,
                  })
                }
              >
                {t('Channel multiplier')} ·{' '}
                {ratioText(query.data.uniform_ratio ?? 1)}
              </Button>
            )}
            {view === 'user' && query.isSuccess && props.editable && (
              <Button
                onClick={() =>
                  select({ user_id: search.user_id, model_name: '' })
                }
              >
                {t('Add special price')}
              </Button>
            )}
          </div>
          {target && !target.value && (
            <p className='text-muted-foreground text-sm'>
              {t('Select a {{target}} to view multipliers.', {
                target: target.label,
              })}
            </p>
          )}
          {query.isLoading && <LoadingState />}
          {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
          {query.isSuccess && (
            <>
              {preview && (
                <p className='text-muted-foreground text-sm'>
                  {props.self
                    ? t('Legacy prices apply. Multipliers may differ by route.')
                    : t('Preview only · legacy prices still apply')}
                </p>
              )}
              <ReportTable
                title={t('Model Ratios')}
                items={query.data.items}
                total={query.data.total}
                columns={columns}
                page={page}
                pageSize={pageSize}
                onPage={(next) => update(next)}
              />
            </>
          )}
        </div>
        {selected && (
          <RatioDetails
            row={selected}
            owner={props.owner}
            self={props.self}
            editable={props.editable}
            group={group ? (search.group ?? 'default') : undefined}
            onClose={() => select(undefined)}
          />
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
