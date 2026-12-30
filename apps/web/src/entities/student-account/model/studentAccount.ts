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
export type StudentAccountOption = {
  id: string;
  name: string;
  gradeIds?: string[];
};
export type StudentAccountClassOption = {
  id: string;
  name: string;
  grade?: string;
  gradeId?: string;
  majorId?: string;
};
export type StudentAccountOptions = {
  grades: StudentAccountOption[];
  majors: StudentAccountOption[];
  classes: StudentAccountClassOption[];
};
export type StudentAccountTarget = { accountId: string; version: number };
