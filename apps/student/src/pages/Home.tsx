import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Dialog } from "@base-ui/react/dialog";
import { hasSession } from "../features/auth/api";

import styles from "./portal.module.css";
import { currentWeek } from "./week";

export function Home({ recovering = false }: { recovering?: boolean }) {
  const navigate = useNavigate();
  const [target, setTarget] = useState("");
  const [today, setToday] = useState(() => new Date());
  useEffect(() => {
    const update = () => setToday(new Date());
    const midnight = new Date(today);
    midnight.setHours(24, 0, 0, 0);
    const timer = window.setTimeout(
      update,
      Math.max(0, midnight.getTime() - Date.now()),
    );
    document.addEventListener("visibilitychange", update);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", update);
    };
  }, [today]);
  return (
    <section className={styles.page}>
      <h1>学生服务</h1>
      <div className={styles.columns}>
        <div className={styles.today}>
          <p>湖南科技大学 · 计算机科学与工程学院</p>
          <h2>
            {today.toLocaleDateString("zh-CN", {
              month: "long",
              day: "numeric",
            })}{" "}
            <span>
              {today.toLocaleDateString("zh-CN", { weekday: "long" })}
            </span>
          </h2>
          <ol aria-label="本周日期">
            {currentWeek(today).map(({ label, day, current }) => (
              <li key={label} aria-current={current ? "date" : undefined}>
                <span>{label}</span>
                <strong>{day}</strong>
              </li>
            ))}
          </ol>
        </div>
        <div>
          <h2>日常管理</h2>
          <div className={styles.grid}>
            {(
              [
                ["通报公示", "/reports", false],
                ["处分公示", "/disciplines", false],
                ["我的通报", "/records", true],
                ["我的处分", "/my-disciplines", true],
              ] as const
            ).map(([label, path, privateEntry]) =>
              privateEntry && !hasSession() ? (
                <button
                  key={String(path)}
                  disabled={recovering}
                  onClick={() => setTarget(String(path))}
                >
                  {label}
                </button>
              ) : (
                <Link key={String(path)} to={String(path)}>
                  {label}
                </Link>
              ),
            )}
          </div>
          <Dialog.Root
            open={!!target}
            onOpenChange={(open) => {
              if (!open) setTarget("");
            }}
          >
            <Dialog.Portal>
              <Dialog.Backdrop className={styles.shade} />
              <Dialog.Popup className={styles.loginDialog}>
                <Dialog.Title>请先登录</Dialog.Title>
                <Dialog.Description>登录后查看个人信息。</Dialog.Description>
                <div>
                  <Dialog.Close>取消</Dialog.Close>
                  <button
                    onClick={() =>
                      navigate("/login", { state: { returnTo: target } })
                    }
                  >
                    去登录
                  </button>
                </div>
              </Dialog.Popup>
            </Dialog.Portal>
          </Dialog.Root>
        </div>
      </div>
    </section>
  );
}
