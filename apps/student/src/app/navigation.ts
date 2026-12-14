/** Primary navigation is only available on the two authenticated landing pages. */
export function showStudentNavigation(path: string, logged: boolean, forced: boolean) {
  const normalized = path.toLowerCase().replace(/\/+$/, "") || "/";
  return logged && !forced && (normalized === "/" || normalized === "/me");
}
