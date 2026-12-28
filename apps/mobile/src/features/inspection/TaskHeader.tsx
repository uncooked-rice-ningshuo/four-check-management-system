import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { Icon } from '../../shared/Icon'
import { PageHeader } from '../../shared/PageHeader'
import { ConfirmSheet } from '../../shared/Sheet'
import type { useReturnFocus } from '../../shared/useReturnFocus'
import type { InspectionType } from './Entry'
import { quickActions } from './quickActions'

export function TaskHeader({
  type,
  mode,
  selected,
  disabled,
  onBack,
  rememberEntry,
}: {
  type: InspectionType
  mode?: 'records' | 'submit' | 'submissions'
  selected: number
  disabled: boolean
  onBack: () => void
  rememberEntry: ReturnType<ReturnType<typeof useReturnFocus>>
}) {
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const [destination, setDestination] = useState('')
  const tasks = quickActions.filter((a) => a.path !== 'new' && type[a.permission])
  const base = '/types/' + encodeURIComponent(type.code)
  function leave(path: string) {
    if (path === 'work') onBack()
    else if (path === 'new') {
      rememberEntry.onClickCapture()
      navigate(base + '/new', { state: { returnTo: pathname } })
    } else navigate(path === tasks[0]?.path ? base : base + '/' + path, { replace: true })
  }
  function switchTask(path: string) {
    if (path === mode) return
    if (selected) setDestination(path)
    else leave(path)
  }
  return (
    <>
      <PageHeader
        title={type.name}
        backLabel="返回工作台"
        onBack={() => switchTask('work')}
        disabled={disabled}
        action={
          type.canEnter && (
            <button
              className="entry-link"
              aria-label="录入记录"
              disabled={disabled}
              data-return-key={rememberEntry['data-return-key']}
              onClick={() => switchTask('new')}
            >
              <Icon name="edit" />
              录入
            </button>
          )
        }
      />
      {tasks.length > 0 && (
        <nav className="task-tabs" aria-label="记录和送审">
          {tasks.map((task) => (
            <button
              key={task.path}
              disabled={disabled}
              aria-current={mode === task.path ? 'page' : undefined}
              onClick={() => switchTask(task.path)}
            >
              {task.label}
            </button>
          ))}
        </nav>
      )}
      {destination && (
        <ConfirmSheet
          title="离开待提交？"
          message={'离开会取消已勾选的 ' + selected + ' 条记录，记录本身会保留。'}
          action="确认离开"
          cancel={() => setDestination('')}
          confirm={() => leave(destination)}
        />
      )}
    </>
  )
}
