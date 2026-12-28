import { Picker } from '../../shared/Picker'
import { Sheet } from '../../shared/Sheet'
import { Icon } from '../../shared/Icon'
import { useEffect, useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { classPath, options, type Option, type Params } from './optionsApi'
export function Choice({
  label,
  onPick,
  value,
  onChange,
  context,
  params,
  enabled = true,
  required = true,
  onOption,
  autoSingle = false,
  fallback,
}: {
  onPick: () => void
  label: string
  value: string
  onChange: (value: string, option?: Option) => void
  context: boolean
  params: Params
  enabled?: boolean
  required?: boolean
  onOption?: (value: Option | undefined) => void
  autoSingle?: boolean
  fallback?: Option
}) {
  const id = useId()
  function close() {
    setOpen(false)
    setSearch('')
    setKeyword('')
  }
  const [open, setOpen] = useState(false)
  const student = params.kind === 'students'

  const [search, setSearch] = useState(''),
    [keyword, setKeyword] = useState(''),
    [selected, setSelected] = useState<Record<string, Option>>({})
  const q = useQuery({
    queryKey: ['options', context, params, keyword],
    queryFn: () => options(context, params, keyword),
    enabled: enabled && (!student || open),
  })
  useEffect(() => {
    if (autoSingle && !value && q.data?.length === 1) {
      onChange(q.data[0].id, q.data[0])
      onOption?.(q.data[0])
    }
  }, [autoSingle, value, q.data, onChange, onOption])
  const preserved = selected[value] ?? (fallback?.id === value ? fallback : undefined)
  const visible =
    preserved && !q.data?.some((x) => x.id === value) ? [preserved, ...(q.data ?? [])] : q.data
  if (student) {
    const active = visible?.find((x) => x.id === value)
    const title = '选择' + label
    return (
      <div className="choice">
        <label htmlFor={id}>{label}</label>
        <button
          className="person"
          type="button"
          id={id}
          aria-label={title}
          aria-describedby={id + '-selected'}
          aria-haspopup="dialog"
          disabled={!enabled}
          onClick={(e) => {
            e.currentTarget.focus()
            setOpen(true)
          }}
        >
          <span id={id + '-selected'}>
            {active?.label || (enabled ? title : '请先选择上级范围')}
          </span>
          <Icon name="next" />
        </button>
        {open && (
          <Sheet title={title} close={close} closeLabel="取消">
            <div className="search">
              <label>
                姓名或学号尾号
                <input
                  type="search"
                  value={search}
                  maxLength={80}
                  onChange={(e) => {
                    e.stopPropagation()
                    setSearch(e.target.value)
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                      e.preventDefault()
                      setKeyword(search.trim())
                    }
                  }}
                />
              </label>
              <button type="button" onClick={() => setKeyword(search.trim())}>
                搜索
              </button>
            </div>
            {open &&
              (q.isPending ? (
                <p role="status">正在加载学生…</p>
              ) : q.isError ? (
                <p role="alert">
                  加载失败{' '}
                  <button type="button" onClick={() => void q.refetch()}>
                    重试
                  </button>
                </p>
              ) : q.data.length === 0 ? (
                <p role="status">
                  {keyword ? '没有匹配的学生，请更换搜索条件。' : '当前范围没有可选学生。'}
                </p>
              ) : (
                <ul className="people">
                  {q.data.map((o) => (
                    <li key={o.id}>
                      <button
                        type="button"
                        aria-pressed={value === o.id}
                        onClick={() => {
                          setSelected({ [o.id]: o })
                          onChange(o.id, o)
                          onOption?.(o)
                          close()
                        }}
                      >
                        {o.label}
                      </button>
                    </li>
                  ))}
                </ul>
              ))}
          </Sheet>
        )}
      </div>
    )
  }
  return (
    <>
      <Picker
        label={label}
        value={value}
        path={params.kind === 'classes' ? classPath : undefined}
        items={params.kind === 'classes' ? (q.data ?? []) : (visible ?? [])}
        optional={!required}
        placeholder={
          (value && preserved?.label) ||
          (!enabled
            ? '请先选择上级范围'
            : q.isPending
              ? '正在加载…'
              : q.isError
                ? '加载失败'
                : '请选择')
        }
        disabled={!enabled || q.isPending || q.isError}
        change={(chosen) => {
          onPick()
          if (chosen) setSelected((previous) => ({ ...previous, [chosen.id]: chosen }))
          onChange(chosen?.id ?? '', chosen)
          onOption?.(chosen)
        }}
      />
      {q.isError && (
        <span className="error">
          加载失败{' '}
          <button type="button" onClick={() => void q.refetch()}>
            重试
          </button>
        </span>
      )}
      {enabled && q.isSuccess && q.data.length === 0 && <small>当前范围没有可选项</small>}
    </>
  )
}
