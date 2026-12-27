import { useEffect, useState } from 'react'
import { Navigate, NavLink, useLocation, useNavigate } from 'react-router-dom'
import type { InspectionType } from '../features/inspection/Entry'
import { Icon, TypeIcon } from '../shared/Icon'
import { PageHeader } from '../shared/PageHeader'
import type { useReturnFocus } from '../shared/useReturnFocus'
import { logout } from '../shared/api/session'
import './portal.css'

export type MobileMe = {
  id: string
  name: string
  systemRole: string
  isSuperAdmin: boolean
  departmentIds: string[]
  types: InspectionType[]
  currentWeek: {
    id: string
    semesterId: string
    weekNo: number
  } | null
}

/** Local calendar only. Never infer an academic week from the device clock. */
function currentWeek(today: Date) {
  const offset = (today.getDay() + 6) % 7
  return Array.from('一二三四五六日', (label, index) => {
    const date = new Date(today)
    date.setDate(today.getDate() + index - offset)
    return { label, day: date.getDate(), current: index === offset }
  })
}

function Calendar({ profile }: { profile: MobileMe }) {
  const [today, setToday] = useState(() => new Date())
  useEffect(() => {
    const update = () => setToday(new Date())
    const midnight = new Date(today)
    midnight.setHours(24, 0, 0, 0)
    const timer = window.setTimeout(update, Math.max(0, midnight.getTime() - Date.now()))
    document.addEventListener('visibilitychange', update)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [today])

  return (
    <section className="today">
      <p>{profile.name}，你好</p>
      <h2>
        {today.toLocaleDateString('zh-CN', { month: 'long', day: 'numeric' })}{' '}
        <span>{today.toLocaleDateString('zh-CN', { weekday: 'long' })}</span>
      </h2>
      <p>
        {profile.currentWeek
          ? '教学周 · 第 ' + profile.currentWeek.weekNo + ' 周'
          : '当前教学周未设置'}
      </p>
      <ol aria-label="本周日期">
        {currentWeek(today).map(({ label, day, current }) => (
          <li key={label} aria-current={current ? 'date' : undefined}>
            <span>{label}</span>
            <strong>{day}</strong>
          </li>
        ))}
      </ol>
    </section>
  )
}

function Account({ profile }: { profile: MobileMe }) {
  const role =
    profile.isSuperAdmin || profile.systemRole === 'SUPER_ADMIN'
      ? '超级管理员'
      : profile.systemRole === 'ADMIN'
        ? '管理员'
        : '普通成员'
  return (
    <section className="panel account">
      <h2>
        <Icon name="person" />
        {profile.name}
      </h2>
      <dl>
        <div>
          <dt>系统身份</dt>
          <dd>{role}</dd>
        </div>
        <div>
          <dt>所属部门</dt>
          <dd>{profile.departmentIds.length ? profile.departmentIds.length + ' 个' : '未关联'}</dd>
        </div>
        <div>
          <dt>可用检查类型</dt>
          <dd>{profile.types.length} 类</dd>
        </div>
      </dl>
    </section>
  )
}

export function Portal({
  profile,
  error,
  retry,
  remember,
}: {
  remember: ReturnType<typeof useReturnFocus>
  profile?: MobileMe
  error: string
  retry: () => void
}) {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const path = pathname.replace(/\/+$/, '') || '/'

  const [failure, setFailure] = useState(false)
  const title =
    path === '/' ? '移动办公' : path === '/work' ? '工作台' : path === '/me' ? '个人中心' : ''

  if (path.startsWith('/quick/')) return <Navigate replace to="/work" />
  if (!title && !profile && !error)
    return (
      <main className="office">
        <p role="status">正在加载工作范围…</p>
      </main>
    )
  if (!title)
    return (
      <main className="office">
        <PageHeader title="页面不可用" backLabel="返回工作台" onBack={() => navigate('/work')} />
        {error ? (
          <section className="panel">
            <p role="alert">{error}</p>
            <button onClick={retry}>重试</button>
          </section>
        ) : (
          <p>页面不存在或当前没有权限。</p>
        )}
      </main>
    )
  const available = profile?.types ?? []
  return (
    <main className="office portal">
      <h1>{title}</h1>
      {error ? (
        <section className="panel">
          <p role="alert">{error}</p>
          <button onClick={retry}>重试</button>
        </section>
      ) : !profile ? (
        <p role="status">正在加载工作范围…</p>
      ) : path === '/' ? (
        <>
          <Calendar profile={profile} />
          {available.length ? (
            <button
              className="module-entry"
              {...remember('daily')}
              onClick={() => navigate('/work')}
            >
              <TypeIcon />
              <span>
                <strong>日常检查</strong>
                <span>{'共 ' + available.length + ' 类检查'}</span>
              </span>
              <Icon name="next" />
            </button>
          ) : (
            <p className="panel">暂无可用功能，请联系管理员核对授权。</p>
          )}
        </>
      ) : path === '/me' ? (
        <Account profile={profile} />
      ) : (
        <section>
          <h2>日常检查</h2>
          {!available.length ? (
            <p className="panel">当前没有可用的检查类型，请联系管理员核对授权。</p>
          ) : (
            <ul className="apps catalog panel">
              {available.map((t) => (
                <li key={t.id}>
                  <button
                    {...remember(t.code)}
                    onClick={() => navigate('/types/' + encodeURIComponent(t.code))}
                  >
                    <TypeIcon code={t.code} />
                    <strong>{t.name}</strong>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
      {path === '/me' && (
        <>
          {failure && <p role="alert">退出失败，请检查网络后重试。</p>}
          <button className="logout" onClick={() => void logout().catch(() => setFailure(true))}>
            <Icon name="exit" />
            退出登录
          </button>
        </>
      )}

      <nav className="office-nav" aria-label="移动办公">
        <NavLink end to="/" aria-label="首页">
          <Icon name="home" />
          <span>首页</span>
        </NavLink>
        <NavLink to="/work" aria-label="工作台">
          <Icon name="work" />
          <span>工作台</span>
        </NavLink>
        <NavLink to="/me" aria-label="我的">
          <Icon name="person" />
          <span>我的</span>
        </NavLink>
      </nav>
    </main>
  )
}
