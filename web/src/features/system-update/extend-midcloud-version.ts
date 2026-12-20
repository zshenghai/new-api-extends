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
import { parseSystemVersion } from './releases'

export function parseMidCloudVersion(version: string | undefined) {
  const match = version?.match(
    /^(v[^+\s]+)\+midcloud\.(\d{4})(\d{2})(\d{2})\.([1-9]\d*)\.([a-f0-9]{9,40})$/
  )
  if (!match) return null

  const [, baseline, year, month, day, batch, commit] = match
  if (!parseSystemVersion(baseline)) return null

  const dateText = `${year}-${month}-${day}`
  const date = new Date(`${dateText}T00:00:00Z`)
  if (
    Number.isNaN(date.getTime()) ||
    !date.toISOString().startsWith(dateText)
  ) {
    return null
  }

  const [, ...prerelease] = baseline.split('-')
  const release = `MidCloud ${year}.${month}.${day}.${batch}`
  return {
    baseline,
    commit,
    release,
    label: `${release} · ${prerelease.join('-') || baseline}`,
  }
}
