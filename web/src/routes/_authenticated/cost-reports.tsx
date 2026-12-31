import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'

import { CostReports } from '@/features/extend-cost-reports'
import { hasPermission } from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/cost-reports')({
  beforeLoad: () => {
    const { user } = useAuthStore.getState().auth
    if (
      !user ||
      user.role < ROLE.ADMIN ||
      !hasPermission(user, 'cost_reports', 'read')
    ) {
      throw redirect({ to: '/403' })
    }
  },
  validateSearch: z.object({
    job: z
      .string()
      .regex(/^[\w-]+$/)
      .optional(),
    dimension: z.enum(['channel', 'model', 'user']).optional(),
    daily: z.boolean().optional(),
    page: z.number().int().positive().optional(),
    pageSize: z
      .union([z.literal(20), z.literal(50), z.literal(100)])
      .optional(),
  }),
  component: CostReports,
})
