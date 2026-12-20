/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import { getRouteApi } from '@tanstack/react-router'
import { useMemo } from 'react'

import { useUsageLogsContext } from './usage-logs-provider'

const route = getRouteApi('/_authenticated/usage-logs/$section')

export function useAppliedLogSearch() {
  const search = route.useSearch()
  const { defaultTimeRange } = useUsageLogsContext()
  return useMemo(() => {
    // Keep the first default query fixed through pagination, stats, and export.
    if (search.startTime !== undefined || search.endTime !== undefined) {
      return search
    }
    return {
      ...search,
      timePreset: 'today' as const,
      startTime: defaultTimeRange.start.getTime(),
      endTime: defaultTimeRange.end.getTime(),
    }
  }, [defaultTimeRange, search])
}
