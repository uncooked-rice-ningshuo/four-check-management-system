import { Dialog } from "@base-ui/react/dialog";
import type { ReactNode } from "react";
import s from "./records.module.css";

type Props = {
  children: ReactNode;
  count: number;
  onOpen: () => void;
  onReset: () => void;
  onApply: () => void;
};

export function FilterSheet({
  children,
  count,
  onOpen,
  onReset,
  onApply,
}: Props) {
  return (
    <Dialog.Root
      onOpenChange={(open) => {
        if (open) onOpen();
      }}
    >
      <Dialog.Trigger className={s.trigger}>
        <svg
          aria-hidden="true"
          width="18"
          height="18"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
        >
          <path d="M3 7h4m5 0h9M3 17h10m5 0h3" />
          <circle cx="9.5" cy="7" r="2.5" />
          <circle cx="15.5" cy="17" r="2.5" />
        </svg>
        筛选
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Backdrop className={s.shade} />
        <Dialog.Popup className={s.modal}>
          <header>
            <Dialog.Title>筛选记录</Dialog.Title>
            <Dialog.Close aria-label="关闭筛选">×</Dialog.Close>
          </header>
          <div className={s.groups}>{children}</div>
          <footer>
            <button onClick={onReset}>重置</button>
            <Dialog.Close onClick={onApply}>查看结果（{count}）</Dialog.Close>
          </footer>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
