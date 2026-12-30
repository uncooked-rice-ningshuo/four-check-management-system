import { useState, type ReactNode } from 'react'

type Item = { id: string; label: string }

function isFallbackGroup(label: string): boolean {
  return label === '其他' || label === '其他年级'
}

function gradeSortNumber(label: string): number {
  const digits = label.replace(/[^0-9]/g, '')
  return /^[0-9]{1,9}$/.test(digits) ? Number(digits) : -1
}

/** Collapsed branches do not mount their potentially large child lists. */
export function OptionTree<T extends Item>({
  items,
  path,
  value,
  render,
  searching,
  depth = 0,
}: {
  items: T[]
  path: (item: T) => string[]
  value: string
  render: (item: T) => ReactNode
  searching: boolean
  depth?: number
}) {
  const groups = new Map<string, T[]>()
  for (const item of items) {
    const name = path(item)[0] || '其他'
    const group = groups.get(name) ?? []
    group.push(item)
    groups.set(name, group)
  }
  const entries = [...groups]
  if (depth === 0) {
    // Keep top-level cohorts ordered newest first matching backend mobileClassOrderBySQL
    // (numeric grades descending, non-numeric / fallback "其他" / "其他年级" placed at the bottom),
    // while preserving configured major and class order supplied by the server on deeper levels.
    entries.sort(([a], [b]) => {
      const aFallback = isFallbackGroup(a)
      const bFallback = isFallbackGroup(b)
      if (aFallback !== bFallback) return aFallback ? 1 : -1
      const numDiff = gradeSortNumber(b) - gradeSortNumber(a)
      if (numDiff !== 0) return numDiff
      return b.localeCompare(a, 'zh-CN', { numeric: true })
    })
  }
  return (
    <div className="option-tree">
      {entries.map(([name, rows]) => (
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
                depth={depth + 1}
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
