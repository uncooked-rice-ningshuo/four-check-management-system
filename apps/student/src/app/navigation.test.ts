import { describe, expect, it } from "vitest";
import { showStudentNavigation } from "./navigation";

describe("学生一级导航", () => {
  it("只在无需强制改密的首页和个人中心显示", () => {
    expect(showStudentNavigation("/", false)).toBe(true);
    expect(showStudentNavigation("/me", false)).toBe(true);
    expect(showStudentNavigation("/ME/", false)).toBe(true);
    for (const path of ["/login", "/activate", "/change-password"]) {
      expect(showStudentNavigation(path, false)).toBe(false);
    }

    expect(showStudentNavigation("/", true)).toBe(false);
    expect(showStudentNavigation("/me", true)).toBe(false);
  });
});
