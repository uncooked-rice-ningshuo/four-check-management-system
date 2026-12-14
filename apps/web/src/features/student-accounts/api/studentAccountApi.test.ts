import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiRequest } from "../../../shared/api/httpClient";
import {
  listStudentAccounts,
  studentAccountOptions,
} from "./studentAccountApi";
vi.mock("../../../shared/api/httpClient", async (importOriginal) => {
  const actual =
    await importOriginal<typeof import("../../../shared/api/httpClient")>();
  return { ...actual, apiRequest: vi.fn() };
});
beforeEach(() => vi.mocked(apiRequest).mockReset());
describe("student account directory contract", () => {
  it("rejects a missing list or required field instead of rendering an empty directory", async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce({
      total: 0,
      page: 1,
      pageSize: 20,
    });
    await expect(
      listStudentAccounts({ page: 1, pageSize: 20 }),
    ).rejects.toMatchObject({ code: "INVALID_RESPONSE" });
    vi.mocked(apiRequest).mockResolvedValueOnce({
      items: [{ studentId: "id" }],
      total: 1,
      page: 1,
      pageSize: 20,
    });
    await expect(
      listStudentAccounts({ page: 1, pageSize: 20 }),
    ).rejects.toMatchObject({ code: "INVALID_RESPONSE" });
  });
  it("rejects incomplete filter options", async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce({ grades: [], majors: [] });
    await expect(studentAccountOptions()).rejects.toMatchObject({
      code: "INVALID_RESPONSE",
    });
  });
});

it("sends sensitive filters in the request body", async () => {
  vi.mocked(apiRequest).mockResolvedValueOnce({
    items: [],
    total: 0,
    page: 1,
    pageSize: 20,
  });
  await listStudentAccounts({
    page: 1,
    pageSize: 20,
    studentNo: "0001",
    name: "测试",
  });
  expect(apiRequest).toHaveBeenCalledWith(
    "/admin/student-accounts/search",
    expect.objectContaining({
      method: "POST",
      body: expect.stringContaining("0001"),
    }),
  );
});
