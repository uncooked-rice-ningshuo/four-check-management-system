import { OptionTree } from './OptionTree'
import { useId, useState } from 'react'
import { Icon } from './Icon'
import { Sheet } from './Sheet'

type Item = { id: string; label: string }
/** Single selection commits on tap. Searching and dismissing do not edit the form. */
export function Picker<T extends Item>({
  label,
  value,
  items,
  change,
  disabled = false,
  placeholder = '请选择',
  optional = false,
  path,
}: {
  label: string
  value: string
  items: T[]
  change: (next?: T) => void
  disabled?: boolean
  placeholder?: string
  optional?: boolean
  path?: (item: T) => string[]
}) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const active = items.find((o) => o.id === value)
  const term = search.trim().toLowerCase()
  const filtered = open
    ? items.filter(
        (o) => !term || [o.label, ...(path?.(o) ?? [])].join(' ').toLowerCase().includes(term),
      )
    : []
  const render = (item: T) => (
    <button
      key={item.id}
      value={item.id}
      type="button"
      aria-pressed={value === item.id}
      onClick={() => choose(item)}
    >
      {path && 'className' in item && typeof item.className === 'string'
        ? item.className
        : item.label}
      {value === item.id && <Icon name="check" />}
    </button>
  )
  function close() {
    setOpen(false)
    setSearch('')
  }
  function choose(item?: T) {
    close()
    if ((item?.id ?? '') !== value) change(item)
  }
  return (
    <div className="choice">
      <label htmlFor={id}>{label}</label>
      <button
        id={id}
        className="person"
        type="button"
        aria-label={'选择' + label}
        aria-describedby={id + '-value'}
        aria-haspopup="dialog"
        aria-expanded={open}
        disabled={disabled}
        onClick={(e) => {
          e.currentTarget.focus()
          setOpen(true)
        }}
      >
        <span id={id + '-value'}>{active?.label || placeholder}</span>
        <Icon name="next" />
      </button>
      {open && (
        <Sheet title={'选择' + label} close={close} closeLabel="取消">
          {(path || items.length > 8) && (
            <input
              type="search"
              placeholder={'搜索' + label}
              aria-label={'搜索' + label}
              value={search}
              onKeyDown={(e) => {
                if (e.key === 'Enter') e.preventDefault()
              }}
              onChange={(e) => setSearch(e.target.value)}
            />
          )}
          <div className="sheet-options">
            {optional && !search && (
              <button type="button" aria-pressed={!value} onClick={() => choose()}>
                不选择
              </button>
            )}
            {path && filtered.length ? (
              <OptionTree
                key={term ? 'search' : 'browse'}
                items={filtered}
                path={path}
                value={value}
                render={render}
                searching={!!term}
              />
            ) : (
              filtered.map(render)
            )}
            {!filtered.length && (
              <p role="status">{search ? '没有匹配的选项' : '当前范围没有可选项'}</p>
            )}
          </div>
        </Sheet>
      )}
    </div>
  )
}
