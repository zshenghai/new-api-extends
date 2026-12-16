import { useTranslation } from 'react-i18next'

import type { ApiKey } from './types'

export function ExistingKeyRoute({ token }: { token: ApiKey }) {
  const { t } = useTranslation()
  return (
    <p className='text-muted-foreground text-sm'>
      {t('Existing route')}: {token.group || t('Inherit user group')}
      {token.auto_groups?.length ? ` · ${token.auto_groups.join(' → ')}` : ''}
      {token.cross_group_retry ? ` · ${t('Cross-group retry')}` : ''}
    </p>
  )
}
