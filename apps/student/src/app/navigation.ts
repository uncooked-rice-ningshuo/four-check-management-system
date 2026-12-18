/** Primary navigation is only available on the two public landing pages. */
export function showStudentNavigation(path: string, forced: boolean) {
  const normalized = path.toLowerCase().replace(/\/+$/, "") || "/";
  return  !forced && (normalized === "/" || normalized === "/me");
}
