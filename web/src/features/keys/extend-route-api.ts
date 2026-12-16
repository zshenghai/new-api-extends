import { api, type getUserModels } from '@/lib/api'

export async function getDefaultRouteModels(): ReturnType<
  typeof getUserModels
> {
  const { data } = await api.get('/api/user/models', {
    params: { group: 'default' },
  })
  return data
}
