import { describe, expect, it } from "vitest";
import { credentialErrors } from "./validation";
function validateNewPassword(password: string, confirmation: string) {
  const data = new FormData();
  data.set("password", password);
  data.set("confirmPassword", confirmation);
  const errors = credentialErrors("activate", data);
  return errors.password ?? errors.confirmPassword ?? "";
}
describe("new password validation", () => {
  it("explains mismatch and both server length limits", () => {
    expect(validateNewPassword("longpassword123", "different")).toContain(
      "不一致",
    );
    expect(validateNewPassword("short", "short")).toContain("至少");
    const tooLong = "界".repeat(25);
    expect(validateNewPassword(tooLong, tooLong)).toContain("72 字节");
    expect(validateNewPassword("长".repeat(12), "长".repeat(12))).toBe("");
  });
});

it("assigns required messages only to rendered fields", () => {
  const form = new FormData();
  form.set("studentNo", "  ");
  expect(Object.keys(credentialErrors("activate", form))).toEqual([
    "studentNo",
    "name",
    "password",
    "confirmPassword",
  ]);
  expect(Object.keys(credentialErrors("login", form))).toEqual([
    "studentNo",
    "password",
  ]);
  expect(Object.keys(credentialErrors("change", form))).toEqual([
    "currentPassword",
    "password",
    "confirmPassword",
  ]);
});
it("removes the error once the confirmation matches", () => {
  const form = new FormData();
  form.set("currentPassword", "old");
  form.set("password", "longpassword123");
  form.set("confirmPassword", "different");
  expect(credentialErrors("change", form)).toEqual({
    confirmPassword: "两次密码不一致",
  });
  form.set("confirmPassword", "longpassword123");
  expect(credentialErrors("change", form)).toEqual({});
});
