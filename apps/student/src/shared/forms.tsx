import { Field } from "@base-ui/react/field";
import { Input } from "@base-ui/react/input";
import { Button } from "@base-ui/react/button";
import styles from "./forms.module.css";
import { Icon } from "./Icon";
import { useState } from "react";

export function Password({
  name,
  label,
  current = false,
  error,
}: {
  name: string;
  label: string;
  current?: boolean;
  error?: string;
}) {
  const [shown, setShown] = useState(false);
  return (
    <Field.Root className={styles.field} invalid={!!error}>
      <Field.Label htmlFor={name}>{label}</Field.Label>
      <div className={`control password ${styles.control}`}>
        <Icon name="lock" />
        <Input
          id={name}
          aria-invalid={!!error}
          aria-describedby={name + "-help"}
          placeholder={"请输入" + label}
          name={name}
          type={shown ? "text" : "password"}
          autoComplete={current ? "current-password" : "new-password"}
          required
        />
        <Button
          className={styles.visibility}
          type="button"
          aria-pressed={shown}
          aria-label={`${shown ? "隐藏" : "显示"}${label}`}
          onClick={() => setShown(!shown)}
        >
          <Icon name={shown ? "hidden" : "eye"} />
        </Button>
      </div>
      <FieldNote name={name} error={error} />
    </Field.Root>
  );
}

export function FieldNote({ name, error }: { name: string; error?: string }) {
  return (
    <div
      id={name + "-help"}
      className="field-note"
      role={error ? "alert" : undefined}
    >
      {error}
    </div>
  );
}
