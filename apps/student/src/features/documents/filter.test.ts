import { expect, it } from "vitest";
import type { DocumentItem } from "./api";
import { emptyFilters, filterDocuments } from "./filter";
const items: DocumentItem[] = [
  { id: "a", title: "第一周通报", number: "院字 8 号", date: "2026-03-02", semesterName: "春季", weekNo: 1, finalized: false, typeName: "警告" },
  { id: "b", title: "第二周通报", number: "院字 9 号", date: "2026-04-10", semesterName: "春季", weekNo: 2, finalized: true, typeName: "记过" },
];
it("组合通报周次、状态和闭区间日期", () => {
  expect(filterDocuments(items, "reports", { ...emptyFilters, week: "2", status: "finalized", from: "2026-04-10", to: "2026-04-10" }).map(i => i.id)).toEqual(["b"]);
  expect(filterDocuments(items, "reports", { ...emptyFilters, status: "checking", from: "2026-04-01" })).toEqual([]);
});
it("处分按年份、类型和字号或标题筛选", () => {
  expect(filterDocuments(items, "disciplines", { ...emptyFilters, year: "2026", type: "警告", search: "8 号" }).map(i => i.id)).toEqual(["a"]);
  expect(filterDocuments(items, "my-disciplines", { ...emptyFilters, search: "第二周" }).map(i => i.id)).toEqual(["b"]);
});
