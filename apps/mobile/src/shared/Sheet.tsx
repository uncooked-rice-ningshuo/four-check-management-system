import { useId, useLayoutEffect, useRef, type ReactNode } from 'react'
import { Icon } from './Icon'
import './sheet.css'

/** Mount only while open. The native dialog handles focus return and Escape. */
export function Sheet({
  title,
  close,
  children,
  footer,
  closeLabel = '关闭',
}: {
  title: string
  close: () => void
  children: ReactNode
  footer?: ReactNode
  closeLabel?: string
}) {
  const id = useId()
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    dialog.showModal()
    const viewport = window.visualViewport
    const adjust = () => {
      if (!viewport || viewport.scale !== 1) return
      dialog.style.setProperty('--available-height', viewport.height + 'px')
      dialog.style.bottom =
        Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop) + 'px'
    }
    adjust()
    viewport?.addEventListener('resize', adjust)
    viewport?.addEventListener('scroll', adjust)
    return () => {
      viewport?.removeEventListener('resize', adjust)
      viewport?.removeEventListener('scroll', adjust)
      dialog.close()
    }
  }, [])
  return (
    <dialog
      className="sheet"
      ref={ref}
      aria-labelledby={id}
      onChange={(e) => e.stopPropagation()}
      onCancel={(e) => {
        // React propagates a nested picker’s cancel to the enclosing filter dialog.
        e.stopPropagation()
        e.preventDefault()
        close()
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget && e.clientY < e.currentTarget.getBoundingClientRect().top)
          close()
      }}
    >
      <header>
        <h2 id={id}>{title}</h2>
        <button type="button" aria-label={closeLabel} onClick={close}>
          <Icon name="close" />
        </button>
      </header>
      <div className="sheet-body">{children}</div>
      {footer && <footer>{footer}</footer>}
    </dialog>
  )
}

export function ConfirmSheet({
  title,
  message,
  action,
  cancel,
  confirm,
}: {
  title: string
  message: string
  action: string
  cancel: () => void
  confirm: () => void
}) {
  return (
    <Sheet
      title={title}
      close={cancel}
      footer={
        <>
          <button type="button" onClick={cancel}>
            取消
          </button>
          <button type="button" className="primary" onClick={confirm}>
            {action}
          </button>
        </>
      }
    >
      <p>{message}</p>
    </Sheet>
  )
}
