import { expect, it } from "vitest";
import { currentWeek } from "./week";

it("本周从周一开始，跨年时只标记今天", () => {
  const week = currentWeek(new Date(2027, 0, 3));
  expect(week.map((item) => item.day)).toEqual([28, 29, 30, 31, 1, 2, 3]);
  expect(week.filter((item) => item.current)).toEqual([
    { label: "日", day: 3, current: true },
  ]);
});
