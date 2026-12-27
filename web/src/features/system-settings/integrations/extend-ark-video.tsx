import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import {
  SettingsForm,
  SettingsSwitchField,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'

type Values = {
  resolve: boolean
  url: string
  secret: string
  task_header: boolean
}

export function ArkVideoSettingsSection(props: { defaultValues: Values }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const schema = z
    .object({
      resolve: z.boolean(),
      task_header: z.boolean(),
      url: z
        .string()
        .trim()
        .refine((value) => {
          if (!value) return true
          if (!URL.canParse(value)) return false
          const url = new URL(value)
          return (
            ['http:', 'https:'].includes(url.protocol) &&
            !url.username &&
            !url.password &&
            !url.search &&
            !url.hash &&
            url.pathname === '/internal/assets/resolve'
          )
        }, t('Provide a valid URL starting with http:// or https://')),
      secret: z
        .string()
        .trim()
        .refine(
          (value) =>
            !value || /^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$/.test(value),
          t('Use a Base64-encoded 32-byte key.')
        ),
    })
    .refine((values) => !values.resolve || !!values.url, {
      path: ['url'],
      message: t('Provide a valid URL starting with http:// or https://'),
    })
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: props.defaultValues,
  })
  useResetForm(form, props.defaultValues)
  const save = form.handleSubmit(async (values) => {
    for (const field of ['url', 'secret', 'resolve', 'task_header'] as const) {
      if (values[field] === props.defaultValues[field]) continue
      await update.mutateAsync({
        key: `ark_video.${field}`,
        value: values[field],
      })
      if (field === 'secret') form.resetField('secret')
    }
  })
  return (
    <SettingsSection title={t('Ark video')}>
      <Form {...form}>
        <SettingsForm onSubmit={save} autoComplete='off'>
          <SettingsPageFormActions
            onSave={save}
            isSaving={form.formState.isSubmitting}
          />
          <FormField
            control={form.control}
            name='resolve'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='ark-resolve'
                label={t('Resolve media assets')}
                description={t(
                  'When disabled, video requests with asset:// references are rejected.'
                )}
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
          <FormField
            control={form.control}
            name='url'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Asset resolver URL')}</FormLabel>
                <FormControl>
                  <Input
                    type='url'
                    placeholder='http://ark.internal/internal/assets/resolve'
                    {...field}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='secret'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Asset service key')}</FormLabel>
                <FormControl>
                  <Input
                    type='password'
                    autoComplete='new-password'
                    placeholder={t('Enter new key to update')}
                    {...field}
                  />
                </FormControl>
                <FormDescription>
                  {t('Leave blank to keep the existing key')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='task_header'
            render={({ field }) => (
              <SettingsSwitchField
                controlId='ark-task-header'
                label={t('Return the upstream task ID')}
                description='X-Ark-Upstream-Task-Id'
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
