import { beforeEach, expect, it, vi } from "vitest";
const send = vi.fn();
vi.mock("@four-check/http-client", () => ({
  ApiError: class extends Error {},
  send: (...args: unknown[]) => send(...args),
  readResponse: (response: unknown) => response,
}));
vi.mock("../auth/api", () => ({ request: (...args: unknown[]) => send(...args) }));
import { listDocuments, manifest, pageImage } from "./api";
const item = { id: "one", title: "通报", number: "", date: "2026-12-01", semesterName: "学期", weekNo: 1, finalized: false, typeName: "" };
beforeEach(() => send.mockReset());
it("读取所有分页并拒绝不完整的响应", async () => {
  send.mockResolvedValueOnce({ items: [item], total: 2, page: 1, pageSize: 1 }).mockResolvedValueOnce({ items: [{...item, id: "two"}], total: 2, page: 2, pageSize: 1 });
  expect(await listDocuments("reports", new AbortController().signal)).toHaveLength(2);
  send.mockResolvedValueOnce({ items: [], total: 1, page: 1, pageSize: 100 });
  await expect(listDocuments("reports", new AbortController().signal)).rejects.toThrow();
});
it("私人文书使用学生请求且图片绑定版本", async () => {
  send.mockResolvedValueOnce({ version: "v1", pageCount: 2 }).mockResolvedValueOnce(new Blob());
  const signal = new AbortController().signal;
  expect(await manifest("my-disciplines", "one", signal)).toEqual({ version: "v1", pageCount: 2 });
  await pageImage("my-disciplines", "one", "v1", 2, signal);
  expect(send.mock.calls[1][0]).toBe("/disciplines/one/preview/2?version=v1");
});
it("拒绝无页数的预览清单", async () => {
  send.mockResolvedValueOnce({ version: "v", pageCount: 0 });
  await expect(manifest("disciplines", "one", new AbortController().signal)).rejects.toThrow();
});
