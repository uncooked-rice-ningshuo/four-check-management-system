import styles from "./portal.module.css";
import { Icon } from "../shared/Icon";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { logout } from "../features/auth/api";
import { readProfile } from "../features/auth/profile";
import { message } from "../shared/message";

export function Account() {
  const client = useQueryClient(),
    navigate = useNavigate(),
    [error, setError] = useState(""),
    [exiting, setExiting] = useState(false);
  const profile = useQuery({
    queryKey: ["student", "me"],
    queryFn: readProfile,
  });
  async function exit() {
    try {
      setExiting(true);
      await logout();
      client.clear();
      navigate("/login", { replace: true });
    } catch (e) {
      setExiting(false);
      setError(message(e));
    }
  }
  return (
    <section className={styles.page}>
      <h1>个人中心</h1>
      <div className={styles.columns}>
        <div className={styles.identity}>
          {profile.isPending ? (
            <p role="status">正在读取账号信息…</p>
          ) : profile.isError ? (
            <div role="alert">
              <p>{message(profile.error)}</p>
              <button type="button" onClick={() => void profile.refetch()}>
                重试
              </button>
            </div>
          ) : (
            <>
              <div className={styles.person}>
                <span className={styles.avatar}>
                  <Icon name="person" />
                </span>
                <div>
                  <strong>{profile.data.name}</strong>
                  <p>
                    学号 <span>{profile.data.studentNo}</span>
                  </p>
                </div>
              </div>
              <div className={styles.state}>
                账号状态 <span>启用</span>
              </div>
            </>
          )}
        </div>
        <div>
          <h2>账号与安全</h2>
          <div className={styles.group}>
            <Link className={styles.row} to="/change-password">
              <Icon name="lock" />
              修改密码
              <Icon name="next" />
            </Link>
            <details>
              <summary className={styles.row}>
                <Icon name="key" />
                忘记密码怎么办？
                <Icon name="next" />
              </summary>
              <p>
                请联系学院管理员线下核验身份。密码重置后，登录时需先设置新密码。
              </p>
            </details>
          </div>
          {error && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
          <button
            className={styles.logout}
            disabled={exiting}
            type="button"
            onClick={() => void exit()}
          >
            <Icon name="exit" />
            {exiting ? "正在退出…" : "退出登录"}
          </button>
        </div>
      </div>
    </section>
  );
}
