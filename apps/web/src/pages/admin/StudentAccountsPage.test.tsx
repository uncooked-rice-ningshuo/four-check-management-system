import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { App as AntApp, ConfigProvider } from "antd";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";
import { StudentAccountsPage } from "./StudentAccountsPage";
import {
  listStudentAccounts,
  resetStudentAccount,
  studentAccountOptions,
} from "../../features/student-accounts/api/studentAccountApi";
import { ApiError } from "../../shared/api/httpClient";
vi.mock("../../app/providers/authContext", () => ({
  useAuth: () => ({ user: { isSuperAdmin: true } }),
}));
vi.mock("../../features/attendance/hooks/useAttendancePermissions", () => ({
  useAttendancePermissions: () => ({ data: { permissions: [] } }),
}));
vi.mock("../../features/student-accounts/api/studentAccountApi", () => ({
  listStudentAccounts: vi.fn(),
  studentAccountOptions: vi.fn(),
  resetStudentAccount: vi.fn(),
  setStudentAccountStatus: vi.fn(),
}));
const row = {
  studentId: "student",
  studentNo: "000001",
  name: "测试学生",
  grade: "2026级",
  major: "计算机",
  class: "1班",
  studentEnabled: true,
  enrollmentStatus: "ENROLLED",
  enrollmentStatusLabel: "在籍",
  accountId: "account",
  accountStatus: "ACTIVE" as const,
  mustChangePassword: false,
  version: 1,
  activatedAt: null,
  lastLoginAt: null,
};
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(listStudentAccounts).mockResolvedValue({
    items: [row],
    total: 1,
    page: 1,
    pageSize: 20,
  });
  vi.mocked(studentAccountOptions).mockResolvedValue({
    grades: [],
    majors: [],
    classes: [],
  });
});
function show() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <ConfigProvider>
      <AntApp>
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <StudentAccountsPage />
          </MemoryRouter>
        </QueryClientProvider>
      </AntApp>
    </ConfigProvider>,
  );
}
it("confirms the selected student and clears stale operation on conflict", async () => {
  vi.mocked(resetStudentAccount).mockRejectedValue(
    new ApiError(409, "VERSION_CONFLICT", "账号已变化", [
      { path: "targets[0]", code: "STALE_VERSION", message: "账号已变化" },
    ]),
  );
  show();
  fireEvent.click(await screen.findByRole("button", { name: "重置密码" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByText(/测试学生/)).toBeInTheDocument();
  fireEvent.change(within(dialog).getByLabelText("操作原因"), {
    target: { value: "线下核验" },
  });
  fireEvent.click(within(dialog).getByRole("button", { name: "确认操作" }));
  await waitFor(() =>
    expect(resetStudentAccount).toHaveBeenCalledWith("account", 1, "线下核验"),
  );
  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
  await waitFor(() => expect(listStudentAccounts).toHaveBeenCalledTimes(2));
  expect(await screen.findByText(/整批未执行：测试学生/)).toBeInTheDocument();
});
it("shows an error instead of an empty list on failure", async () => {
  vi.mocked(listStudentAccounts).mockRejectedValue(new Error("offline"));
  show();
  expect(await screen.findByText("账号列表读取失败，")).toBeVisible();
  expect(screen.queryByText("暂无数据")).not.toBeInTheDocument();
});

it("links grade, major, and class filters and includes grade in class labels", async () => {
  vi.mocked(studentAccountOptions).mockResolvedValue({
    grades: [
      { id: "g2023", name: "2023级" },
      { id: "g2024", name: "2024级" },
    ],
    majors: [
      { id: "m-is", name: "信息安全", gradeIds: ["g2023", "g2024"] },
      { id: "m-se", name: "软件工程", gradeIds: ["g2024"] },
    ],
    classes: [
      {
        id: "c1-23",
        name: "信息安全一班",
        grade: "2023级",
        gradeId: "g2023",
        majorId: "m-is",
      },
      {
        id: "c1-24",
        name: "信息安全一班",
        grade: "2024级",
        gradeId: "g2024",
        majorId: "m-is",
      },
      {
        id: "c2-24",
        name: "软件工程一班",
        grade: "2024级",
        gradeId: "g2024",
        majorId: "m-se",
      },
    ],
  });
  show();
  await screen.findByRole("button", { name: "重置密码" });

  // Open class dropdown before choosing grade/major: classes show grade suffix
  const classSelect = screen.getByLabelText("班级");
  fireEvent.mouseDown(classSelect);
  expect(await screen.findByText("信息安全一班（2023级）")).toBeInTheDocument();
  expect(screen.getByText("信息安全一班（2024级）")).toBeInTheDocument();
  expect(screen.getByText("软件工程一班（2024级）")).toBeInTheDocument();

  // Pick 2023级: only 2023级 major and class remain available
  fireEvent.mouseDown(screen.getByLabelText("年级"));
  fireEvent.click(await screen.findByTitle("2023级"));

  fireEvent.mouseDown(screen.getByLabelText("专业"));
  expect(await screen.findByTitle("信息安全")).toBeInTheDocument();
  expect(screen.queryByTitle("软件工程")).not.toBeInTheDocument();
  fireEvent.click(screen.getByTitle("信息安全"));

  fireEvent.mouseDown(classSelect);
  expect(await screen.findByTitle("信息安全一班（2023级）")).toBeInTheDocument();
  expect(screen.queryByTitle("信息安全一班（2024级）")).not.toBeInTheDocument();
  expect(screen.queryByTitle("软件工程一班（2024级）")).not.toBeInTheDocument();
});
