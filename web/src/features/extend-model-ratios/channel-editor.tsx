import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  sideDrawerFormClassName,
  SideDrawerSection,
} from '@/components/drawer-layout'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { saleTimestamp } from '@/features/extend-sale-discounts/extend-format'
import { getServerErrorMessage } from '@/lib/server-error-message'

import {
  changeCost,
  ratios,
  type ChannelHistory,
  type Change,
  type CostCommand,
  type Interval,
  type RatioRow,
  type Target,
} from './api'
import { ratioText } from './format'

const schema = z
  .object({
    action: z.enum(['set', 'clear', 'correct', 'delete']),
    ratio: z.string().optional(),
    effective: z.string(),
    end: z.string(),
    remark: z.string().max(255),
  })
  .refine(
    (v) =>
      v.action === 'clear' ||
      v.action === 'delete' ||
      /^(0(\.\d{1,12})?|1(\.0{1,12})?)$/.test(v.ratio ?? ''),
    { path: ['ratio'] }
  )
  .refine(
    (v) => {
      const start = saleTimestamp(v.effective)
      const end = saleTimestamp(v.end)
      return start >= 0 && end >= 0 && (!end || end > start)
    },
    { path: ['end'] }
  )

function time(seconds: number) {
  return seconds
    ? new Date((seconds + 28800) * 1000)
        .toISOString()
        .slice(0, 16)
        .replace('T', ' ')
    : '—'
}

function Intervals({ items }: { items: Interval[] }) {
  if (!items?.length) return <>—</>
  return (
    <ul className='space-y-1 text-sm tabular-nums'>
      {items.map((r) => (
        <li key={r.effective_at}>
          <strong>{ratioText(r.ratio)}</strong> · {time(r.effective_at)} →{' '}
          {time(r.ends_at)}
        </li>
      ))}
    </ul>
  )
}

function Compare({ change }: { change: Change }) {
  const { t } = useTranslation()
  return (
    <div className='space-y-1 text-sm'>
      <p className='text-muted-foreground'>{t('Before')} (UTC+8)</p>
      <Intervals items={change.before} />
      <p className='text-muted-foreground'>{t('After')} (UTC+8)</p>
      <Intervals items={change.after} />
    </div>
  )
}

export function ChannelEditor(props: {
  owner: number
  target: Target
  row: RatioRow
  editable: boolean
  onClose: () => void
}) {
  const history = useQuery({
    queryKey: ['model-ratios', props.owner, 'history', props.target],
    queryFn: () => ratios<ChannelHistory>('/channel/history', props.target),
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    gcTime: 0,
  })
  if (history.isPending) return <LoadingState />
  if (history.isError) {
    return <ErrorState onRetry={() => void history.refetch()} />
  }
  return (
    <ChannelForm
      key={history.dataUpdatedAt}
      {...props}
      data={history.data}
      fetching={history.isFetching}
      reload={() => void history.refetch()}
    />
  )
}
function ChannelForm(
  props: React.ComponentProps<typeof ChannelEditor> & {
    data: ChannelHistory
    fetching: boolean
    reload: () => void
  }
) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data } = props
  const [discard, setDiscard] = useState(false)
  const [confirmation, setConfirmation] = useState<{
    command: CostCommand
    change: Change
  }>()
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      action: 'set',
      ratio: ratioText(data.ratio),
      effective: '',
      end: '',
      remark: '',
    },
  })
  const action = useWatch({ control: form.control, name: 'action' })
  const removing = action === 'clear' || action === 'delete'
  const labels = {
    set: t('Change multiplier'),
    clear: props.target.model_name
      ? t('Restore inheritance')
      : t('Reset to default'),
    correct: t('Correct an interval'),
    delete: t('Delete an interval'),
  }
  const save = useMutation({
    mutationFn: async ({
      command,
      preview,
    }: {
      command: CostCommand
      preview: boolean
    }) => changeCost(command, preview),
    onSuccess: (change, { command, preview }) => {
      if (preview) {
        setConfirmation({ command, change })
        return
      }
      void client.invalidateQueries({ queryKey: ['model-ratios'] })
      props.onClose()
    },
  })

  const { errors, isDirty } = form.formState
  const submit = form.handleSubmit((values) => {
    save.mutate({
      preview: true,
      command: {
        ...props.target,
        operation_id: crypto.randomUUID(),
        expected_version: data.version,
        action: values.action,
        ratio: removing ? undefined : values.ratio,
        effective_at: saleTimestamp(values.effective),
        ends_at: saleTimestamp(values.end),
        remark: values.remark,
      },
    })
  })
  return (
    <div className={sideDrawerFormClassName()}>
      <SideDrawerSection>
        <p>
          {t('Current multiplier')} · {ratioText(data.ratio)}{' '}
          {props.target.model_name && (
            <>
              {' '}
              / {t('Channel multiplier')} · {ratioText(data.uniform_ratio)}
            </>
          )}
        </p>
        <Intervals items={data.intervals} />
        {props.editable && (
          <form onSubmit={submit} className='grid gap-3 text-sm sm:grid-cols-2'>
            <label>
              {t('Action')}
              <NativeSelect className='w-full' {...form.register('action')}>
                {Object.entries(labels).map(([id, label]) => (
                  <NativeSelectOption key={id} value={id}>
                    {label}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </label>
            {!removing && (
              <label>
                {t('Purchase multiplier')}
                <Input
                  inputMode='decimal'
                  aria-invalid={Boolean(errors.ratio)}
                  {...form.register('ratio')}
                />
                {errors.ratio && (
                  <span className='text-destructive' role='alert'>
                    {t('Enter a value from 0 to 1 with up to 12 decimals.')}
                  </span>
                )}
              </label>
            )}
            <label>
              {t('Effective time')} (UTC+8)
              <Input type='datetime-local' {...form.register('effective')} />
            </label>
            <label>
              {t('Expiration Time')} (UTC+8)
              <Input
                type='datetime-local'
                aria-invalid={Boolean(errors.end)}
                {...form.register('end')}
              />
            </label>
            {errors.end && (
              <p role='alert' className='text-destructive sm:col-span-2'>
                {t('Check the effective and expiration times.')}
              </p>
            )}
            <p className='text-muted-foreground sm:col-span-2'>
              {t('Leave the effective time empty to apply immediately.')}{' '}
              {t('Effective until (exclusive, Beijing time)')}
            </p>
            <label className='sm:col-span-2'>
              {t('Remark')}
              <Input maxLength={255} {...form.register('remark')} />
            </label>
            <Button type='submit' disabled={save.isPending || props.fetching}>
              {t('Preview')}
            </Button>
            <Button
              type='button'
              variant='outline'
              disabled={save.isPending || props.fetching}
              onClick={() => {
                if (isDirty) setDiscard(true)
                else props.reload()
              }}
            >
              {t('Reload')}
            </Button>
            {save.isError && !confirmation && (
              <p role='alert' className='text-destructive sm:col-span-2'>
                {getServerErrorMessage(save.error, t('Operation failed'))}
              </p>
            )}
          </form>
        )}
      </SideDrawerSection>
      <SideDrawerSection>
        <h3 className='font-medium'>{t('History')}</h3>
        {data.history?.map((event) => (
          <article
            key={event.operation_id}
            className='space-y-2 border-b pb-3 text-sm break-words'
          >
            <p>
              {labels[event.action]} · {time(event.created_at)} ·{' '}
              {t('Operator')} #{event.operator_id}
            </p>
            <p className='text-muted-foreground break-all'>
              {event.operation_id} · {event.remark}
            </p>
            <Compare change={event} />
          </article>
        ))}
      </SideDrawerSection>
      {discard && (
        <ConfirmDialog
          open
          title={t('Unsaved changes')}
          desc={t('Discard unsaved changes?')}
          confirmText={t('Reload')}
          onOpenChange={setDiscard}
          handleConfirm={() => {
            setDiscard(false)
            props.reload()
          }}
        />
      )}
      {confirmation && (
        <ConfirmDialog
          open
          title={t('Confirm changes')}
          desc={labels[action]}
          isLoading={save.isPending}
          destructive={removing}
          confirmText={t('Save')}
          onOpenChange={(open) => {
            if (!open && !save.isPending) setConfirmation(undefined)
          }}
          handleConfirm={() =>
            save.mutate({ command: confirmation.command, preview: false })
          }
        >
          <div className='max-h-[55dvh] overflow-auto'>
            <Compare change={confirmation.change} />
          </div>
          {save.isError && (
            <p role='alert' className='text-destructive'>
              {getServerErrorMessage(save.error, t('Operation failed'))}
            </p>
          )}
        </ConfirmDialog>
      )}
    </div>
  )
}
