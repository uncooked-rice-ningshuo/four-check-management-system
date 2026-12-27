import { ConfirmSheet, Sheet } from '../shared/Sheet'
import { useReturnFocus } from '../shared/useReturnFocus'
import { Campus } from '../shared/Campus'
import { Icon } from '../shared/Icon'
import { PageHeader } from '../shared/PageHeader'
import { useId, useEffect, useState, useSyncExternalStore, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker, useLocation, useNavigate } from 'react-router-dom'
import { ApiError } from '@four-check/http-client'
import {
  changePassword,
  currentIdentity,
  login,
  logout,
  refresh,
  request,
  subscribe,
} from '../shared/api/session'
import { Entry } from '../features/inspection/Entry'
import { outstanding, forget, subscribePending } from '../features/operations/pending'
import { entryIsDirty, operationIsWorking } from '../features/inspection/navigationGuard'
import { RecoveryNotice } from '../features/inspection/recoveryNotice'
import { Recovery } from '../features/inspection/Recovery'
import { record as validateRecord } from '../features/inspection/validate'
import { Lists } from '../features/inspection/Lists'
import { TaskHeader } from '../features/inspection/TaskHeader'
import { quickActions } from '../features/inspection/quickActions'
import { Portal, type MobileMe } from '../pages/Portal'
async function getMobileMe(): Promise<MobileMe> {
  const value = await request<MobileMe>('/me')
  if (
    !value ||
    typeof value.id !== 'string' ||
    typeof value.name !== 'string' ||
    typeof value.systemRole !== 'string' ||
    typeof value.isSuperAdmin !== 'boolean' ||
    !Array.isArray(value.departmentIds) ||
    !value.departmentIds.every((id) => typeof id === 'string') ||
    !Array.isArray(value.types) ||
    !value.types.every(
      (t) =>
        t &&
        typeof t.id === 'string' &&
        typeof t.code === 'string' &&
        typeof t.name === 'string' &&
        typeof t.canEnter === 'boolean' &&
        typeof t.canView === 'boolean' &&
        typeof t.canSubmit === 'boolean' &&
        typeof t.canReadBatches === 'boolean',
    ) ||
    !(
      value.currentWeek === null ||
      (value.currentWeek &&
        typeof value.currentWeek.id === 'string' &&
        typeof value.currentWeek.semesterId === 'string' &&
        typeof value.currentWeek.weekNo === 'number')
    )
  )
    throw new ApiError(502, 'INVALID_RESPONSE', '工作范围数据不完整，请重试。')
  return { ...value, types: value.types.filter((t) => quickActions.some((a) => t[a.permission])) }
}
function errorMessage(error: unknown) {
  return error instanceof ApiError ? error.message : '网络暂时不可用，请检查连接后重试。'
}
function PasswordField({
  label,
  value,
  onChange,
  current = false,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  current?: boolean
}) {
  const [visible, setVisible] = useState(false)
  const id = useId()
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <div className="auth-control">
        <Icon name="lock" />
        <input
          id={id}
          type={visible ? 'text' : 'password'}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          autoComplete={current ? 'current-password' : 'new-password'}
          placeholder={label === '确认新密码' ? '请再次输入新密码' : '请输入' + label}
          required
        />
        <button
          type="button"
          aria-label={(visible ? '隐藏' : '显示') + label}
          onClick={() => setVisible(!visible)}
        >
          <Icon name={visible ? 'hidden' : 'eye'} />
        </button>
      </div>
    </div>
  )
}
function Credentials({ changing }: { changing: boolean }) {
  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit(event: FormEvent) {
    event.preventDefault()
    if (changing && newPassword !== confirm) {
      setError('两次输入的新密码不一致。')
      return
    }
    setBusy(true)
    setError('')
    try {
      if (changing) await changePassword(password, newPassword)
      else await login(account, password)
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className={changing ? 'auth changing' : 'auth'}>
      <Campus />
      <main>
        <section>
          <h1>{changing ? '修改初始密码' : '移动办公登录'}</h1>
          <p className="intro">
            {changing ? '完成密码修改后，请重新登录。' : '请使用管理端账号和密码登录。'}
          </p>
          <form onSubmit={submit}>
            {!changing && (
              <div>
                <label htmlFor="account">账号</label>
                <div className="auth-control">
                  <Icon name="person" />
                  <input
                    id="account"
                    value={account}
                    onChange={(e) => setAccount(e.target.value)}
                    autoComplete="username"
                    autoCapitalize="none"
                    spellCheck={false}
                    placeholder="请输入账号"
                    required
                  />
                </div>
              </div>
            )}
            <PasswordField
              label={changing ? '当前密码' : '密码'}
              value={password}
              onChange={setPassword}
              current
            />
            {changing && (
              <>
                <PasswordField label="新密码" value={newPassword} onChange={setNewPassword} />
                <PasswordField label="确认新密码" value={confirm} onChange={setConfirm} />
              </>
            )}
            {error && (
              <p role="alert" className="error">
                {error}
              </p>
            )}
            <button className="primary" disabled={busy}>
              {busy ? '处理中…' : changing ? '保存密码' : '登录'}
              {!busy && <Icon name="arrow" />}
            </button>
          </form>
          {changing && (
            <button
              disabled={busy}
              type="button"
              onClick={() => {
                setBusy(true)
                void logout()
                  .catch((e) => setError(errorMessage(e)))
                  .finally(() => setBusy(false))
              }}
            >
              退出并切换账号
            </button>
          )}
        </section>
        {!changing && (
          <footer>
            <Icon name="help" />
            登录遇到问题？请联系学院管理员。
          </footer>
        )}
      </main>
    </div>
  )
}
function Home() {
  const [notice, setNotice] = useState('')
  const me = useQuery({ queryKey: ['mobile-me'], queryFn: getMobileMe })
  // Keep the form and its recovery controls mounted while a write is
  // unresolved, even if capability refresh disables its entry point.
  const active = useSyncExternalStore(subscribePending, outstanding)
  const [lastScope, setLastScope] = useState(me.data)
  if (!active && me.data !== lastScope) setLastScope(me.data)
  const currentScope = active ? lastScope : me.data
  const [editEpoch, setEditEpoch] = useState(0)
  const location = useLocation(),
    navigate = useNavigate()
  const returnFocus = useReturnFocus(location.pathname)
  const parts = location.pathname.split('/').filter(Boolean)
  const type =
    parts[0] === 'types' ? currentScope?.types.find((item) => item.code === parts[1]) : undefined
  const firstTask = type && quickActions.find((a) => a.path !== 'new' && type[a.permission])
  const page = parts[2] || firstTask?.path || 'type'
  const listMode = page === 'records' || page === 'submit' || page === 'submissions' ? page : null
  const recordId = parts[3] === 'record' ? parts[4] : undefined
  const listAllowed =
    !!type &&
    !!listMode &&
    (listMode === 'records'
      ? type.canView
      : listMode === 'submit'
        ? type.canSubmit
        : type.canReadBatches)
  const editing = useQuery({
    queryKey: ['mobile-record-edit', recordId, location.key],
    gcTime: 0,
    queryFn: async () =>
      validateRecord(
        await request<unknown>(`/inspections/${encodeURIComponent(recordId ?? '')}/edit-options`),
        true,
      ),
    enabled: !!recordId && listAllowed,
  })
  if (type && currentScope) {
    const base = `/types/${encodeURIComponent(type.code)}`
    const backToTasks = () => {
      const origin = location.state?.returnTo
      const permitted =
        page === 'new' &&
        quickActions.some(
          (a) => a.path !== 'new' && type[a.permission] && origin === base + '/' + a.path,
        )
      navigate(permitted ? origin : base)
    }

    return (
      <main className="office">
        {notice && (
          <div className="notice" role="status">
            {notice} <button onClick={() => setNotice('')}>知道了</button>
          </div>
        )}
        <RecoveryNotice.Provider
          value={(outcome) =>
            setNotice(outcome === 'APPLIED' ? '原操作已生效。' : '原操作未执行。')
          }
        >
          {page !== 'type' && (page === 'new' ? !type.canEnter : !listAllowed) && (
            <>
              <PageHeader title={type.name} backLabel="返回检查类型" onBack={backToTasks} />
              <section className="panel">
                <p>
                  {page === 'new'
                    ? '当前没有录入权限。'
                    : listMode
                      ? '当前没有此操作的权限，请到管理网页核对。'
                      : '该页面不可用。'}
                </p>
              </section>
            </>
          )}
          {page === 'type' && type.canEnter && (
            <TaskHeader
              type={type}
              disabled={false}
              selected={0}
              onBack={() => navigate('/work')}
              rememberEntry={returnFocus('task-new')}
            />
          )}
          {listMode && listAllowed && (
            <div hidden={!!recordId}>
              <Lists
                currentWeek={currentScope.currentWeek}
                key={type.id + ':' + listMode}
                editing={!!recordId}
                type={type}
                mode={listMode}
                rememberEntry={returnFocus('task-new')}
                onBack={() => navigate('/work')}
                onEdit={(r) =>
                  navigate(
                    `${base}/${listMode}/record/${encodeURIComponent(r.id)}${location.search}`,
                  )
                }
              />
            </div>
          )}
          {page === 'new' && type.canEnter && (
            <Entry
              key={type.id + ':new'}
              currentWeek={currentScope.currentWeek}
              type={type}
              isSuperAdmin={currentScope.isSuperAdmin || currentScope.systemRole === 'ADMIN'}
              onView={(id) => navigate(`${base}/records?detail=${encodeURIComponent(id)}`)}
              onBack={backToTasks}
            />
          )}
          {recordId &&
            listAllowed &&
            (editing.isPending ? (
              <p role="status">正在加载记录…</p>
            ) : !editing.data ||
              (editing.isError && !active && !entryIsDirty()) ||
              (!active && (editing.data.inspectionTypeId !== type.id || !editing.data.canEdit)) ? (
              <>
                <PageHeader
                  title="编辑记录"
                  backLabel="返回"
                  onBack={() => navigate(`${base}/${listMode}${location.search}`)}
                />
                <section className="panel">
                  <p role="alert">记录读取失败，请重试。</p>
                  <button onClick={() => void editing.refetch()}>重试</button>
                </section>
              </>
            ) : (
              <Entry
                key={recordId + ':' + editEpoch}
                readFailed={editing.isError}
                reload={async () => {
                  const result = await editing.refetch()
                  if (result.isSuccess) setEditEpoch((n) => n + 1)
                }}
                type={type}
                isSuperAdmin={currentScope.isSuperAdmin || currentScope.systemRole === 'ADMIN'}
                record={editing.data}
                onBack={() => navigate(`${base}/${listMode}${location.search}`)}
              />
            ))}
        </RecoveryNotice.Provider>
      </main>
    )
  }
  return (
    <Portal
      remember={returnFocus}
      profile={me.data}
      error={me.isError ? errorMessage(me.error) : ''}
      retry={() => void me.refetch()}
    />
  )
}
export function App() {
  const [phase, setPhase] = useState<'loading' | 'ready' | 'failed'>('loading')
  const [, rerender] = useState(0)
  const [receiptMessage, setReceiptMessage] = useState('')
  const [recover, setRecover] = useState(false)
  const client = useQueryClient()
  const blocker = useBlocker(() => !!outstanding() || operationIsWorking() || entryIsDirty())
  useEffect(() => {
    if (blocker.state !== 'blocked') return
    if (outstanding() || operationIsWorking()) blocker.reset()
  }, [blocker])
  useEffect(() => {
    const warn = (event: BeforeUnloadEvent) => {
      if (outstanding() || operationIsWorking() || entryIsDirty()) {
        event.preventDefault()
        event.returnValue = ''
      }
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [])
  useEffect(
    () =>
      subscribe(() => {
        if (!currentIdentity() && outstanding()) setRecover(true)
        client.clear()
        rerender((n) => n + 1)
      }),
    [client],
  )
  useEffect(() => {
    if (phase !== 'loading') return
    let active = true
    void refresh().then(
      () => {
        if (active) setPhase('ready')
      },
      (e) => {
        if (active) setPhase(e instanceof ApiError && e.status === 401 ? 'ready' : 'failed')
      },
    )
    return () => {
      active = false
    }
  }, [phase])
  if (phase === 'loading')
    return (
      <main className="office">
        <p role="status">正在恢复登录状态…</p>
      </main>
    )
  if (phase === 'failed')
    return (
      <main className="office">
        <section className="panel">
          <h1>暂时无法恢复登录</h1>
          <p role="alert">请检查网络后重试。</p>
          <button onClick={() => setPhase('loading')}>重试</button>
        </section>
      </main>
    )
  const identity = currentIdentity()
  const pending = outstanding()
  if (recover && identity && !identity.mustChangePassword && pending)
    return (
      <main className="office">
        {identity.id === pending.ownerId ? (
          <>
            <h1>恢复未确认操作</h1>
            <Recovery
              operation={pending.operation}
              onDone={(receipt) => {
                forget(pending.operation)
                setRecover(false)
                rerender((n) => n + 1)
                setReceiptMessage(
                  receipt.outcome === 'APPLIED'
                    ? '原操作已生效，请重新核对记录。'
                    : '原操作未执行，可重新填写。',
                )
              }}
            />
          </>
        ) : (
          <section className="panel">
            <h1>存在另一账号的未确认操作</h1>
            <p>请退出并使用原账号登录，确认操作结果。</p>
            <button onClick={() => void logout()}>退出登录</button>
          </section>
        )}
      </main>
    )
  return !identity ? (
    <Credentials key="login" changing={false} />
  ) : identity.mustChangePassword ? (
    <Credentials key="change" changing />
  ) : (
    <>
      <Home />
      {blocker.state === 'blocked' && !outstanding() && !operationIsWorking() && (
        <div className="office">
          <ConfirmSheet
            title="放弃本次修改？"
            message="当前内容尚未保存，离开后将丢失。"
            action="放弃并离开"
            cancel={blocker.reset}
            confirm={blocker.proceed}
          />
        </div>
      )}
      {receiptMessage && (
        <div className="office">
          <Sheet
            title="操作结果"
            close={() => setReceiptMessage('')}
            footer={
              <button type="button" className="primary" onClick={() => setReceiptMessage('')}>
                知道了
              </button>
            }
          >
            <p>{receiptMessage}</p>
          </Sheet>
        </div>
      )}
    </>
  )
}
