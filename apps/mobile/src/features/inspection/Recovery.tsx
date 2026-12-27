import { ConfirmSheet } from '../../shared/Sheet'
import { useState, useContext } from 'react'
import type { Receipt } from '../operations/operation'
import { bindOperation, type Operation } from '../operations/operation'

import { RecoveryNotice } from './recoveryNotice'

export function Recovery({
  operation,
  onDone,
}: {
  operation: Operation
  onDone: (receipt: Receipt) => void
}) {
  const [confirming, setConfirming] = useState(false)
  const announce = useContext(RecoveryNotice)
  const [busy, setBusy] = useState(false),
    [message, setMessage] = useState('结果尚未确认，请查询或安全重试。')
  async function act(action: 'query' | 'execute' | 'resolve') {
    setBusy(true)
    try {
      const result = await bindOperation(operation)[action]()
      if (result) {
        announce(result.outcome)
        onDone(result)
      } else setMessage('尚未查到结果，原请求仍可能生效。请继续查询、重试或明确结束。')
    } catch {
      setMessage('结果仍未确认，请检查网络后再次查询。')
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="panel" role="alert">
      {confirming && (
        <ConfirmSheet
          title="结束未确认操作？"
          message="若操作已经生效，将返回已生效结果。未生效时才允许修改后重试。"
          action="确认结束"
          cancel={() => setConfirming(false)}
          confirm={() => {
            setConfirming(false)
            void act('resolve')
          }}
        />
      )}
      <h2>操作结果待确认</h2>
      <p>{message}</p>
      <div className="actions">
        <button disabled={busy} onClick={() => void act('query')}>
          查询结果
        </button>
        <button disabled={busy} onClick={() => void act('execute')}>
          安全重试
        </button>
        <button disabled={busy} onClick={() => setConfirming(true)}>
          结束未确认操作
        </button>
      </div>
    </section>
  )
}
