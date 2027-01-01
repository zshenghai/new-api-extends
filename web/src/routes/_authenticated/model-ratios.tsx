import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'

import { ModelRatios } from '@/features/extend-model-ratios'
import { hasPermission } from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/model-ratios')({
  beforeLoad: () => {
    const { user } = useAuthStore.getState().auth
    if (
      !user ||
      (user.role >= ROLE.ADMIN &&
        !hasPermission(user, 'purchase_ratios', 'read') &&
        !hasPermission(user, 'model_ratios', 'read'))
    ) {
      throw redirect({ to: '/403' })
    }
  },
  validateSearch: z.object({
    view: z.enum(['user', 'users', 'group', 'channel', 'channels']).optional(),
    user_id: z.number().int().positive().optional(),
    channel_id: z.number().int().positive().optional(),
    group: z.string().optional(),
    model_name: z.string().optional(),
    scope: z.enum(['current', 'history', 'all']).optional(),
    filter: z.enum(['all', 'set', 'unset']).optional(),
    keyword: z.string().optional(),
    page: z.number().int().positive().optional(),
    pageSize: z
      .union([z.literal(20), z.literal(50), z.literal(100)])
      .optional(),
  }),
  component: ModelRatios,
})
