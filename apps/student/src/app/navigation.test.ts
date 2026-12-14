import { describe, expect, it } from "vitest";
import { showStudentNavigation } from "./navigation";

describe("学生一级导航", () => {
  it("只在已登录且无需强制改密的首页和个人中心显示", () => {
    expect(showStudentNavigation("/", true, false)).toBe(true);
    expect(showStudentNavigation("/me", true, false)).toBe(true);
    expect(showStudentNavigation("/ME/", true, false)).toBe(true);
    for (const path of ["/login", "/activate", "/change-password"]) {
      expect(showStudentNavigation(path, true, false)).toBe(false);
    }
    expect(showStudentNavigation("/me", false, false)).toBe(false);
    expect(showStudentNavigation("/", true, true)).toBe(false);
    expect(showStudentNavigation("/me", true, true)).toBe(false);
  });
});
