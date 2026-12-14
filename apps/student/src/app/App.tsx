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
import { Home } from "../pages/Home";
import { Account } from "../pages/Account";

export function App() {
  const [phase, setPhase] = useState<
    "loading" | ReturnType<typeof recoveryPhase>
  >("loading");
  const [, render] = useState(0);
  const client = useQueryClient();
  const location = useLocation();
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
  if (phase === "loading")
    return (
      <main>
        <p role="status">正在恢复登录状态…</p>
      </main>
    );
  if (phase === "failed")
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
  const inPortal = showStudentNavigation(location.pathname, logged, forced);
  return (
    <main className={inPortal ? "portal" : undefined}>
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
        <Route
          path="/"
          element={
            !logged ? (
              <Navigate to="/login" replace />
            ) : forced ? (
              <Navigate to="/change-password" replace />
            ) : (
              <Home />
            )
          }
        />
        <Route
          path="/login"
          element={
            logged ? (
              <Navigate to={forced ? "/change-password" : "/"} replace />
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
              <Navigate to={forced ? "/change-password" : "/"} replace />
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
            !logged ? (
              <Navigate to="/login" replace />
            ) : forced ? (
              <Navigate to="/change-password" replace />
            ) : (
              <Account />
            )
          }
        />
        <Route
          path="/change-password"
          element={
            logged ? (
              <Credentials key="change" mode="change" />
            ) : (
              <Navigate to="/login" replace />
            )
          }
        />
        <Route
          path="*"
          element={<Navigate to={logged ? "/" : "/login"} replace />}
        />
      </Routes>
      {!inPortal && (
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
