import { Link } from "react-router-dom";
import { Icon } from "./Icon";
import s from "./PageHeader.module.css";

type Props = { title: string; backLabel: string; back: string | (() => void) };

/** 二级页面使用固定返回目标，支持从深链直接进入。 */
export function PageHeader({ title, backLabel, back }: Props) {
  const arrow = <Icon name="next" />;
  return (
    <header className={s.bar}>
      {typeof back === "string" ? (
        <Link aria-label={backLabel} to={back}>
          {arrow}
        </Link>
      ) : (
        <button type="button" aria-label={backLabel} onClick={back}>
          {arrow}
        </button>
      )}
      <h1>{title}</h1>
    </header>
  );
}
