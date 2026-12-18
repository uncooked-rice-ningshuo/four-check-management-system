/** Only restore known private routes and a validated record identifier. */
export function safeReturnTo(state: unknown): string {
  if (!state || typeof state !== "object" || !("returnTo" in state) || typeof state.returnTo !== "string") return "/";
  const value = state.returnTo;
  if (/^\/my-disciplines(?:\/[0-9a-f-]{36})?$/i.test(value)) return value;
  if (value === "/records") return value;
  if (value.startsWith("/records?")) {
    const params = new URLSearchParams(value.slice("/records?".length));
    const keys = [...params.keys()];
    const item = params.get("item");
    const view = params.get("view");
    if (keys.every(key => key === "item" || key === "view") && new Set(keys).size === keys.length &&
        (!item || /^[0-9a-f-]{36}$/i.test(item)) && (!view || view === "finalized")) return value;
  }
  return "/";
}
