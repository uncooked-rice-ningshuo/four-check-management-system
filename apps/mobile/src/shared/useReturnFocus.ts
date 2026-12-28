import { useLayoutEffect, useRef } from 'react'

// Keep only transient navigation positions. Nested edits can return to a
// detail view before the detail view returns to the list.
export function useReturnFocus(screen: string) {
  const positions = useRef(new Map<string, { key: string; top: number }>())
  useLayoutEffect(() => {
    const saved = positions.current.get(screen)
    positions.current.delete(screen)
    if (!saved) {
      if (screen.startsWith('/')) window.scrollTo(0, 0)
      return
    }
    const trigger = document.querySelector<HTMLButtonElement>(
      '[data-return-key="' + CSS.escape(saved.key) + '"]',
    )
    if (!trigger || trigger.closest('[hidden]')) return
    window.scrollTo(0, saved.top)
    trigger.focus({ preventScroll: true })
    const bounds = trigger.getBoundingClientRect()
    if (bounds.top < 0 || bounds.bottom > window.innerHeight)
      trigger.scrollIntoView({ block: 'center' })
  }, [screen])
  return (key: string) => ({
    'data-return-key': key,
    onClickCapture: () => positions.current.set(screen, { key, top: window.scrollY }),
  })
}
