import { useState, type ReactNode } from 'react'

type Item = { id: string; label: string }
/** Collapsed branches do not mount their potentially large child lists. */
export function OptionTree<T extends Item>({
  items,
  path,
  value,
  render,
  searching,
}: {
  items: T[]
  path: (item: T) => string[]
  value: string
  render: (item: T) => ReactNode
  searching: boolean
}) {
  const groups = new Map<string, T[]>()
  for (const item of items) {
    const name = path(item)[0] || '其他'
    const group = groups.get(name) ?? []
    group.push(item)
    groups.set(name, group)
  }
  return (
    <div className="option-tree">
      {[...groups]
        .sort(([a], [b]) => b.localeCompare(a, 'zh-CN', { numeric: true }))
        .map(([name, rows]) => (
          <Branch
            key={name}
            name={name}
            count={rows.length}
            expanded={searching || groups.size === 1 || rows.some((row) => row.id === value)}
          >
            {() =>
              path(rows[0]).length > 1 ? (
                <OptionTree
                  items={rows}
                  path={(row) => path(row).slice(1)}
                  value={value}
                  render={render}
                  searching={searching}
                />
              ) : (
                rows.map(render)
              )
            }
          </Branch>
        ))}
    </div>
  )
}
function Branch({
  name,
  count,
  expanded,
  children,
}: {
  name: string
  count: number
  expanded: boolean
  children: () => ReactNode
}) {
  const [open, setOpen] = useState(expanded)
  return (
    <details open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {name}
        <small>{count} 个班级</small>
      </summary>
      {open && children()}
    </details>
  )
}
