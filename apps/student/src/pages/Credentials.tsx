import { safeReturnTo } from "../features/auth/returnTo";
import { Input } from "@base-ui/react/input";
import { Button } from "@base-ui/react/button";
import { Field } from "@base-ui/react/field";
import styles from "../shared/forms.module.css";
import { PageHeader } from "../shared/PageHeader";
import { Icon } from "../shared/Icon";
import { useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { activate, changePassword, login, logout } from "../features/auth/api";
import { Password, FieldNote } from "../shared/forms";
import {
  credentialErrors,
  type CredentialMode,
  type FieldErrors,
} from "../features/auth/validation";
import { message } from "../shared/message";

export function Credentials({
  mode,
  forced = false,
  retryService,
}: {
  mode: CredentialMode;
  forced?: boolean;
  retryService?: () => void;
}) {
  const location = useLocation();
  const returnTo = safeReturnTo(location.state);
  const navigate = useNavigate(),
    client = useQueryClient();
  const [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [done, setDone] = useState(false);
  const [fields, setFields] = useState<FieldErrors | null>(null);
  async function exit() {
    if (busy || !window.confirm("必须修改密码才能继续使用。退出当前账号并返回登录页？")) return;
    setBusy(true);
    try {
      await logout();
      client.clear();
      navigate("/login", { replace: true });
    } catch (e) {
      setError(message(e));
      setBusy(false);
    }
  }
  const title =
    mode === "login"
      ? "学生登录"
      : mode === "activate"
        ? "首次激活账号"
        : "修改密码";
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const get = (key: string) => String(form.get(key) ?? "");
    setError("");
    if (busy || retryService) return;
    const invalid = credentialErrors(mode, form);
    setFields(invalid);
    const first = Object.keys(invalid)[0];
    if (first) {
      const input = event.currentTarget.elements.namedItem(first);
      if (input instanceof HTMLInputElement) {
        input.focus({ preventScroll: true });
        const bounds = input.getBoundingClientRect();
        if (bounds.top < 0 || bounds.bottom > window.innerHeight)
          input.scrollIntoView({ block: "nearest" });
      }
      return;
    }
    setBusy(true);
    try {
      if (mode === "login") {
        const result = await login(get("studentNo"), get("password"));
        client.clear();
        navigate(result.mustChangePassword ? "/change-password" : returnTo, {
          replace: true, state: { returnTo },
        });
      } else if (mode === "activate") {
        await activate(
          get("studentNo"),
          get("name"),
          get("password"),
          get("confirmPassword"),
        );
        setDone(true);
      } else {
        await changePassword(
          get("currentPassword"),
          get("password"),
          get("confirmPassword"),
        );
        client.clear();
        setDone(true);
      }
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  if (done)
    return (
      <section className="panel success">
        <span className="seal">
          <Icon name="check" />
        </span>
        <h1>{mode === "activate" ? "账号已激活" : "密码已修改"}</h1>
        <p>
          {mode === "activate"
            ? "请使用学号和刚设置的密码登录。"
            : "请使用新密码重新登录。"}
        </p>
        <Link className="primary link" to="/login" state={{ returnTo }}>
          前往登录
        </Link>
      </section>
    );
  return (
    <section className={mode === "change" ? styles.settings : "panel " + mode}>
      {mode === "change" ? (
        <>
          <PageHeader
            title="修改密码"
            backLabel={forced ? "退出并返回登录" : "账号与安全"}
            back={forced ? () => void exit() : "/me?view=security"}
          />
          {forced && <p className={styles.notice}>密码已重置，请设置新密码后继续。</p>}
        </>
      ) : (
        <>
          <h1>{title}</h1>
          <p className="intro">
            {mode === "login" ? "请使用学号和密码登录。" : "请填写与学校档案一致的学号和姓名。"}
          </p>
        </>
      )}
      {retryService && (
        <div role="alert" className="unavailable">
          学生账号服务未启用，请联系管理员。
          <button type="button" onClick={retryService}>
            重试
          </button>
        </div>
      )}
      <form
        noValidate
        onSubmit={submit}
        method="post"
        onInput={(event) => {
          if (fields)
            setFields(
              credentialErrors(mode, new FormData(event.currentTarget)),
            );
          if (error) setError("");
        }}
      >
        <fieldset disabled={!!retryService}>
          {mode !== "change" && (
            <Field.Root className={styles.field} invalid={!!fields?.studentNo}>
              <Field.Label htmlFor="studentNo">学号</Field.Label>
              <div className={`control ${styles.control}`}>
                <Icon name="person" />
                <Input
                  placeholder="请输入学号"
                  id="studentNo"
                  aria-invalid={!!fields?.studentNo}
                  aria-describedby="studentNo-help"
                  name="studentNo"
                  autoComplete="username"
                  autoCapitalize="none"
                  spellCheck={false}
                  required
                />
              </div>
              <FieldNote name="studentNo" error={fields?.studentNo} />
            </Field.Root>
          )}
          {mode === "activate" && (
            <Field.Root className={styles.field} invalid={!!fields?.name}>
              <Field.Label htmlFor="name">姓名</Field.Label>
              <div className={`control ${styles.control}`}>
                <Icon name="person" />
                <Input
                  id="name"
                  aria-invalid={!!fields?.name}
                  aria-describedby="name-help"
                  name="name"
                  autoComplete="name"
                  placeholder="请输入姓名"
                  required
                />
              </div>
              <FieldNote name="name" error={fields?.name} />
            </Field.Root>
          )}
          {mode === "change" && (
            <Password
              name="currentPassword"
              error={fields?.currentPassword}
              label="当前密码"
              current
            />
          )}
          <Password
            name="password"
            error={fields?.password}
            label={mode === "login" ? "密码" : "新密码"}
            current={mode === "login"}
          />
          {mode !== "login" && (
            <Password
              name="confirmPassword"
              label="确认新密码"
              error={fields?.confirmPassword}
            />
          )}
          {mode === "change" && (
            <p className={styles.notice}>
              <Icon name="shield" />修改后，所有设备都需要重新登录。
            </p>
          )}
          {error && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          <Button
            type="submit"
            className={`primary ${styles.submit}`}
            disabled={busy}
            aria-label={busy || mode === "change" ? undefined : title}
          >
            {busy ? "正在处理…" : mode === "login" ? "登录" : mode === "change" ? "确认修改" : title}
            {!busy && mode !== "change" && <Icon name="arrow" />}
          </Button>
        </fieldset>
      </form>
      {mode === "login" && (
        <p className="secondary">
          还没有账号？<Link to="/activate" state={{ returnTo }}>首次激活</Link>
        </p>
      )}
      {mode === "activate" && (
        <p className="secondary">
          已有账号？<Link to="/login" state={{ returnTo }}>返回登录</Link>
        </p>
      )}
    </section>
  );
}
