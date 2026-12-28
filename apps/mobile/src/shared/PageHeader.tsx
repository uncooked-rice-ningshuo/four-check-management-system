import { type ReactNode, useLayoutEffect, useRef } from 'react'
import { Icon } from './Icon'

/** 返回目标由当前任务指定，深链进入时也能回到对应列表。 */
export function PageHeader({
  action,
  title,
  backLabel,
  onBack,
  disabled = false,
}: {
  action?: ReactNode
  title: string
  backLabel: string
  onBack: () => void
  disabled?: boolean
}) {
  const heading = useRef<HTMLHeadingElement>(null)
  useLayoutEffect(() => {
    if (!heading.current?.closest('[hidden]')) {
      window.scrollTo(0, 0)
      heading.current?.focus({ preventScroll: true })
    }
  }, [title])
  return (
    <header className={action ? 'page-bar with-action' : 'page-bar'}>
      <button type="button" aria-label={backLabel} onClick={onBack} disabled={disabled}>
        <Icon name="next" />
      </button>
      <h1 ref={heading} tabIndex={-1}>
        {title}
      </h1>
      {action}
    </header>
  )
}
