import { ApiError } from "@four-check/http-client";

/** Only an expired or missing credential permits a normal anonymous start. */
export function recoveryPhase(error: unknown) {
  if (error instanceof ApiError) {
    if (error.status === 401) return "ready";
    if (error.status === 503 && error.code === "STUDENT_AUTH_UNAVAILABLE")
      return "unavailable";
  }
  return "failed";
}
