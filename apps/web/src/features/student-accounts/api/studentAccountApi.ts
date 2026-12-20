import { ApiError, apiRequest } from "../../../shared/api/httpClient";
import type {
  StudentAccountFilter,
  StudentAccountOptions,
  StudentAccountPage,
  StudentAccountRow,
  StudentAccountTarget,
} from "../../../entities/student-account/model/studentAccount";

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
function invalid(): never {
  throw new ApiError(502, "INVALID_RESPONSE", "学生账号数据不完整，请重试");
}
export async function listStudentAccounts(
  filter: StudentAccountFilter,
): Promise<StudentAccountPage> {
  const value: unknown = await apiRequest("/admin/student-accounts/search", {
    method: "POST",
    body: JSON.stringify(filter),
  });
  if (
    !object(value) ||
    !Array.isArray(value.items) ||
    typeof value.total !== "number" ||
    typeof value.page !== "number" ||
    typeof value.pageSize !== "number"
  )
    invalid();
  const isRow = (row: unknown): row is StudentAccountRow =>
    object(row) &&
    [
      "studentId",
      "studentNo",
      "name",
      "grade",
      "major",
      "class",
      "enrollmentStatus",
      "enrollmentStatusLabel",
      "accountId",
      "accountStatus",
    ].every((key) => typeof row[key] === "string") &&
    ["UNACTIVATED", "ACTIVE", "DISABLED"].includes(String(row.accountStatus)) &&
    typeof row.studentEnabled === "boolean" &&
    typeof row.mustChangePassword === "boolean" &&
    typeof row.version === "number" &&
    (row.activatedAt === null || typeof row.activatedAt === "string") &&
    (row.lastLoginAt === null || typeof row.lastLoginAt === "string");
  if (!value.items.every(isRow)) invalid();
  return {
    items: value.items,
    total: value.total,
    page: value.page,
    pageSize: value.pageSize,
  };
}
export async function studentAccountOptions(): Promise<StudentAccountOptions> {
  const value: unknown = await apiRequest("/admin/student-account-options");
  if (!object(value)) invalid();
  const isStringArray = (v: unknown): v is string[] =>
    Array.isArray(v) && v.every((item) => typeof item === "string");
  const isOptionalString = (v: unknown) =>
    v === undefined || typeof v === "string";
  const baseOptions = (key: "grades" | "majors") => {
    const entries = value[key];
    const valid = (
      entry: unknown,
    ): entry is StudentAccountOptions["grades"][number] =>
      object(entry) &&
      typeof entry.id === "string" &&
      typeof entry.name === "string" &&
      (entry.gradeIds === undefined || isStringArray(entry.gradeIds));
    if (!Array.isArray(entries) || !entries.every(valid)) invalid();
    return entries;
  };
  const classOptions = () => {
    const entries = value.classes;
    const valid = (
      entry: unknown,
    ): entry is StudentAccountOptions["classes"][number] =>
      object(entry) &&
      typeof entry.id === "string" &&
      typeof entry.name === "string" &&
      isOptionalString(entry.grade) &&
      isOptionalString(entry.gradeId) &&
      isOptionalString(entry.majorId);
    if (!Array.isArray(entries) || !entries.every(valid)) invalid();
    return entries;
  };
  return {
    grades: baseOptions("grades"),
    majors: baseOptions("majors"),
    classes: classOptions(),
  };
}
export function setStudentAccountStatus(
  targets: StudentAccountTarget[],
  status: "ACTIVE" | "DISABLED",
  reason: string,
) {
  return apiRequest<void>("/admin/student-accounts/status", {
    method: "POST",
    body: JSON.stringify({ targets, status, reason }),
  });
}
export function resetStudentAccount(
  accountId: string,
  version: number,
  reason: string,
) {
  return apiRequest<void>(
    `/admin/student-accounts/${encodeURIComponent(accountId)}/reset-password`,
    { method: "POST", body: JSON.stringify({ version, reason }) },
  );
}
