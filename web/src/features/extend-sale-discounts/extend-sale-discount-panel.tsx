import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table'
import {
  SideDrawerSection,
  sideDrawerFormClassName,
} from '@/components/drawer-layout'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { getEnabledModels } from '@/features/channels/api'
import { toIntlLocale } from '@/i18n/languages'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { getSalePreview, saveSaleCommand, type SaleCommand } from './extend-api'
import { formatSaleRatio, formatSaleTime, saleTimestamp } from './extend-format'
import { SaleHistory } from './extend-sale-history'

const ruleSchema = z.object({
  ratio: z
    .string()
    .regex(
      /^(0|1)(\.[0-9]{1,12})?$/,
      'Enter a multiplier greater than 0 and at most 1 (up to 12 decimals).'
    )
    .refine(
      (value) => Number(value) > 0 && Number(value) <= 1,
      'Enter a multiplier greater than 0 and at most 1 (up to 12 decimals).'
    ),
  effective: z.string(),
  ends: z.string(),
})

type RuleForm = z.infer<typeof ruleSchema>
type Draft = Omit<SaleCommand, 'operation_id'>

export function SaleDiscountPanel(props: {
  userId?: number
  modelName?: string
  modelOptions?: string[]
  readOnly?: boolean
  hideEffectiveMultiplier?: boolean
}) {
  const { t } = useTranslation()
  const [selectedModel, setModel] = useState('')
  const [selectedGroup, setGroup] = useState('vip')
  const model = props.modelName ?? selectedModel
  const scope = props.userId
    ? { user_id: props.userId, model }
    : { group: selectedGroup, model }
  const preview = useQuery({
    queryKey: ['sale-discounts', 'preview', scope],
    queryFn: () => getSalePreview(scope),
    refetchInterval: 10000,
  })
  const models = useQuery({
    queryKey: ['enabled-channel-models'],
    queryFn: async () =>
      requireServerSuccess(await getEnabledModels()).data ?? [],
    enabled: Boolean(props.userId && !props.modelName),
  })
  const options = props.modelOptions ?? models.data ?? []

  return (
    <div className={sideDrawerFormClassName()}>
      {!props.modelName && (
        <Combobox
          aria-label={t('Select model')}
          placeholder={t('Select model')}
          options={options.map((name) => ({ label: name, value: name }))}
          allowCustomValue={Boolean(props.userId)}
          value={model}
          onValueChange={(value) => setModel(value ?? '')}
        />
      )}
      {models.isError && <ErrorState onRetry={() => void models.refetch()} />}
      {!props.userId && (
        <Combobox
          aria-label={t('Group')}
          placeholder={t('Group')}
          value={selectedGroup}
          options={(preview.data?.groups ?? [selectedGroup]).map((name) => ({
            label: name,
            value: name,
          }))}
          onValueChange={(value) => {
            if (value) setGroup(value)
          }}
        />
      )}
      {preview.isError && <ErrorState onRetry={() => void preview.refetch()} />}
      {preview.isPending && <LoadingState />}
      {preview.data && (
        <SaleRuleEditor
          key={JSON.stringify(scope)}
          scope={scope}
          data={preview.data}
          readOnly={props.readOnly}
          hideEffectiveMultiplier={props.hideEffectiveMultiplier}
        />
      )}
      {props.userId !== undefined && model && (
        <SideDrawerSection>
          <h3 className='font-medium'>{t('Effective sales price history')}</h3>
          <SaleHistory
            key={`${props.userId}:${model}`}
            user={props.userId}
            model={model}
          />
        </SideDrawerSection>
      )}
    </div>
  )
}

function SaleRuleEditor(props: {
  scope: { user_id?: number; group?: string; model: string }
  data: Awaited<ReturnType<typeof getSalePreview>>
  readOnly?: boolean
  hideEffectiveMultiplier?: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { scope } = props
  const { preview, rules } = props.data
  const { model } = scope
  const quote = Object.hasOwn(preview.quotes, model)
    ? preview.quotes[model]
    : undefined
  const ownRules = (rules ?? []).filter(
    (rule) => rule.record_kind === (scope.user_id ? 'user_rule' : 'group_rule')
  )
  const latest = ownRules[0]
  const cancelled = new Set(
    ownRules.filter((row) => row.boundary === 'end').map((row) => row.source_id)
  )
  const lastPrice = ownRules.find(
    (row) => !row.boundary && !cancelled.has(row.id)
  )
  const activeID = scope.user_id
    ? quote?.customer_rule_id
    : quote?.group_rule_id
  const activeRatio = scope.user_id
    ? quote?.customer_ratio_scaled
    : quote?.group_ratio_scaled
  const [confirmation, setConfirmation] = useState<Draft>()
  const [expectedVersion, setExpectedVersion] = useState(latest?.id ?? 0)
  const last = useRef<{ payload: string; operation: string } | null>(null)
  const form = useForm<RuleForm>({
    resolver: zodResolver(ruleSchema),
    defaultValues: {
      ratio: lastPrice?.ratio_scaled
        ? formatSaleRatio(lastPrice.ratio_scaled)
        : '',
      effective: '',
      ends: '',
    },
  })
  const client = useQueryClient()
  const save = useMutation({
    meta: { errorToast: false },
    mutationFn: (draft: Draft) => {
      const payload = JSON.stringify(draft)
      if (last.current?.payload !== payload) {
        last.current = { payload, operation: crypto.randomUUID() }
      }
      return saveSaleCommand({
        ...draft,
        operation_id: last.current.operation,
      })
    },
    onSuccess: async (saved) => {
      if (
        saved.record_kind === 'user_rule' ||
        saved.record_kind === 'group_rule'
      ) {
        setExpectedVersion(saved.id)
      }
      last.current = null
      setConfirmation(undefined)
      form.clearErrors()
      await Promise.all([
        client.invalidateQueries({ queryKey: ['sale-discounts'] }),
        client.invalidateQueries({ queryKey: ['pricing', 'personal'] }),
        client.invalidateQueries({ queryKey: ['token-auto-groups'] }),
      ])
    },
    onError: (error) =>
      form.setError('root.server', {
        message: getServerErrorMessage(error, t('Operation failed')),
      }),
  })

  const rule = (action: 'set' | 'clear'): Draft => ({
    ...scope,
    expected_version: expectedVersion,
    action,
  })
  const apply = (values: RuleForm) => {
    const effective = saleTimestamp(values.effective)
    const ends = saleTimestamp(values.ends)
    if (
      !Number.isFinite(effective) ||
      !Number.isFinite(ends) ||
      (effective !== 0 && effective < preview.at) ||
      (ends !== 0 && ends <= (effective || preview.at))
    ) {
      form.setError('ends', {
        message: t('Check the effective and expiration times.'),
      })
      return
    }
    form.clearErrors('root.server')
    save.mutate({
      ...rule('set'),
      ratio: values.ratio,
      effective_at: effective,
      ends_at: ends,
    })
  }

  let reason = t('Default price')
  if (quote?.matched_rule_id !== undefined) {
    reason =
      quote.matched_rule_id === quote.customer_rule_id
        ? t('Customer special price')
        : t('Group discount')
  }
  return (
    <>
      <SideDrawerSection>
        <p className='text-muted-foreground text-sm'>
          {preview.enabled
            ? t('Sales pricing enabled')
            : t('Preview only · legacy prices still apply')}
        </p>
        {quote && (
          <dl className='grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm'>
            <dt>{t('Group')}</dt>
            <dd>{preview.group}</dd>
            <dt>{t('Group discount')}</dt>
            <dd>{formatSaleRatio(quote.group_ratio_scaled)}</dd>
            {scope.user_id !== undefined && (
              <>
                <dt>{t('Customer special price')}</dt>
                <dd>{formatSaleRatio(quote.customer_ratio_scaled)}</dd>
              </>
            )}
            {!props.hideEffectiveMultiplier && (
              <>
                <dt>
                  {preview.enabled
                    ? t('Effective multiplier')
                    : t('Sales multiplier preview')}
                </dt>
                <dd>
                  {formatSaleRatio(quote.ratio_scaled)} · {reason}
                </dd>
              </>
            )}
          </dl>
        )}
        {model && !props.readOnly && (
          <Form {...form}>
            <form className='space-y-3' onSubmit={form.handleSubmit(apply)}>
              <FormField
                control={form.control}
                name='ratio'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Ratio')}</FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        inputMode='decimal'
                        placeholder='0.68'
                      />
                    </FormControl>
                    {form.formState.errors.ratio && (
                      <p className='text-destructive text-sm' role='alert'>
                        {t(
                          'Enter a multiplier greater than 0 and at most 1 (up to 12 decimals).'
                        )}
                      </p>
                    )}
                  </FormItem>
                )}
              />
              <div className='grid gap-3 md:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='effective'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Effective time')} (UTC+8)</FormLabel>
                      <FormControl>
                        <Input {...field} type='datetime-local' step={1} />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='ends'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Expiration Time')} (UTC+8)</FormLabel>
                      <FormControl>
                        <Input {...field} type='datetime-local' step={1} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
              <p className='text-muted-foreground text-xs'>
                {t('Leave the effective time empty to apply immediately.')}
              </p>
              <div className='flex flex-wrap gap-2'>
                <Button type='submit' disabled={save.isPending}>
                  {t('Save')}
                </Button>
                {expectedVersion !== (latest?.id ?? 0) && (
                  <Button
                    type='button'
                    variant='outline'
                    onClick={() => {
                      setExpectedVersion(latest?.id ?? 0)
                      form.reset({
                        ratio: formatSaleRatio(lastPrice?.ratio_scaled),
                        effective: '',
                        ends: '',
                      })
                    }}
                  >
                    {t('Reload')}
                  </Button>
                )}
                {!!scope.user_id &&
                  !preview.enabled &&
                  !ownRules.some((row) => row.boundary === 'opening') && (
                    <Button
                      type='button'
                      variant='outline'
                      disabled={save.isPending}
                      onClick={() =>
                        setConfirmation({
                          ...rule('clear'),
                          opening_only: true,
                        })
                      }
                    >
                      {t('Include in opening prices')}
                    </Button>
                  )}
                {!!activeID && activeRatio !== undefined && (
                  <Button
                    type='button'
                    variant='outline'
                    disabled={save.isPending}
                    onClick={() => setConfirmation(rule('clear'))}
                  >
                    {t('Clear discount')}
                  </Button>
                )}
              </div>
            </form>
          </Form>
        )}
        {ownRules.length > 0 && (
          <>
            {scope.user_id !== undefined && (
              <h3 className='font-medium'>{t('Discount rule changes')}</h3>
            )}
            <StaticDataTable
              data={ownRules}
              getRowKey={(row) => String(row.id)}
              columns={[
                { id: 'version', header: t('Version'), cell: (row) => row.id },
                {
                  id: 'ratio',
                  header: t('Ratio'),
                  cell: (row) => {
                    if (row.boundary === 'opening') return t('Opening price')
                    if (row.boundary === 'end') {
                      return [t('Cancelled'), '#', row.source_id].join(' ')
                    }
                    return row.action === 'clear'
                      ? t('Cleared')
                      : formatSaleRatio(row.ratio_scaled)
                  },
                },
                {
                  id: 'at',
                  header: t('Effective time'),
                  cell: (row) => formatSaleTime(row.effective_at, locale),
                },
                {
                  id: 'end',
                  header: t('Expiration Time'),
                  cell: (row) => formatSaleTime(row.ends_at, locale),
                },
                {
                  id: 'state',
                  header: t('Status'),
                  cell: (row) => {
                    if (cancelled.has(row.id)) return t('Cancelled')
                    if (row.effective_at > preview.at) {
                      return (
                        <>
                          {t('Scheduled')}{' '}
                          {!props.readOnly && (
                            <Button
                              type='button'
                              variant='outline'
                              disabled={save.isPending}
                              onClick={() =>
                                setConfirmation({
                                  ...rule('clear'),
                                  cancel_id: row.id,
                                })
                              }
                            >
                              {t('Cancel scheduled price')}
                            </Button>
                          )}
                        </>
                      )
                    }
                    if (
                      row.id === activeID &&
                      row.ratio_scaled !== undefined &&
                      row.ends_at &&
                      row.ends_at <= preview.at
                    ) {
                      return t('Expired')
                    }
                    return row.id === activeID ? t('Current') : '—'
                  },
                },
              ]}
            />
          </>
        )}
      </SideDrawerSection>
      {form.formState.errors.root?.server?.message && (
        <p className='text-destructive text-sm' role='alert'>
          {form.formState.errors.root.server.message}
        </p>
      )}
      {confirmation && (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open && !save.isPending) setConfirmation(undefined)
          }}
          title={t('Confirm changes')}
          desc={confirmationDescription()}
          isLoading={save.isPending}
          handleConfirm={() => {
            form.clearErrors('root.server')
            save.mutate(confirmation)
          }}
        >
          {form.formState.errors.root?.server?.message && (
            <p className='text-destructive text-sm' role='alert'>
              {form.formState.errors.root.server.message}
            </p>
          )}
        </ConfirmDialog>
      )}
    </>
  )

  function confirmationDescription() {
    if (confirmation?.cancel_id) {
      return [
        t('Cancel scheduled price'),
        model,
        String(confirmation.cancel_id),
      ].join(' · ')
    }
    if (confirmation?.opening_only) {
      return [t('Include in opening prices'), model].join(' · ')
    }
    const remaining = scope.user_id
      ? quote?.group_ratio_scaled
      : quote?.customer_ratio_scaled
    return `${t('Clear discount')} · ${model}: ${formatSaleRatio(quote?.ratio_scaled)} → ${formatSaleRatio(remaining ?? 1e12)}`
  }
}
