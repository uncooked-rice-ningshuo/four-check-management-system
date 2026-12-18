import { Dialog } from "@base-ui/react/dialog";
import { useLayoutEffect, useRef, useState } from "react";
import { Icon } from "../../shared/Icon";
import s from "./records.module.css";

type Props = {
  label: string;
  value: string;
  options: string[];
  format?: (value: string) => string;
  onSelect: (value: string) => void;
};

export function FilterGroup({
  label,
  value,
  options,
  format,
  onSelect,
}: Props) {
  const inline = useRef<HTMLDivElement>(null);
  const [overflow, setOverflow] = useState(false);
  const many = options.length > 8;
  const nested = many || overflow;
  const display = (v: string) => (v ? (format?.(v) ?? v) : "全部");

  // 收起后仍保留原宽度测量，屏幕旋转或字体变化时能自动恢复平铺。
  useLayoutEffect(() => {
    const el = inline.current;
    if (!el) return;
    function measure(node: HTMLDivElement) {
      const tops = new Set(
        Array.from(node.children, (child) => child.getBoundingClientRect().top),
      );
      setOverflow(tops.size > 3 || node.scrollWidth > node.clientWidth);
    }
    measure(el);
    const observer = new ResizeObserver(() => measure(el));
    observer.observe(el);
    return () => observer.disconnect();
  }, [many, options]);

  const choices = ["", ...options].map((v) => (
    <button
      type="button"
      key={v}
      aria-pressed={value === v}
      onClick={() => onSelect(v)}
    >
      {display(v)}
    </button>
  ));
  return (
    <div
      role="group"
      aria-label={label}
      className={options.length === 1 || many ? s.pair : s.group}
    >
      <strong>{label}</strong>
      {!many && (
        <div className={nested ? s.measure : undefined} inert={nested}>
          <div ref={inline} className={s.chips}>
            {choices}
          </div>
        </div>
      )}
      {nested && (
        <Dialog.Root>
          <Dialog.Trigger
            className={s.more}
            aria-label={"选择" + label + "，" + display(value)}
          >
            {display(value)}
            <Icon name="next" />
          </Dialog.Trigger>
          <Dialog.Portal>
            <Dialog.Backdrop className={s.shade} />
            <Dialog.Popup className={s.modal}>
              <header>
                <Dialog.Title>选择{label}</Dialog.Title>
                <Dialog.Close aria-label={"关闭" + label}>×</Dialog.Close>
              </header>
              <div className={s.groups}>
                {["", ...options].map((v) => (
                  <Dialog.Close
                    key={v}
                    className={s.option}
                    aria-pressed={value === v}
                    onClick={() => onSelect(v)}
                  >
                    {display(v)}
                    {value === v && <span aria-hidden="true"><Icon name="check" /></span>}
                  </Dialog.Close>
                ))}
              </div>
            </Dialog.Popup>
          </Dialog.Portal>
        </Dialog.Root>
      )}
    </div>
  );
}
