import { useInfiniteQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from '@/components/ui/combobox'
import { useDebounce } from '@/hooks/use-debounce'

import { ratios, type Option } from './api'

export function RatioTarget(props: {
  load?: (params: object) => Promise<{ items: Option[]; total: number }>
  owner: number
  kind: 'users' | 'channels' | 'groups' | 'models'
  label: string
  value?: string | number
  onChange: (item: Option) => void
}) {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [chosen, setChosen] = useState<Option>()
  const keyword = useDebounce(query, 250)
  const options = useInfiniteQuery({
    queryKey: [
      props.load ? 'cost-reports' : 'model-ratios',
      props.owner,
      'options',
      props.kind,
      keyword,
    ],
    enabled: !props.load || open || !!props.value,
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const params = {
        kind: props.kind,
        keyword,
        p: pageParam,
        page_size: 100,
      }
      return props.load
        ? props.load(params)
        : ratios<{ items: Option[]; total: number }>('/options', params)
    },
    getNextPageParam: (last, pages) =>
      last.items?.length &&
      pages.reduce((n, page) => n + page.items.length, 0) < last.total
        ? pages.length + 1
        : undefined,
    gcTime: 0,
  })
  const items = options.data?.pages.flatMap((page) => page.items ?? []) ?? []
  if (props.load) items.unshift({ id: 0, name: `${props.label} · ${t('All')}` })
  const value = (option: Option) =>
    props.load ? option.id : option.id || option.name
  const label = (item: Option) =>
    item.id ? `${item.name} · #${item.id}` : item.name
  const selected =
    items.find((item) => value(item) === props.value) ??
    (chosen && value(chosen) === props.value ? chosen : null)
  const display = selected ? label(selected) : String(props.value ?? '')
  return (
    <Combobox
      items={items}
      value={selected}
      filter={null}
      itemToStringLabel={label}
      isItemEqualToValue={(a, b) => value(a) === value(b)}
      inputValue={open ? query : display}
      onInputValueChange={(v, event) => {
        if (event.reason === 'input-change') setQuery(v)
      }}
      onOpenChange={(v) => {
        setOpen(v)
        if (!v) setQuery('')
      }}
      onValueChange={(item) => {
        if (item) {
          setChosen(item)
          props.onChange(item)
        }
      }}
    >
      <ComboboxInput
        className='min-w-40 flex-1 sm:max-w-xs'
        aria-label={props.label}
        placeholder={props.label}
        triggerAriaLabel={props.label}
      />
      <ComboboxContent>
        <ComboboxEmpty>
          {options.isPending ? t('Loading...') : t('No results found')}
        </ComboboxEmpty>
        <ComboboxList>
          {(item: Option) => (
            <ComboboxItem key={value(item)} value={item}>
              {label(item)}
            </ComboboxItem>
          )}
        </ComboboxList>
        {options.isError && (
          <Button variant='ghost' onClick={() => void options.refetch()}>
            {t('Retry')}
          </Button>
        )}
        {options.hasNextPage && (
          <Button
            variant='ghost'
            disabled={options.isFetchingNextPage}
            onClick={() => void options.fetchNextPage()}
          >
            {t('Load more')}
          </Button>
        )}
      </ComboboxContent>
    </Combobox>
  )
}
