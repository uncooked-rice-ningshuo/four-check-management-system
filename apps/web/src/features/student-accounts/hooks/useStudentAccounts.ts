import { useQuery } from "@tanstack/react-query";
import {
  listStudentAccounts,
  studentAccountOptions,
} from "../api/studentAccountApi";
import type { StudentAccountFilter } from "../../../entities/student-account/model/studentAccount";
export function useStudentAccounts(filter: StudentAccountFilter) {
  return useQuery({
    queryKey: ["student-accounts", filter],
    queryFn: () => listStudentAccounts(filter),
  });
}
export function useStudentAccountOptions() {
  return useQuery({
    queryKey: ["student-account-options"],
    queryFn: studentAccountOptions,
  });
}
