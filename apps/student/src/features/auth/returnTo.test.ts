import { expect, it } from "vitest";
import { safeReturnTo } from "./returnTo";
it("仅恢复安全的本人页面及记录详情", () => {
  const id = "01234567-89ab-cdef-0123-456789abcdef";
  expect(safeReturnTo({ returnTo: "/records?item=" + id })).toBe("/records?item=" + id);
  expect(safeReturnTo({ returnTo: "/records?view=finalized&item=" + id })).toBe("/records?view=finalized&item=" + id);
  expect(safeReturnTo({ returnTo: "/my-disciplines/" + id })).toBe("/my-disciplines/" + id);
  for (const path of ["//example.org", "/records?item=x", "/records?next=//example.org", "https://example.org"]) expect(safeReturnTo({ returnTo: path })).toBe("/");
});
