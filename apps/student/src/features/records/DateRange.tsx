import { Dialog } from "@base-ui/react/dialog";
import { useState } from "react";
import { Icon } from "../../shared/Icon";
import s from "./records.module.css";

const pad = (v: number) => String(v).padStart(2, "0");
function localDay(d: Date) {
  return [d.getFullYear(), pad(d.getMonth() + 1), pad(d.getDate())].join("-");
}
type Props = {
  label: string;
  from?: string;
  to?: string;
  onChange: (from: string, to: string) => void;
};

export function DateRange({ label, from = "", to = "", onChange }: Props) {
  const today = localDay(new Date());
  const [month, setMonth] = useState(today.slice(0, 7));
  const [start, setStart] = useState("");
  const [end, setEnd] = useState("");
  const [finish, setFinish] = useState(false);
  const [year, index] = month.split("-").map(Number);
  const offset = (new Date(year, index - 1, 1).getDay() + 6) % 7;
  const days = new Date(year, index, 0).getDate();
  function move(delta: number) {
    setMonth(localDay(new Date(year, index - 1 + delta, 1)).slice(0, 7));
  }
  function pick(day: string) {
    if (!finish) {
      setStart(day);
      setEnd("");
      setFinish(true);
    } else {
      if (start && day < start) {
        setStart(day);
        setEnd(start);
      } else setEnd(day);
      setFinish(false);
    }
  }
  return (
    <Dialog.Root
      onOpenChange={(open) => {
        if (open) {
          setStart(from);
          setEnd(to);
          setFinish(false);
          setMonth((from || to || today).slice(0, 7));
        }
      }}
    >
      <Dialog.Trigger className={s.dateTrigger}>
        <Icon name="calendar" />
        {label}
        <span>
          {from || to
            ? from === to
              ? from
              : (from || "不限") + " 至 " + (to || "不限")
            : "不限"}
        </span>
        <Icon name="next" />
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Backdrop className={s.shade} />
        <Dialog.Popup className={s.modal}>
          <header>
            <Dialog.Title>选择{label}</Dialog.Title>
            <Dialog.Close aria-label="关闭日历">×</Dialog.Close>
          </header>
          <div className={s.calendar}>
            <div className={s.ends}>
              <button aria-pressed={!finish} onClick={() => setFinish(false)}>
                开始日期<strong>{start || "不限"}</strong>
              </button>
              <button aria-pressed={finish} onClick={() => setFinish(true)}>
                结束日期<strong>{end || "不限"}</strong>
              </button>
            </div>
            <div className={s.month}>
              <button aria-label="上个月" onClick={() => move(-1)}>
                ‹
              </button>
              <strong aria-live="polite">
                {year} 年 {index} 月
              </strong>
              <button aria-label="下个月" onClick={() => move(1)}>
                ›
              </button>
            </div>
            <div className={s.days}>
              {Array.from("一二三四五六日", (w) => (
                <span key={w}>{w}</span>
              ))}
              {Array.from({ length: days }, (_, i) => {
                const day = month + "-" + pad(i + 1);
                return (
                  <button
                    key={day}
                    style={
                      i === 0 ? { gridColumnStart: offset + 1 } : undefined
                    }
                    aria-label={day}
                    aria-current={day === today ? "date" : undefined}
                    aria-pressed={day === start || day === end}
                    data-between={day > start && !!start && day < end}
                    onClick={() => pick(day)}
                  >
                    {i + 1}
                  </button>
                );
              })}
            </div>
          </div>
          <footer>
            <button
              onClick={() => {
                setStart("");
                setEnd("");
                setFinish(false);
              }}
            >
              清空
            </button>
            <Dialog.Close onClick={() => onChange(start, end)}>
              确定
            </Dialog.Close>
          </footer>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
