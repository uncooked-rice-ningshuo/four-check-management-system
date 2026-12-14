export type StudentAccountRow = {
  studentId: string;
  studentNo: string;
  name: string;
  grade: string;
  major: string;
  class: string;
  studentEnabled: boolean;
  enrollmentStatus: string;
  enrollmentStatusLabel: string;
  accountId: string;
  accountStatus: "UNACTIVATED" | "ACTIVE" | "DISABLED";
  mustChangePassword: boolean;
  version: number;
  activatedAt: string | null;
  lastLoginAt: string | null;
};
export type StudentAccountFilter = {
  page: number;
  pageSize: number;
  studentNo?: string;
  name?: string;
  gradeId?: string;
  majorId?: string;
  classId?: string;
  accountStatus?: string;
};
export type StudentAccountPage = {
  items: StudentAccountRow[];
  total: number;
  page: number;
  pageSize: number;
};
export type StudentAccountOptions = {
  grades: { id: string; name: string }[];
  majors: { id: string; name: string }[];
  classes: { id: string; name: string }[];
};
export type StudentAccountTarget = { accountId: string; version: number };
