import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { getServerErrorMessage } from '@/lib/server-error-message'

import {
  getSalePolicyExample,
  getSalePreview,
  saveSaleCommand,
  type SalePolicy,
} from './extend-api'
import { formatSaleRatio } from './extend-format'

type GlobalChange = SalePolicy | 'enable' | 'disable'

export function SalePricingSettings(props: { onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const verification = useSecureVerification()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [change, setChange] = useState<{
    policy: SalePolicy
    version: number
  }>()
  const last = useRef<{
    change: GlobalChange
    version: number
    operation: string
  }>(null)
  const preview = useQuery({
    queryKey: ['sale-discounts', 'settings'],
    queryFn: () => getSalePreview({}),
    refetchInterval: 10000,
  })
  const comparison = useQuery({
    queryKey: ['sale-discounts', 'compare', change?.policy, change?.version],
    queryFn: () => getSalePolicyExample(change?.policy ?? 'min_ratio'),
    enabled: Boolean(change),
  })
  const state = preview.data?.preview
  const customerFirst = state?.policy.policy === 'customer_first'
  const enabled = state?.enabled === true
  const activationTitle = enabled
    ? t('Disable sales pricing')
    : t('Enable sales pricing')
  const activationDescription = enabled
    ? t(
        'New requests return to legacy pricing and new keys can use the old routing settings. Existing keys and accepted requests do not change.'
      )
    : t(
        'New requests use sales multipliers and new keys use the default route. Existing keys and accepted requests do not change.'
      )
  const policyDescription = t(
    'This changes how new requests are priced when both a group discount and a customer special price apply.'
  )

  async function apply(
    next: GlobalChange,
    version: number,
    title: string,
    description: string
  ) {
    setBusy(true)
    setError('')
    try {
      const proof = await verification.requestVerification({
        scope: 'admin.sales_pricing.update',
        context: { change: next, expected_version: version },
        title,
        description,
      })
      if (!proof) return
      if (last.current?.change !== next || last.current.version !== version) {
        last.current = {
          change: next,
          version,
          operation: crypto.randomUUID(),
        }
      }
      const command =
        next === 'enable' || next === 'disable'
          ? { action: next }
          : { policy: next }
      await saveSaleCommand(
        {
          ...command,
          operation_id: last.current.operation,
          expected_version: version,
        },
        proof.proof_token
      )
      last.current = null
      await Promise.all([
        client.invalidateQueries({ queryKey: ['sale-discounts'] }),
        client.invalidateQueries({ queryKey: ['pricing', 'personal'] }),
        client.invalidateQueries({ queryKey: ['token-auto-groups'] }),
      ])
    } catch (cause) {
      setError(getServerErrorMessage(cause, t('Operation failed')))
      void preview.refetch()
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Dialog
        open
        title={t('Sales pricing settings')}
        description={t('These settings apply to all models and customers.')}
        onOpenChange={(open) => {
          if (!open && !busy) props.onClose()
        }}
      >
        {preview.isPending && <LoadingState />}
        {preview.isError && (
          <ErrorState onRetry={() => void preview.refetch()} />
        )}
        {state && (
          <div className='space-y-5'>
            <section className='space-y-2'>
              <h3 className='font-medium'>
                {t('Sales pricing policy')}:{' '}
                {customerFirst
                  ? t('Customer price first')
                  : t('Lowest multiplier first')}
              </h3>
              <p className='text-muted-foreground text-sm'>
                {policyDescription}
              </p>
              <Button
                variant='outline'
                disabled={busy || preview.isError}
                onClick={() =>
                  setChange({
                    policy: customerFirst ? 'min_ratio' : 'customer_first',
                    version: state.policy.id,
                  })
                }
              >
                {t('Change policy')}
              </Button>
            </section>
            <section className='space-y-2'>
              <h3 className='font-medium'>
                {enabled
                  ? t('Sales pricing enabled')
                  : t('Sales pricing disabled')}
              </h3>
              <p className='text-muted-foreground text-sm'>
                {activationDescription}
              </p>
              <Button
                variant={enabled ? 'destructive' : 'outline'}
                disabled={busy || preview.isError}
                onClick={() =>
                  void apply(
                    enabled ? 'disable' : 'enable',
                    state.activation.id,
                    activationTitle,
                    activationDescription
                  )
                }
              >
                {activationTitle}
              </Button>
            </section>
          </div>
        )}
        {error && (
          <p role='alert' className='text-destructive mt-3 text-sm'>
            {error}
          </p>
        )}
      </Dialog>
      {change && (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setChange(undefined)
          }}
          title={t('Change policy')}
          desc={<p>{policyDescription}</p>}
          disabled={
            comparison.isFetching ||
            !comparison.isSuccess ||
            change.version !== state?.policy.id
          }
          handleConfirm={() => {
            setChange(undefined)
            void apply(
              change.policy,
              change.version,
              t('Change policy'),
              policyDescription
            )
          }}
        >
          {comparison.isPending && <LoadingState />}
          {comparison.isError && (
            <ErrorState onRetry={() => void comparison.refetch()} />
          )}
          {comparison.isSuccess &&
            (comparison.data ? (
              <>
                <p>
                  {t(
                    'Visible customers affected: {{customers}}. Model prices rising: {{higher}}. Falling: {{lower}}.',
                    {
                      customers: comparison.data.customers,
                      higher: comparison.data.higher,
                      lower: comparison.data.lower,
                    }
                  )}
                </p>
                <p>
                  {comparison.data.model}:{' '}
                  {formatSaleRatio(comparison.data.before)} →{' '}
                  {formatSaleRatio(comparison.data.after)}
                </p>
              </>
            ) : (
              <p>{t('No prices would change for customers you can view.')}</p>
            ))}
          {change.version !== state?.policy.id && (
            <p role='alert'>
              {t('Sales pricing was changed or the operation ID was reused')}
            </p>
          )}
        </ConfirmDialog>
      )}
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}
