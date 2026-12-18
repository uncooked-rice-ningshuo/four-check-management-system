import styles from "./portal.module.css";
import { Icon } from "../shared/Icon";
import { useState } from "react";
import { Navigate, Link, useNavigate, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { logout } from "../features/auth/api";
import { PageHeader } from "../shared/PageHeader";
import { readProfile, revealNumber, type StudentProfile } from "../features/auth/profile";
import { message } from "../shared/message";

export function Account({ logged }: { logged: boolean }) {
  const [params] = useSearchParams();
  const view = params.get("view");
  const client = useQueryClient(),
    navigate = useNavigate(),
    [error, setError] = useState(""),
    [exiting, setExiting] = useState(false);
  const profile = useQuery({
    queryKey: ["student", "me"],
    queryFn: readProfile,
    enabled: logged && view !== "help",
  });
  async function exit() {
    try {
      setExiting(true);
      await logout();
      client.clear();
      navigate("/", { replace: true });
    } catch (e) {
      setExiting(false);
      setError(message(e));
    }
  }
  if (view === "help") return (
    <section className={styles.subpage}>
      <PageHeader title="帮助中心" back="/me" backLabel="个人中心" />
      <h2>记录与申请</h2>
      <div className={styles.group}>
        <details>
          <summary className={styles.row}><Icon name="records" />为什么查不到记录？<Icon name="next" /></summary>
          <p>请在“我的记录”中清空筛选。学院公示后，你才能看到本人的检查记录。</p>
        </details>
        <details>
          <summary className={styles.row}><Icon name="check" />申请可以撤回吗？<Icon name="next" /></summary>
          <p>核验前可在记录详情中撤回。核验完成后，请等待办理结果。</p>
        </details>
      </div>
      <h2>账号与登录</h2>
      <div className={styles.group}>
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
    </section>
  );
  const security = view === "security";
  if (security && !logged) return <Navigate to="/login" replace />;
  return (
    <section className={security ? styles.subpage : styles.page}>
      {security ? <><PageHeader title="账号与安全" back="/me" backLabel="个人中心" /><h2>个人信息</h2></> : <h1>个人中心</h1>}
      <div className={security ? styles.settings : styles.columns}>
        <div className={styles.identity}>
          {!logged ? (
            <Link to="/login" className={styles.guest}>
              <span className={styles.avatar}><Icon name="person" /></span>
              <strong>点击登录</strong>
              <Icon name="next" />
            </Link>
          ) : profile.isPending ? (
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
                <span className={styles.avatar} data-gender={profile.data.gender}>
                  {profile.data.gender !== "MALE" && profile.data.gender !== "FEMALE" && <Icon name="person" />}
                </span>
                <div>
                  <strong>{profile.data.name}</strong>
                  <StudentNumber key={String(security) + profile.data.studentNo} masked={profile.data.studentNo} />
                </div>
              </div>
              {security && <Information student={profile.data} />}
              <div className={styles.state}>
                账号状态 <span>启用</span>
              </div>
            </>
          )}
        </div>
        {security ? <div><div className={styles.group}>
          <Link className={styles.row} to="/change-password"><Icon name="lock" />修改密码<Icon name="next" /></Link>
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
        </div> : <div>
          <div className={styles.group}>
            <Link className={styles.row} to="?view=security">
              <Icon name="shield" />账号与安全<Icon name="next" />
            </Link>
            <Link className={styles.row} to="?view=help">
              <Icon name="help" />帮助中心<Icon name="next" />
            </Link>
          </div>
        </div>}
      </div>
    </section>
  );
}

function Information({ student }: { student: StudentProfile }) {
  const gender = student.gender === "MALE" ? "男" : student.gender === "FEMALE" ? "女" : undefined;
  return <dl className={styles.facts}>
    {[["性别", gender], ["年级", student.grade], ["专业", student.major], ["班级", student.className]].map(
      ([label, value]) => <div key={label}><dt>{label}</dt><dd>{value || "未设置"}</dd></div>
    )}
  </dl>;
}

function StudentNumber({ masked }: { masked: string }) {
  const [number, setNumber] = useState("");
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  async function toggle() {
    if (number) return setNumber("");
    setLoading(true);
    setFailed(false);
    try {
      setNumber(await revealNumber());
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }
  return <>
    <p className={styles.number}>
      <span>学号 {number || masked}</span>
      <button type="button" disabled={loading} aria-label={number ? "隐藏学号" : "显示学号"} onClick={toggle}>
        <Icon name={number ? "hidden" : "eye"} />
      </button>
    </p>
    {failed && <small role="alert">无法查看学号，请重试</small>}
  </>;
}
