import { ApiError } from "@four-check/http-client";
import { request } from "./api";
export type StudentProfile = {
  gender?: string;
  grade?: string;
  major?: string;
  className?: string;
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
  const result: StudentProfile = { name: value.name, studentNo: value.studentNo, status: value.status };
  for (const key of ["gender", "grade", "major", "className"] as const) {
    const field: unknown = Reflect.get(value, key);
    if (typeof field === "string" && field.trim()) result[key] = field.trim();
  }
  return result;
}

/** Only request the current student's number after an explicit action. */
export async function revealNumber() {
  const response = await request<{ fullStudentNo?: string }>("/me?reveal=studentNo", { cache: "no-store" });
  if (typeof response?.fullStudentNo !== "string" || !response.fullStudentNo)
    throw new ApiError(502, "INVALID_RESPONSE", "暂时无法查看学号。");
  return response.fullStudentNo;
}
