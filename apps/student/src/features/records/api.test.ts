import { expect, it } from "vitest";
import { checkImages, checkPage } from "./api";
it("区分空列表和缺失数据", () => {
  const empty = { items: [], page: 1, total: 0, pageSize: 100 };
  expect(checkPage(empty)).toBe(empty);
  expect(() => checkPage({ ...empty, total: -1 })).toThrow();
  expect(() =>
    checkPage({ ...empty, items: [JSON.parse("{}")], total: 1 }),
  ).toThrow();
});
it("图片可空、最多三张且每张不能超过5MiB", () => {
  const f = new File(["x"], "x.png", { type: "image/png" });
  expect(checkImages([])).toBe("");
  expect(checkImages([f, f, f])).toBe("");
  expect(checkImages([f, f, f, f])).toBeTruthy();
  expect(
    checkImages([new File(["x"], "x.png", { type: "text/html" })]),
  ).toBeTruthy();
  expect(
    checkImages([
      new File([new Uint8Array(5 * 1024 * 1024 + 1)], "x.png", {
        type: f.type,
      }),
    ]),
  ).toBeTruthy();
});
