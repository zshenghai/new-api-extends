import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'

export function PersonalRatio(props: { ratio?: number }) {
  const { t, i18n } = useTranslation()
  if (props.ratio === undefined) return null
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // Ordinary numbers use two decimals; sales rule precision is twelve.
  const ratio = new Intl.NumberFormat(locale, {
    maximumFractionDigits: 12,
  }).format(props.ratio)
  return (
    <span className='text-muted-foreground block text-xs'>
      {t('My multiplier')}: {ratio}×
    </span>
  )
}

export function QuoteTime(props: { at?: number }) {
  const { t, i18n } = useTranslation()
  if (props.at === undefined) return null
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <p className='text-muted-foreground text-xs'>
      {t('Quote time')}:{' '}
      {new Date(props.at * 1000).toLocaleString(locale, {
        timeZone: 'Asia/Shanghai',
      })}{' '}
      (UTC+8)
    </p>
  )
}
