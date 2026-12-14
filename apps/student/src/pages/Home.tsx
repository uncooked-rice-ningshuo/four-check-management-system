import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Icon } from "../shared/Icon";
import styles from "./portal.module.css";
import { currentWeek } from "./week";

export function Home() {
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
            <span>{today.toLocaleDateString("zh-CN", { weekday: "long" })}</span>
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
          <h2>账号服务</h2>
          <div className={styles.group}>
            <Link className={styles.row} to="/change-password">
              <Icon name="lock" />
              修改密码
              <Icon name="next" />
            </Link>
            <details>
              <summary className={styles.row}>
                <Icon name="devices" />
                可以同时登录几台设备？
                <Icon name="next" />
              </summary>
              <p>
                最多保留两个登录会话。第三次独立登录时，最久未使用的会话会退出。
              </p>
            </details>
            <details>
              <summary className={styles.row}>
                <Icon name="shield" />
                发现账号异常怎么办？
                <Icon name="next" />
              </summary>
              <p>请立即联系学院管理员停用账号，线下核验身份后重置密码。</p>
            </details>
          </div>
        </div>
      </div>
    </section>
  );
}
