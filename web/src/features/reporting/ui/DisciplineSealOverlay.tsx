import { useRef, useState } from 'react'
import disciplineSealUrl from '../../../assets/discipline_seal.png'

export type DisciplineSealConfig = {
  xMm: number
  yMm: number
  sizeMm: number
}

export const PX_PER_MM = 96 / 25.4
export const DEFAULT_SEAL_SIZE_MM = 42

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value))

export function normalizeSeal(raw: unknown): DisciplineSealConfig | null {
  if (!raw || typeof raw !== 'object') return null
  const record = raw as Record<string, unknown>
  const xMm = Number(record.xMm)
  const yMm = Number(record.yMm)
  const sizeMm = Number(record.sizeMm)
  if (!Number.isFinite(xMm) || !Number.isFinite(yMm) || !Number.isFinite(sizeMm)) return null
  return {
    xMm: clamp(Math.round(xMm), -50, 210),
    yMm: clamp(Math.round(yMm), -280, 280),
    sizeMm: clamp(Math.round(sizeMm), 20, 80),
  }
}

export function DisciplineSealOverlay({
  seal,
  anchorLeft,
  anchorTop,
  scale,
  readOnly,
  onChange,
  onRemove,
}: {
  seal: DisciplineSealConfig
  anchorLeft: number
  anchorTop: number
  scale: number
  readOnly: boolean
  onChange: (next: DisciplineSealConfig) => void
  onRemove: () => void
}) {
  const [live, setLive] = useState<DisciplineSealConfig | null>(null)
  const [mode, setMode] = useState<'drag' | 'resize' | null>(null)
  const gesture = useRef<{ startX: number; startY: number; initial: DisciplineSealConfig; current: DisciplineSealConfig } | null>(null)

  const active = live ?? seal
  const leftPx = anchorLeft + active.xMm * PX_PER_MM
  const topPx = anchorTop + active.yMm * PX_PER_MM
  const sizePx = active.sizeMm * PX_PER_MM
  const zoomFactor = Math.max(0.25, scale / 100)

  function beginDrag(event: React.PointerEvent<HTMLDivElement>) {
    if (readOnly || event.button !== 0) return
    event.preventDefault()
    event.stopPropagation()
    event.currentTarget.setPointerCapture(event.pointerId)
    gesture.current = { startX: event.clientX, startY: event.clientY, initial: seal, current: seal }
    setMode('drag')
    setLive(seal)
  }

  function moveDrag(event: React.PointerEvent<HTMLDivElement>) {
    if (mode !== 'drag' || !gesture.current) return
    const dxMm = Math.round((event.clientX - gesture.current.startX) / (zoomFactor * PX_PER_MM))
    const dyMm = Math.round((event.clientY - gesture.current.startY) / (zoomFactor * PX_PER_MM))
    const next: DisciplineSealConfig = {
      ...gesture.current.initial,
      xMm: clamp(gesture.current.initial.xMm + dxMm, -50, 210),
      yMm: clamp(gesture.current.initial.yMm + dyMm, -280, 280),
    }
    gesture.current.current = next
    setLive(next)
  }

  function endGesture(event: React.PointerEvent<HTMLElement>) {
    if (!gesture.current) return
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId)
    }
    const finalSeal = gesture.current.current
    const initialSeal = gesture.current.initial
    gesture.current = null
    setMode(null)
    setLive(null)
    if (finalSeal.xMm !== initialSeal.xMm || finalSeal.yMm !== initialSeal.yMm || finalSeal.sizeMm !== initialSeal.sizeMm) {
      onChange(finalSeal)
    }
  }

  function beginResize(event: React.PointerEvent<HTMLButtonElement>) {
    if (readOnly || event.button !== 0) return
    event.preventDefault()
    event.stopPropagation()
    event.currentTarget.setPointerCapture(event.pointerId)
    gesture.current = { startX: event.clientX, startY: event.clientY, initial: seal, current: seal }
    setMode('resize')
    setLive(seal)
  }

  function moveResize(event: React.PointerEvent<HTMLButtonElement>) {
    if (mode !== 'resize' || !gesture.current) return
    const deltaPx = Math.max(event.clientX - gesture.current.startX, event.clientY - gesture.current.startY)
    const deltaMm = Math.round(deltaPx / (zoomFactor * PX_PER_MM))
    const next: DisciplineSealConfig = {
      ...gesture.current.initial,
      sizeMm: clamp(gesture.current.initial.sizeMm + deltaMm, 20, 80),
    }
    gesture.current.current = next
    setLive(next)
  }

  return (
    <div
      className={`word-seal-overlay${readOnly ? ' is-readonly' : ' is-editable'}${mode ? ' is-active' : ''}`}
      style={{ left: leftPx, top: topPx, width: sizePx, height: sizePx }}
      aria-label={readOnly ? '电子公章' : '电子公章（可拖拽调整位置）'}
      onPointerDown={beginDrag}
      onPointerMove={moveDrag}
      onPointerUp={endGesture}
      onPointerCancel={endGesture}
    >
      <img src={disciplineSealUrl} alt="电子公章" draggable={false} className="word-seal-image" />
      {!readOnly && (
        <>
          <button
            type="button"
            className="word-seal-remove"
            aria-label="移除公章"
            title="移除公章"
            onPointerDown={event => event.stopPropagation()}
            onClick={event => {
              event.stopPropagation()
              onRemove()
            }}
          >
            ×
          </button>
          <button
            type="button"
            className="word-seal-resize"
            aria-label="缩放公章大小"
            title="拖拽缩放公章大小"
            onPointerDown={beginResize}
            onPointerMove={moveResize}
            onPointerUp={endGesture}
            onPointerCancel={endGesture}
          />
          <span className="word-seal-badge">
            {active.sizeMm}mm{mode ? ` · X ${active.xMm} / Y ${active.yMm}` : ''}
          </span>
        </>
      )}
    </div>
  )
}
