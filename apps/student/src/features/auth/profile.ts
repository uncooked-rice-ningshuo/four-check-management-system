import { ApiError } from "@four-check/http-client";
import { request } from "./api";
export type StudentProfile = {
  name: string;
  studentNo: string;
  status: "ACTIVE";
};
/** Reject incomplete account responses rather than rendering a normal empty state. */
export async function readProfile(): Promise<StudentProfile> {
  const value: unknown = await request("/me");
  if (
    !value ||
    typeof value !== "object" ||
    !("name" in value) ||
    typeof value.name !== "string" ||
    !value.name ||
    !("studentNo" in value) ||
    typeof value.studentNo !== "string" ||
    !value.studentNo ||
    !("status" in value) ||
    value.status !== "ACTIVE"
  )
    throw new ApiError(502, "INVALID_RESPONSE", "账号信息不完整，请重试。");
  return { name: value.name, studentNo: value.studentNo, status: value.status };
}
