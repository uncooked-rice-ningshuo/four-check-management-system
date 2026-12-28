import { recordRoute } from '@four-check/http-client'
import { safeReturnTo } from "../features/auth/returnTo";
import { showStudentNavigation } from "./navigation";
import { Icon } from "../shared/Icon";
import { useEffect, useState } from "react";
import {
  Navigate,
  NavLink,
  Route,
  Routes,
  useLocation,
} from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { recoveryPhase } from "../features/auth/recovery";
import {
  clearSession,
  hasSession,
  mustChangePassword,
  onSessionChanged,
  refresh,
} from "../features/auth/api";
import { Credentials } from "../pages/Credentials";
import { Records } from "../pages/Records";
import { Documents } from "../pages/Documents";
import { Home } from "../pages/Home";
import { Account } from "../pages/Account";

export function App() {
  const [phase, setPhase] = useState<
    "loading" | ReturnType<typeof recoveryPhase>
  >("loading");
  const [, render] = useState(0);
  const client = useQueryClient();
  const location = useLocation();
  useEffect(() => { recordRoute(location.pathname) }, [location.pathname]);
  useEffect(() => {
    const stop = onSessionChanged(() => {
      client.clear();
      render((n) => n + 1);
    });
    return stop;
  }, [client]);
  useEffect(() => {
    if (phase !== "loading") return;
    let active = true;
    void refresh().then(
      () => {
        if (active) setPhase("ready");
      },
      (error: unknown) => {
        if (active) setPhase(recoveryPhase(error));
      },
    );
    return () => {
      active = false;
    };
  }, [phase]);
  const retry = () => {
    setPhase("loading");
  };
  const isPublic = /^\/(?:public\/)?(?:reports|disciplines)(?:\/|$)/i.test(location.pathname) || location.pathname === "/";
  if (phase === "loading" && !isPublic)
    return (
      <main>
        <p role="status">正在恢复登录状态…</p>
      </main>
    );
  if (phase === "failed" && !isPublic && !showStudentNavigation(location.pathname, false))
    return (
      <main>
        <section className="panel">
          <h1>暂时无法恢复登录</h1>
          <p role="alert">请稍后重试，或重新登录。</p>
          <div className="actions">
            <button type="button" onClick={retry}>
              重试
            </button>
            <button
              type="button"
              onClick={() => {
                clearSession();
                setPhase("ready");
              }}
            >
              前往登录
            </button>
          </div>
        </section>
      </main>
    );
  const unavailable = phase === "unavailable" ? retry : undefined;
  const logged = hasSession();
  const forced = mustChangePassword();
  const inPortal = showStudentNavigation(location.pathname, forced);
  const changing = /^\/change-password\/?$/i.test(location.pathname) && logged;
  const documents = /^\/(?:public\/)?(?:reports|disciplines|my-disciplines)(?:\/|$)/i.test(location.pathname);
  const records =
    /^\/records\/?$/i.test(location.pathname) && logged && !forced;
  return (
    <main className={changing || records || documents || inPortal ? "portal" : undefined}>
      {inPortal && (
        <nav className="student-nav" aria-label="学生导航">
          <NavLink to="/" end aria-label="首页">
            <Icon name="home" />
            <span>首页</span>
          </NavLink>
          <NavLink to="/me" aria-label="我的">
            <Icon name="person" />
            <span>我的</span>
          </NavLink>
        </nav>
      )}
      <Routes>
        <Route path="/public/reports/:id?" element={<Documents kind="reports" />} />
        <Route path="/public/disciplines/:id?" element={<Documents kind="disciplines" />} />
        <Route path="/reports/:id?" element={<Documents kind="reports" />} />
        <Route path="/disciplines/:id?" element={<Documents kind="disciplines" />} />
        <Route path="/my-disciplines/:id?" element={logged && !forced ? <Documents kind="my-disciplines" /> : <Navigate to={forced ? "/change-password" : "/login"} state={{ returnTo: location.pathname + location.search }} replace />} />
        <Route
          path="/records"
          element={
            records ? (
              <Records />
            ) : (
              <Navigate to={forced ? "/change-password" : "/login"} state={{ returnTo: location.pathname + location.search }} replace />
            )
          }
        />
        <Route
          path="/"
          element={
            forced ? (
              <Navigate to="/change-password" replace />
            ) : (
              <Home recovering={phase === "loading"} />
            )
          }
        />
        <Route
          path="/login"
          element={
            logged ? (
              <Navigate to={forced ? "/change-password" : safeReturnTo(location.state)} state={location.state} replace />
            ) : (
              <Credentials
                key="login"
                mode="login"
                retryService={unavailable}
              />
            )
          }
        />
        <Route
          path="/activate"
          element={
            logged ? (
              <Navigate to={forced ? "/change-password" : safeReturnTo(location.state)} state={location.state} replace />
            ) : (
              <Credentials
                key="activate"
                mode="activate"
                retryService={unavailable}
              />
            )
          }
        />
        <Route
          path="/me"
          element={
            forced ? (
              <Navigate to="/change-password" replace />
            ) : (
              <Account logged={logged} />
            )
          }
        />
        <Route
          path="/change-password"
          element={
            logged ? (
              <Credentials key="change" mode="change" forced={forced} />
            ) : (
              <Navigate to="/login" state={location.state} replace />
            )
          }
        />
        <Route
          path="*"
          element={<Navigate to="/" replace />}
        />
      </Routes>
      {!changing && !inPortal && !records && !documents && (
        <footer>
          <Icon name="help" />{" "}
          {logged
            ? "如需重置密码，请联系学院管理员。"
            : "登录遇到问题？请联系学院管理员。"}
        </footer>
      )}
    </main>
  );
}
