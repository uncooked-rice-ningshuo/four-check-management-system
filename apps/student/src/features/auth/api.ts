import { withRefreshLock } from "./refreshLock";
import { ApiError, readResponse, send } from "@four-check/http-client";

let token: string | null = null;
let generation = 0;
let refreshInFlight: Promise<void> | null = null;
let forcedChange = false;
const channel =
  typeof BroadcastChannel === "undefined"
    ? null
    : new BroadcastChannel("four-check-student-session");
const listeners = new Set<() => void>();
const signalKey = "four-check-student-session-event";
function signal(event: "logout" | "session-changed") {
  if (channel) {
    channel.postMessage(event);
    return;
  }
  try {
    localStorage.setItem(signalKey, event);
    localStorage.removeItem(signalKey);
  } catch {
    /* visibility fallback handles unavailable storage */
  }
}
if (!channel && typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    if (
      event.key === signalKey &&
      (event.newValue === "logout" || event.newValue === "session-changed")
    )
      clear(false);
  });
  let storageAvailable = false;
  try {
    localStorage.setItem(`${signalKey}-probe`, "1");
    localStorage.removeItem(`${signalKey}-probe`);
    storageAvailable = true;
  } catch {
    /* no shared notification channel */
  }
  if (!storageAvailable)
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") clear(false);
    });
}
channel?.addEventListener("message", (event) => {
  if (event.data === "logout" || event.data === "session-changed") clear(false);
});
function clear(broadcast: boolean) {
  token = null;
  forcedChange = false;
  generation++;
  listeners.forEach((fn) => fn());
  if (broadcast) signal("logout");
}
export function onSessionChanged(fn: () => void) {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}
export function clearSession() {
  clear(true);
}
export function mustChangePassword() {
  return forcedChange;
}
export function hasSession() {
  return token !== null;
}
/** Bind sequential uploads and the final submit to the same login. */
export function sessionGuard() {
  const snapshot = generation;
  return () => sameSession(snapshot);
}
function sameSession(snapshot: number) {
  if (generation !== snapshot)
    throw new ApiError(401, "SESSION_CHANGED", "登录状态已变化，请重新登录");
}
type Credentials = { accessToken: string; mustChangePassword: boolean };
async function readCredentials(response: Response): Promise<Credentials> {
  const value: unknown = await response.json();
  if (
    !value ||
    typeof value !== "object" ||
    !("accessToken" in value) ||
    typeof value.accessToken !== "string" ||
    !value.accessToken ||
    !("mustChangePassword" in value) ||
    typeof value.mustChangePassword !== "boolean"
  )
    throw new ApiError(502, "INVALID_AUTH_RESPONSE", "登录响应异常，请重试");
  return {
    accessToken: value.accessToken,
    mustChangePassword: value.mustChangePassword,
  };
}
export async function login(studentNo: string, password: string) {
  const snapshot = generation;
  const result = await readCredentials(
    await send(
      "/api/v1/student/auth/login",
      { method: "POST", body: JSON.stringify({ studentNo, password }) },
      null,
    ),
  );
  sameSession(snapshot);
  token = result.accessToken;
  forcedChange = result.mustChangePassword;
  generation++;
  listeners.forEach((fn) => fn());
  signal("session-changed");
  return result;
}
export async function activate(
  studentNo: string,
  name: string,
  password: string,
  confirmPassword: string,
) {
  await send(
    "/api/v1/student/auth/activate",
    {
      method: "POST",
      body: JSON.stringify({ studentNo, name, password, confirmPassword }),
    },
    null,
  );
}
export async function refresh() {
  if (refreshInFlight) return refreshInFlight;
  const snapshot = generation;
  const run = async () => {
    sameSession(snapshot);
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 15_000);
    try {
      const result = await readCredentials(
        await send(
          "/api/v1/student/auth/refresh",
          { method: "POST", signal: controller.signal },
          null,
        ),
      );
      sameSession(snapshot);
      token = result.accessToken;
      forcedChange = result.mustChangePassword;
    } finally {
      clearTimeout(timeout);
    }
  };
  refreshInFlight = (async () => {
    try {
      await withRefreshLock(run);
    } catch (e) {
      sameSession(snapshot);
      if (e instanceof ApiError && e.status === 401 && (token !== null || forcedChange)) clear(true);
      throw e;
    } finally {
      refreshInFlight = null;
    }
  })();
  return refreshInFlight;
}
export async function request<T>(
  path: string,
  init: RequestInit = {},
  format: "json" | "blob" = "json",
): Promise<T> {
  const snapshot = generation,
    previous = token;
  try {
    const r = await send(`/api/v1/student${path}`, init, previous);
    const value = await readResponse<T>(r, format);
    sameSession(snapshot);
    return value;
  } catch (e) {
    sameSession(snapshot);
    if (!(e instanceof ApiError) || e.status !== 401 || !previous) throw e;
    if (token === previous) await refresh();
    sameSession(snapshot);
    const r = await send(`/api/v1/student${path}`, init, token);
    const value = await readResponse<T>(r, format);
    sameSession(snapshot);
    return value;
  }
}
export async function logout() {
  await send("/api/v1/student/auth/logout", { method: "POST" }, token);
  clear(true);
}
export async function changePassword(
  currentPassword: string,
  newPassword: string,
  confirmPassword: string,
) {
  await request<void>("/auth/change-password", {
    method: "POST",
    body: JSON.stringify({ currentPassword, newPassword, confirmPassword }),
  });
  clear(true);
}
