export type CredentialMode = "login" | "activate" | "change";
export type FieldErrors = Partial<
  Record<
    "studentNo" | "name" | "currentPassword" | "password" | "confirmPassword",
    string
  >
>;

/** Count Unicode code points and UTF-8 bytes, just as the API does. */
function passwordLengthError(password: string) {
  if (Array.from(password).length < 12) return "至少 12 个字符";
  if (new TextEncoder().encode(password).length > 72)
    return "密码不能超过 72 字节";
  return "";
}

export function credentialErrors(
  mode: CredentialMode,
  data: FormData,
): FieldErrors {
  const get = (name: string) => String(data.get(name) ?? "");
  const errors: FieldErrors = {};
  if (mode !== "change" && !get("studentNo").trim())
    errors.studentNo = "请输入学号";
  if (mode === "activate" && !get("name").trim()) errors.name = "请输入姓名";
  if (mode === "change" && !get("currentPassword"))
    errors.currentPassword = "请输入当前密码";
  const password = get("password");
  if (mode === "login") {
    if (!password) errors.password = "请输入密码";
    return errors;
  }
  const confirmation = get("confirmPassword");
  const lengthError = passwordLengthError(password);
  if (!password) errors.password = "请输入新密码";
  else if (lengthError) errors.password = lengthError;
  if (!confirmation) errors.confirmPassword = "请再次输入新密码";
  else if (password && !lengthError && password !== confirmation)
    errors.confirmPassword = "两次密码不一致";
  return errors;
}
